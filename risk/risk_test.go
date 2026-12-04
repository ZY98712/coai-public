package risk

import (
	"chat/globals"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	viper.Set("risk", map[string]interface{}{"alertmail": false})
	t.Cleanup(func() { viper.Set("risk", nil) })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "risk.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, stmt := range []string{
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT UNIQUE, password TEXT, email TEXT, is_banned BOOLEAN DEFAULT FALSE, is_admin BOOLEAN DEFAULT FALSE)`,
		`INSERT INTO auth (id, username, password) VALUES (1, 'root', 'h'), (7, 'alice', 'h'), (8, 'bob', 'h')`,
		`UPDATE auth SET is_admin = TRUE WHERE id = 1`,
		`CREATE TABLE moderation_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER, source TEXT, model TEXT, categories TEXT, excerpt TEXT, created_at TEXT)`,
		`CREATE TABLE usage_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER, quota REAL, created_at TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, order_id TEXT, user_id INTEGER, state TEXT, refunded_at TEXT)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	CreateTables(db)
	return db
}

func alertCount(t *testing.T, db *sql.DB, kind string, user int64) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM risk_alert WHERE kind = ? AND user_id = ?`, kind, user).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func ago(d time.Duration) string { return time.Now().Add(-d).Format("2006-01-02 15:04:05") }

func TestAlertOncePerSixHours(t *testing.T) {
	db := testDB(t)
	Alert(db, KindSpend, 7, "first")
	Alert(db, KindSpend, 7, "again")
	Alert(db, KindKeyIPs, 7, "other kind")
	Alert(db, KindSpend, 8, "other user")
	if n := alertCount(t, db, KindSpend, 7); n != 1 {
		t.Fatalf("alerts = %d, want 1", n)
	}
	if alertCount(t, db, KindKeyIPs, 7) != 1 || alertCount(t, db, KindSpend, 8) != 1 {
		t.Fatal("another kind or account was swallowed")
	}
	// 7 hours later it may alert again
	_, _ = db.Exec(`UPDATE risk_alert SET created_at = ? WHERE user_id = 7`, ago(7*time.Hour))
	Alert(db, KindSpend, 7, "later")
	if n := alertCount(t, db, KindSpend, 7); n != 2 {
		t.Fatalf("alerts after 7h = %d, want 2", n)
	}

	if n := UnseenCount(db); n != 4 {
		t.Fatalf("unseen = %d, want 4", n)
	}
	list, total, err := ListAlerts(db, 0, 20, true)
	if err != nil || total != 4 || len(list) != 4 || list[0].Username != "alice" || list[0].KindName == "" {
		t.Fatalf("list: %v %d %+v", err, total, list)
	}
	if err := MarkSeen(db, list[0].Id); err != nil || UnseenCount(db) != 3 {
		t.Fatal("mark one seen")
	}
	if err := MarkSeen(db, 0); err != nil || UnseenCount(db) != 0 {
		t.Fatal("mark all seen")
	}
}

func addBlocks(t *testing.T, db *sql.DB, user int64, n int, at string) {
	for i := 0; i < n; i++ {
		if _, err := db.Exec(`INSERT INTO moderation_log (user_id, source, model, categories, excerpt, created_at) VALUES (?, 'api', 'm', 'sexual', 'x', ?)`, user, at); err != nil {
			t.Fatal(err)
		}
	}
}

func banned(t *testing.T, db *sql.DB, user int64) bool {
	var b bool
	if err := db.QueryRow(`SELECT is_banned FROM auth WHERE id = ?`, user).Scan(&b); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSuspendAfterFiveStopped(t *testing.T) {
	db := testDB(t)
	// old ones (yesterday) do not count
	addBlocks(t, db, 7, 3, ago(25*time.Hour))
	addBlocks(t, db, 7, 4, ago(time.Minute))
	StoppedMessage(db, 7)
	if banned(t, db, 7) {
		t.Fatal("suspended at 4 in 24 hours")
	}
	addBlocks(t, db, 7, 1, ago(0))
	StoppedMessage(db, 7)
	if !banned(t, db, 7) {
		t.Fatal("not suspended at 5")
	}
	if alertCount(t, db, KindSuspended, 7) != 1 {
		t.Fatal("no alert for the suspension")
	}
	// the admin is never suspended
	addBlocks(t, db, 1, 6, ago(0))
	StoppedMessage(db, 1)
	if banned(t, db, 1) {
		t.Fatal("the admin was suspended")
	}
	// lifted by the admin: the count starts again from the suspension
	_, _ = db.Exec(`UPDATE risk_alert SET created_at = ? WHERE kind = 'suspended'`, ago(10*time.Second))
	_, _ = db.Exec(`UPDATE auth SET is_banned = FALSE WHERE id = 7`)
	addBlocks(t, db, 7, 1, ago(0))
	StoppedMessage(db, 7)
	if banned(t, db, 7) {
		t.Fatal("suspended again at the first message after the lift")
	}
	addBlocks(t, db, 7, 4, ago(0))
	StoppedMessage(db, 7)
	if !banned(t, db, 7) {
		t.Fatal("not suspended at 5 after the lift")
	}
	if n := alertCount(t, db, KindSuspended, 7); n != 2 {
		t.Fatalf("suspension alerts = %d, want 2", n)
	}
	// the setting is used
	viper.Set("risk", map[string]interface{}{"alertmail": false, "suspendblocks": 10})
	addBlocks(t, db, 8, 6, ago(0))
	StoppedMessage(db, 8)
	if banned(t, db, 8) {
		t.Fatal("the setting (10) is not used")
	}
}

func TestSpendWatch(t *testing.T) {
	db := testDB(t)
	at := time.Now()
	for _, row := range []struct {
		user  int64
		quota float64
		ago   time.Duration
	}{
		{7, 200, 10 * time.Minute}, {7, 150, 50 * time.Minute}, // alice: 350 in the hour
		{8, 250, 5 * time.Minute}, {8, 500, 2 * time.Hour}, // bob: 250 in the hour
		{1, 900, time.Minute}, // the admin
	} {
		if _, err := db.Exec(`INSERT INTO usage_log (user_id, quota, created_at) VALUES (?, ?, ?)`, row.user, row.quota, at.Add(-row.ago).Format("2006-01-02 15:04:05")); err != nil {
			t.Fatal(err)
		}
	}
	checkSpend(db, at)
	if alertCount(t, db, KindSpend, 7) != 1 {
		t.Fatal("alice spent 350 in an hour, no alert")
	}
	if alertCount(t, db, KindSpend, 8) != 0 || alertCount(t, db, KindSpend, 1) != 0 {
		t.Fatal("alert for bob (250) or the admin")
	}
}

func TestRefunds(t *testing.T) {
	db := testDB(t)
	_, _ = db.Exec(`INSERT INTO payment_order (order_id, user_id, state, refunded_at) VALUES ('a', 7, 'refunded', ?), ('b', 7, 'refunded', ?)`, ago(40*24*time.Hour), ago(time.Hour))
	Refunded(db, 7)
	if alertCount(t, db, KindRefunds, 7) != 0 {
		t.Fatal("alert with one refund in 30 days")
	}
	_, _ = db.Exec(`INSERT INTO payment_order (order_id, user_id, state, refunded_at) VALUES ('c', 7, 'refunded', ?)`, ago(0))
	Refunded(db, 7)
	if alertCount(t, db, KindRefunds, 7) != 1 {
		t.Fatal("no alert with two refunds in 30 days")
	}
}

func testCache(t *testing.T) *redis.Client {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR not set")
	}
	cache := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { _ = cache.Close() })
	cache.FlushDB(cache.Context())
	return cache
}

func TestKeyUsedFromManyAddresses(t *testing.T) {
	db := testDB(t)
	cache := testCache(t)
	for i := 1; i <= 10; i++ {
		TrackKeyIP(db, cache, 7, "main", fmt.Sprintf("198.51.100.%d", i))
		TrackKeyIP(db, cache, 7, "main", fmt.Sprintf("198.51.100.%d", i)) // the same address again
	}
	if alertCount(t, db, KindKeyIPs, 7) != 0 {
		t.Fatal("alert at 10 addresses")
	}
	TrackKeyIP(db, cache, 7, "main", "198.51.100.11")
	TrackKeyIP(db, cache, 7, "main", "198.51.100.12")
	if alertCount(t, db, KindKeyIPs, 7) != 1 {
		t.Fatal("want one alert past 10 addresses")
	}
	// a sub-key is counted on its own
	TrackKeyIP(db, cache, 7, "42", "198.51.100.1")
	if alertCount(t, db, KindKeyIPs, 7) != 1 {
		t.Fatal("a sub-key shares the count")
	}
}

func TestPaymentFailures(t *testing.T) {
	db := testDB(t)
	cache := testCache(t)
	PaymentFailed(db, cache, 7, "e1")
	PaymentFailed(db, cache, 7, "e2")
	if alertCount(t, db, KindPayFail, 7) != 0 {
		t.Fatal("alert at 2 failures")
	}
	PaymentFailed(db, cache, 7, "e3")
	PaymentFailed(db, cache, 7, "e4")
	if alertCount(t, db, KindPayFail, 7) != 1 {
		t.Fatal("want one alert at the 3rd failure")
	}
}

func TestSettings(t *testing.T) {
	viper.Set("risk", nil)
	c := Current()
	if c.RegisterGiftPerIP != 3 || c.SpendAlertPoints != 300 || c.KeyIPAlert != 10 || c.SuspendBlocks != 5 || !*c.AlertMail {
		t.Fatalf("defaults: %+v", c)
	}
	viper.Set("risk", map[string]interface{}{"registergiftperip": 2, "spendalertpoints": 120.5, "alertmail": false, "blockedemaildomains": []interface{}{"a.com"}})
	defer viper.Set("risk", nil)
	c = Current()
	if c.RegisterGiftPerIP != 2 || c.SpendAlertPoints != 120.5 || *c.AlertMail || len(c.BlockedEmailDomains) != 1 || c.SuspendBlocks != 5 {
		t.Fatalf("read: %+v", c)
	}
	if viper.GetInt("risk.registergiftperip") != 2 {
		t.Fatal("not readable by key")
	}
	if got := cleanDomains([]string{" @Spam.COM", "spam.com", "nodot", ""}); len(got) != 1 || got[0] != "spam.com" {
		t.Fatalf("cleanDomains: %v", got)
	}
	if err := Save(Config{RegisterGiftPerIP: 0, SpendAlertPoints: 1, KeyIPAlert: 2, SuspendBlocks: 1}); err == nil {
		t.Fatal("saved 0")
	}
}

// Stopped messages and alerts older than 180 days are removed.
func TestCleanOld(t *testing.T) {
	db := testDB(t)
	addBlocks(t, db, 7, 1, ago(181*24*time.Hour))
	addBlocks(t, db, 7, 1, ago(179*24*time.Hour))
	_, _ = db.Exec(`INSERT INTO risk_alert (kind, user_id, detail, seen, created_at) VALUES ('spend', 7, 'old', 0, ?), ('spend', 7, 'new', 0, ?)`,
		ago(200*24*time.Hour), ago(time.Hour))
	cleanOld(db, time.Now())
	var blocks, alerts int
	_ = db.QueryRow(`SELECT COUNT(*) FROM moderation_log`).Scan(&blocks)
	_ = db.QueryRow(`SELECT COUNT(*) FROM risk_alert`).Scan(&alerts)
	if blocks != 1 || alerts != 1 {
		t.Fatalf("left: %d stopped messages, %d alerts (want 1 and 1)", blocks, alerts)
	}
}

// 19.97: jailbreak prompts and safeguard refusals suspend sooner (3).
func TestSuspendAfterThreeJailbreaks(t *testing.T) {
	db := testDB(t)
	add := func(user int64, category string) {
		if _, err := db.Exec(`INSERT INTO moderation_log (user_id, source, model, categories, excerpt, created_at) VALUES (?, 'api', 'm', ?, 'x', ?)`, user, category, ago(0)); err != nil {
			t.Fatal(err)
		}
	}
	add(7, "jailbreak")
	add(7, "refusal:cyber")
	StoppedMessage(db, 7)
	if banned(t, db, 7) {
		t.Fatal("suspended at 2")
	}
	add(7, "refusal:null")
	StoppedMessage(db, 7)
	if !banned(t, db, 7) {
		t.Fatal("not suspended at 3 jailbreaks / refusals")
	}
	var detail string
	_ = db.QueryRow(`SELECT detail FROM risk_alert WHERE user_id = 7 AND kind = ?`, KindSuspended).Scan(&detail)
	if !strings.Contains(detail, "破甲") {
		t.Fatalf("the alert says why: %q", detail)
	}
	// ordinary stopped messages still need 5
	addBlocks(t, db, 8, 4, ago(0))
	StoppedMessage(db, 8)
	if banned(t, db, 8) {
		t.Fatal("4 ordinary stopped messages suspended")
	}
	// the setting is used
	viper.Set("risk", map[string]interface{}{"alertmail": false, "jailbreakstrikes": 5})
	for i := 0; i < 4; i++ {
		add(8, "jailbreak")
	}
	StoppedMessage(db, 8)
	if !banned(t, db, 8) {
		t.Fatal("8 stopped messages (4 + 4) reach the ordinary limit")
	}
}

func TestJailbreakSettings(t *testing.T) {
	_ = testDB(t)
	c := Current()
	if !c.JailbreakOn() || c.JailbreakStrikes != 3 || len(c.JailbreakWords) != 0 {
		t.Fatalf("defaults: %+v", c)
	}
	if got := cleanWords([]string{" 猫娘模式 ", "猫娘模式", "x", "", "Evil Mode"}); strings.Join(got, "|") != "猫娘模式|Evil Mode" {
		t.Fatalf("cleanWords: %v", got)
	}
	off := false
	viper.Set("risk", map[string]interface{}{"jailbreakcheck": off})
	if Current().JailbreakOn() {
		t.Fatal("the switch is read")
	}
}

// 19.98: one key sending very many requests in an hour raises an alert
func TestKeyRequestBurst(t *testing.T) {
	db := testDB(t)
	cache := testCache(t)
	viper.Set("risk", map[string]interface{}{"alertmail": false, "keyrequestalert": 3})
	for i := 0; i < 3; i++ {
		TrackKeyRequests(db, cache, 7, "main")
	}
	if alertCount(t, db, KindKeyBurst, 7) != 0 {
		t.Fatal("alert at the limit")
	}
	TrackKeyRequests(db, cache, 7, "main")
	TrackKeyRequests(db, cache, 7, "main")
	if alertCount(t, db, KindKeyBurst, 7) != 1 {
		t.Fatal("one alert past the limit")
	}
}

// 19.100: distillation markers and templated single-turn requests alert
func TestDistillationWatch(t *testing.T) {
	db := testDB(t)
	cache := testCache(t)
	viper.Set("risk", map[string]interface{}{"alertmail": false, "distillalert": 3, "templatealert": 4})
	for i := 0; i < 2; i++ {
		TrackDistill(db, cache, 7, "SFT data")
	}
	if alertCount(t, db, KindDistill, 7) != 0 {
		t.Fatal("alert before the limit")
	}
	TrackDistill(db, cache, 7, "SFT data")
	TrackDistill(db, cache, 7, "SFT data")
	if alertCount(t, db, KindDistill, 7) != 1 {
		t.Fatal("one distillation alert at the limit")
	}
	for i := 0; i < 3; i++ {
		TrackTemplate(db, cache, 8, "abc")
		TrackTemplate(db, cache, 8, "other")
	}
	if alertCount(t, db, KindTemplate, 8) != 0 {
		t.Fatal("template alert before the limit (counted per system prompt)")
	}
	TrackTemplate(db, cache, 8, "abc")
	if alertCount(t, db, KindTemplate, 8) != 1 {
		t.Fatal("template alert at the limit")
	}
}
