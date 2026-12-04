package auth

import (
	"chat/globals"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-redis/redis/v8"
	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

func riskTestDB(t *testing.T) *sql.DB {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "risk.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, stmt := range []string{
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT UNIQUE, password TEXT, is_banned BOOLEAN DEFAULT FALSE, is_admin BOOLEAN DEFAULT FALSE)`,
		`INSERT INTO auth (id, username, password) VALUES (101, 'old1', 'h'), (102, 'old2', 'h'), (103, 'boss', 'h')`,
		`UPDATE auth SET is_admin = TRUE WHERE id = 103`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// The accounts that exist when the rule starts keep the API; a new account
// gets it after its first top-up; restarting never unlocks the accounts
// registered in between.
func TestAPIUnlockOnlyForExistingAndPaid(t *testing.T) {
	db := riskTestDB(t)
	InitAPIUnlock(db)

	if !CanUseAPI(db, &User{ID: 101, Username: "old1"}) {
		t.Fatal("an existing account lost the api")
	}
	if _, err := db.Exec(`INSERT INTO auth (id, username, password) VALUES (201, 'new1', 'h')`); err != nil {
		t.Fatal(err)
	}
	newcomer := &User{ID: 201, Username: "new1"}
	if CanUseAPI(db, newcomer) {
		t.Fatal("a new account that never paid can use the api")
	}

	// a restart: the table is not empty, nothing is unlocked
	InitAPIUnlock(db)
	if CanUseAPI(db, newcomer) {
		t.Fatal("a restart unlocked a new account")
	}

	// the admin always can
	if !CanUseAPI(db, &User{ID: 103, Username: "boss"}) {
		t.Fatal("the admin cannot use the api")
	}

	UnlockAPI(db, 201, "paid")
	UnlockAPI(db, 201, "redeem") // twice is fine
	if !CanUseAPI(db, newcomer) {
		t.Fatal("a paid account cannot use the api")
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM api_unlock WHERE user_id = 201`).Scan(&n)
	if n != 1 {
		t.Fatalf("unlock rows = %d, want 1", n)
	}

	// an account created on an empty site (no accounts yet) and a later
	// restart: still locked
	db2 := riskTestDB(t)
	_, _ = db2.Exec(`DELETE FROM auth`)
	InitAPIUnlock(db2)
	_, _ = db2.Exec(`INSERT INTO auth (id, username, password) VALUES (301, 'first', 'h')`)
	InitAPIUnlock(db2)
	if CanUseAPI(db2, &User{ID: 301, Username: "first"}) {
		t.Fatal("an account registered on an empty site got the api at restart")
	}
}

// Without the table (a database set up some other way) nobody is locked.
func TestAPIUnlockWithoutTable(t *testing.T) {
	db := riskTestDB(t)
	if !CanUseAPI(db, &User{ID: 102, Username: "old2"}) {
		t.Fatal("locked without the table")
	}
}

func TestGiftPerAddress(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR not set")
	}
	cache := redis.NewClient(&redis.Options{Addr: addr})
	defer cache.Close()
	cache.Del(cache.Context(), "nio:register-ip:203.0.113.7", "nio:register-ip:203.0.113.8")

	for i := 1; i <= 3; i++ {
		if !giftAllowed(cache, "203.0.113.7") {
			t.Fatalf("registration %d got no gift", i)
		}
	}
	if giftAllowed(cache, "203.0.113.7") {
		t.Fatal("the 4th registration from one address got the gift")
	}
	if !giftAllowed(cache, "203.0.113.8") {
		t.Fatal("another address got no gift")
	}
	if ttl := cache.TTL(cache.Context(), "nio:register-ip:203.0.113.7").Val(); ttl <= 0 {
		t.Fatalf("the count never expires (ttl %v)", ttl)
	}

	viper.Set("risk", map[string]interface{}{"registergiftperip": 5})
	defer viper.Set("risk", nil)
	if !giftAllowed(cache, "203.0.113.7") {
		t.Fatal("the setting (5) is not used")
	}
}

func TestDisposableEmail(t *testing.T) {
	for _, mail := range []string{"a@mailinator.com", "B@YopMail.com", "x@sub.guerrillamail.com", "z@10minutemail.com"} {
		if !IsDisposableEmail(mail) {
			t.Errorf("%s is not caught", mail)
		}
	}
	for _, mail := range []string{"a@gmail.com", "b@qq.com", "c@163.com", "d@outlook.com", "e@northmail.cn", "bad"} {
		if IsDisposableEmail(mail) {
			t.Errorf("%s is caught", mail)
		}
	}
	viper.Set("risk", map[string]interface{}{"blockedemaildomains": []string{"spam.example"}})
	defer viper.Set("risk", nil)
	if !IsDisposableEmail("q@spam.example") {
		t.Error("the extra domain from the settings is not caught")
	}
}
