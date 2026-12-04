package auth

import (
	"chat/connection"
	"chat/globals"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	_ "github.com/mattn/go-sqlite3"
)

// newTokenTestDB creates a SQLite database with the tables the token code
// uses, using the production CREATE statement for api_token.
func newTokenTestDB(t *testing.T) *sql.DB {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "tokens.db")+"?_busy_timeout=5000&_foreign_keys=1")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	for _, stmt := range []string{
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT UNIQUE, password TEXT, is_banned BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE quota (id INTEGER PRIMARY KEY, user_id INTEGER UNIQUE, quota DECIMAL(24, 6), used DECIMAL(24, 6))`,
		`INSERT INTO auth (id, username, password) VALUES (1, 'alice', 'h1'), (2, 'bob', 'h2')`,
		`INSERT INTO quota (user_id, quota, used) VALUES (1, 100, 0), (2, 100, 0)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	connection.CreateApiTokenTable(db)
	return db
}

func alice(db *sql.DB) *User {
	u := &User{Username: "alice"}
	u.GetID(db)
	return u
}

func TestCreateTokenStoresOnlyHash(t *testing.T) {
	db := newTokenTestDB(t)
	u := alice(db)

	token, err := u.CreateToken(db, ApiToken{Name: "app", Quota: 10})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(token.ApiKey, "sk-") || len(token.ApiKey) != 3+tokenKeyRandomLength {
		t.Fatalf("unexpected key format: %q", token.ApiKey)
	}

	var hash, preview string
	if err := db.QueryRow(`SELECT key_hash, key_preview FROM api_token WHERE id = ?`, token.Id).Scan(&hash, &preview); err != nil {
		t.Fatal(err)
	}
	if hash != hashTokenKey(token.ApiKey) || strings.Contains(hash, token.ApiKey) {
		t.Fatal("the database must store only the hash of the key")
	}
	if preview == token.ApiKey || !strings.Contains(preview, "...") {
		t.Fatalf("preview must be masked: %q", preview)
	}

	list, err := u.ListTokens(db)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %v", list, err)
	}
	if list[0].ApiKey == token.ApiKey {
		t.Fatal("listing must not return the full key")
	}
	if list[0].ExpiredAt != tokenNeverExpireValue {
		t.Fatalf("no expiry should be shown as never: %q", list[0].ExpiredAt)
	}
}

func TestTokenValidation(t *testing.T) {
	db := newTokenTestDB(t)
	u := alice(db)

	for _, bad := range []ApiToken{
		{Name: ""},
		{Name: strings.Repeat("x", MaxTokenNameLength+1)},
		{Name: "a", Quota: -1},
		{Name: "a", IpWhitelist: "not-an-ip"},
		{Name: "a", IpWhitelist: "10.0.0.0/99"},
		{Name: "a", ExpiredAt: "next tuesday"},
	} {
		if _, err := u.CreateToken(db, bad); err == nil {
			t.Errorf("expected an error for %+v", bad)
		}
	}

	token, err := u.CreateToken(db, ApiToken{
		Name:           "  spaced  ",
		IpWhitelist:    "127.0.0.1, 192.168.0.0/16\n10.0.0.1",
		ModelWhitelist: "gpt-6-luna，grok-4.7, gpt-6-luna",
	})
	if err != nil {
		t.Fatal(err)
	}
	if token.Name != "spaced" || token.IpWhitelist != "127.0.0.1,192.168.0.0/16,10.0.0.1" || token.ModelWhitelist != "gpt-6-luna,grok-4.7" {
		t.Fatalf("normalization: %+v", token)
	}
}

func TestTokenLimitPerUser(t *testing.T) {
	db := newTokenTestDB(t)
	u := alice(db)
	for i := 0; i < MaxTokensPerUser; i++ {
		if _, err := u.CreateToken(db, ApiToken{Name: "k"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := u.CreateToken(db, ApiToken{Name: "one too many"}); err == nil {
		t.Fatal("the per-user limit must be enforced")
	}
}

func TestOwnersOnly(t *testing.T) {
	db := newTokenTestDB(t)
	u := alice(db)
	bob := &User{Username: "bob"}
	bob.GetID(db)

	token, _ := u.CreateToken(db, ApiToken{Name: "mine", Quota: 5})

	if _, err := bob.UpdateToken(db, ApiToken{Id: token.Id, Name: "stolen", InfiniteQuota: true}); err == nil {
		t.Fatal("another user must not update the token")
	}
	if err := bob.DeleteToken(db, token.Id); err == nil {
		t.Fatal("another user must not delete the token")
	}
	if list, _ := bob.ListTokens(db); len(list) != 0 {
		t.Fatal("another user must not see the token")
	}

	updated, err := u.UpdateToken(db, ApiToken{Id: token.Id, Name: "renamed", Quota: 7, Disabled: true, ExpiredAt: "2099-01-01 00:00:00"})
	if err != nil || updated.Name != "renamed" || updated.Quota != 7 || !updated.Disabled || updated.ExpiredAt != "2099-01-01 00:00:00" {
		t.Fatalf("owner update: %+v %v", updated, err)
	}
	if err := u.DeleteToken(db, token.Id); err != nil {
		t.Fatal(err)
	}
}

func TestParseTokenKeyChecks(t *testing.T) {
	db := newTokenTestDB(t)
	u := alice(db)

	created, _ := u.CreateToken(db, ApiToken{Name: "k", Quota: 10, ModelWhitelist: "gpt-6-luna"})
	key := created.ApiKey

	user, ctx, err := ParseTokenKey(db, key, "1.2.3.4")
	if err != nil || user == nil || user.Username != "alice" || ctx.Id != created.Id {
		t.Fatalf("valid key: %v %+v %v", user, ctx, err)
	}
	if !ctx.ModelAllowed("gpt-6-luna") || ctx.ModelAllowed("gpt-6-sol") {
		t.Fatal("model whitelist")
	}

	if u, c, err := ParseTokenKey(db, "sk-unknown", "1.2.3.4"); u != nil || c != nil || err != nil {
		t.Fatal("unknown keys must return nothing so the caller can treat them as invalid")
	}

	set := func(query string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(want error) {
		t.Helper()
		if _, _, err := ParseTokenKey(db, key, "1.2.3.4"); err != want {
			t.Fatalf("want %v, got %v", want, err)
		}
	}

	set(`UPDATE api_token SET disabled = 1`)
	expect(ErrTokenDisabled)
	set(`UPDATE api_token SET disabled = 0, expired_at = ?`, time.Now().Add(-time.Hour).Format(tokenTimeLayout))
	expect(ErrTokenExpired)
	set(`UPDATE api_token SET expired_at = ?`, time.Now().Add(time.Hour).Format(tokenTimeLayout))
	expect(nil)
	set(`UPDATE api_token SET ip_whitelist = '10.0.0.0/8'`)
	expect(ErrTokenIPNotAllowed)
	if _, _, err := ParseTokenKey(db, key, "10.1.2.3"); err != nil {
		t.Fatalf("ip inside the range must pass: %v", err)
	}
	set(`UPDATE api_token SET ip_whitelist = '', used_quota = 10`)
	expect(ErrTokenQuotaExhausted)
	set(`UPDATE api_token SET infinite_quota = 1`)
	expect(nil)
	set(`UPDATE auth SET is_banned = 1 WHERE id = 1`)
	expect(ErrTokenUserBanned)
}

func readTokenUsed(t *testing.T, db *sql.DB, id int64) float64 {
	t.Helper()
	var used float64
	if err := db.QueryRow(`SELECT used_quota FROM api_token WHERE id = ?`, id).Scan(&used); err != nil {
		t.Fatal(err)
	}
	return used
}

func readBalance(t *testing.T, db *sql.DB) (float64, float64) {
	t.Helper()
	var q, used float64
	if err := db.QueryRow(`SELECT quota, used FROM quota WHERE user_id = 1`).Scan(&q, &used); err != nil {
		t.Fatal(err)
	}
	return q, used
}

func TestTokenQuotaReservationConcurrent(t *testing.T) {
	db := newTokenTestDB(t)
	u := alice(db)
	token, _ := u.CreateToken(db, ApiToken{Name: "limited", Quota: 10})

	var mu sync.Mutex
	var held []*QuotaReservation
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r, err := u.ReserveQuotaWithToken(db, 1, token.Id); err == nil && r != nil {
				mu.Lock()
				held = append(held, r)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if len(held) != 10 {
		t.Fatalf("a key with quota 10 must allow exactly 10 holds of 1, got %d", len(held))
	}
	for _, r := range held {
		r.Settle(db, 0.5)
	}
	if used := readTokenUsed(t, db, token.Id); !near(used, 5) {
		t.Fatalf("key used quota: want 5, got %v", used)
	}
	var lastUsed string
	if err := db.QueryRow(`SELECT last_used_at FROM api_token WHERE id = ?`, token.Id).Scan(&lastUsed); err != nil {
		t.Fatal(err)
	}
	if at, ok := parseDBTime(lastUsed); !ok || time.Since(at) > time.Minute || time.Since(at) < -time.Minute {
		t.Fatalf("last_used_at must be local time now, got %q", lastUsed)
	}
	if q, used := readBalance(t, db); !near(q, 95) || !near(used, 5) {
		t.Fatalf("balance: want 95 / 5, got %v / %v", q, used)
	}
}

func TestTokenReservationRollsBackWhenBalanceTooLow(t *testing.T) {
	db := newTokenTestDB(t)
	u := alice(db)
	token, _ := u.CreateToken(db, ApiToken{Name: "big", Quota: 1000})

	if _, err := u.ReserveQuotaWithToken(db, 150, token.Id); err != errInsufficientQuota {
		t.Fatalf("want insufficient balance, got %v", err)
	}
	if used := readTokenUsed(t, db, token.Id); !near(used, 0) {
		t.Fatalf("the key hold must be rolled back, got %v", used)
	}
	if q, _ := readBalance(t, db); !near(q, 100) {
		t.Fatalf("balance changed: %v", q)
	}
}

func TestTokenReservationRelease(t *testing.T) {
	db := newTokenTestDB(t)
	u := alice(db)
	token, _ := u.CreateToken(db, ApiToken{Name: "unlimited", InfiniteQuota: true})

	r, err := u.ReserveQuotaWithToken(db, 30, token.Id)
	if err != nil {
		t.Fatal(err)
	}
	if used := readTokenUsed(t, db, token.Id); !near(used, 30) {
		t.Fatalf("hold should count against the key: %v", used)
	}
	r.Release(db)
	r.Release(db)
	if used := readTokenUsed(t, db, token.Id); !near(used, 0) {
		t.Fatalf("release should return the key hold once: %v", used)
	}
	if q, used := readBalance(t, db); !near(q, 100) || !near(used, 0) {
		t.Fatalf("balance after release: %v / %v", q, used)
	}
}

func TestKeyManagementRequiresWebsiteSession(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := newTokenTestDB(t)

	for agent, wantStatus := range map[string]int{"api": http.StatusForbidden, "token": http.StatusOK} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/v1/list_keys", nil)
		c.Set("db", db)
		c.Set("auth", true)
		c.Set("user", "alice")
		c.Set("agent", agent)

		ListTokenAPI(c)
		if w.Code != wantStatus {
			t.Fatalf("agent %s: want %d, got %d (%s)", agent, wantStatus, w.Code, w.Body.String())
		}
	}
}

// TestTokenExpiryFromAnotherTimeZone: the browser sends the expiry as UTC
// (RFC 3339). A user whose computer is 13 hours behind the server (Beijing)
// choosing "one hour" must get a key that is valid for one hour.
func TestTokenExpiryFromAnotherTimeZone(t *testing.T) {
	oldLocal := time.Local
	time.Local = time.FixedZone("CST", 8*3600)
	t.Cleanup(func() { time.Local = oldLocal })

	db := newTokenTestDB(t)
	u := alice(db)

	inOneHour := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	token, err := u.CreateToken(db, ApiToken{Name: "1h", Quota: 1, ExpiredAt: inOneHour})
	if err != nil {
		t.Fatal(err)
	}
	if token.Expired {
		t.Fatal("a key valid for one more hour must not be expired")
	}
	wantShown := time.Now().Add(time.Hour).In(time.Local).Format(tokenTimeLayout)
	if token.ExpiredAt[:16] != wantShown[:16] {
		t.Fatalf("expiry must be shown in server time: got %s want %s", token.ExpiredAt, wantShown)
	}
	if _, ctx, err := ParseTokenKey(db, token.ApiKey, "1.2.3.4"); err != nil || ctx == nil {
		t.Fatalf("the key must work: %v", err)
	}

	anHourAgo := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	old, err := u.CreateToken(db, ApiToken{Name: "old", Quota: 1, ExpiredAt: anHourAgo})
	if err != nil {
		t.Fatal(err)
	}
	if !old.Expired {
		t.Fatal("a key that ended an hour ago must be marked expired")
	}
	if _, _, err := ParseTokenKey(db, old.ApiKey, "1.2.3.4"); err != ErrTokenExpired {
		t.Fatalf("an expired key must be refused: %v", err)
	}

	// Editing with "keep" sends back the server-time string unchanged.
	kept, err := u.UpdateToken(db, ApiToken{Id: token.Id, Name: "1h", Quota: 1, ExpiredAt: token.ExpiredAt})
	if err != nil || kept.ExpiredAt != token.ExpiredAt || kept.Expired {
		t.Fatalf("keeping the expiry must not move it: %+v %v", kept, err)
	}
}

func TestTokenKnowledgeSwitch(t *testing.T) {
	db := newTokenTestDB(t)
	u := alice(db)
	token, err := u.CreateToken(db, ApiToken{Name: "chat app", InfiniteQuota: true})
	if err != nil {
		t.Fatal(err)
	}
	if token.Knowledge {
		t.Fatal("off by default")
	}
	_, ctx, err := ParseTokenKey(db, token.ApiKey, "1.2.3.4")
	if err != nil || ctx.Knowledge {
		t.Fatalf("off by default: %v %+v", err, ctx)
	}
	edited := *token
	edited.Knowledge = true
	if updated, err := u.UpdateToken(db, edited); err != nil || !updated.Knowledge {
		t.Fatalf("update: %v %+v", err, updated)
	}
	if _, ctx, err = ParseTokenKey(db, token.ApiKey, "1.2.3.4"); err != nil || !ctx.Knowledge {
		t.Fatalf("the request sees the switch: %v %+v", err, ctx)
	}
}

// 19.71 (the owner's choice): one long answer cannot run past a sub-key's
// quota; the account (100 points) pays at most what the key has left.
func TestSettleStopsAtSubKeyQuota(t *testing.T) {
	db := newTokenTestDB(t)
	u := alice(db)
	token, _ := u.CreateToken(db, ApiToken{Name: "capped", Quota: 20})

	r, err := u.ReserveQuotaWithToken(db, 5, token.Id)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Settle(db, 60) || !near(float64(r.Charged()), 20) {
		t.Fatalf("charged %v, want 20", r.Charged())
	}
	if used := readTokenUsed(t, db, token.Id); !near(used, 20) {
		t.Fatalf("key used: want 20, got %v", used)
	}
	if q, used := readBalance(t, db); !near(q, 80) || !near(used, 20) {
		t.Fatalf("balance: want 80 / 20, got %v / %v", q, used)
	}
	// the affordable reply length follows the key, not the bigger balance
	if left, limited := tokenQuotaLeft(db, u, token.Id); !limited || !near(float64(left), 0) {
		t.Fatalf("key left %v %v", left, limited)
	}
}
