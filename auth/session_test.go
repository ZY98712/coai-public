package auth

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/spf13/viper"
)

// Turning two-step on ends the logins made before it (19.71).
func TestTokensMadeBeforeTwoFactorEnd(t *testing.T) {
	db, cache, ctx := loginTestEnv(t)
	CreateTwoFactorTable(db)
	stored := mustHash(t, "alice-pass")
	if _, err := db.Exec(`INSERT INTO auth (id, username, email, password) VALUES (1, 'alice', 'a@example.com', ?)`, stored); err != nil {
		t.Fatal(err)
	}
	token, err := (&User{Username: "alice", Password: stored}).GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	// a token made before 19.71 carries no issue time
	oldToken, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"username": "alice", "pv": passwordVersion(stored), "exp": float64(time.Now().Add(time.Hour).Unix()),
	}).SignedString([]byte(viper.GetString("secret")))
	if ParseToken(ctx(), token) == nil || ParseToken(ctx(), oldToken) == nil {
		t.Fatal("without two-step both work")
	}

	// two-step turned on after the tokens were made
	if _, err := db.Exec(`INSERT INTO user_totp (user_id, secret, enabled, backup_codes, last_step, created_at, enabled_unix) VALUES (1, 's', TRUE, '', 0, '2026-11-21 00:00:00', ?)`,
		time.Now().Unix()+5); err != nil {
		t.Fatal(err)
	}
	ForgetUser(cache, "alice")
	if ParseToken(ctx(), token) != nil || ParseToken(ctx(), oldToken) != nil {
		t.Fatal("tokens made before two-step was turned on must stop working")
	}

	// tokens made after it work, also from the cache
	_, _ = db.Exec(`UPDATE user_totp SET enabled_unix = ? WHERE user_id = 1`, time.Now().Unix()-5)
	ForgetUser(cache, "alice")
	if ParseToken(ctx(), token) == nil || ParseToken(ctx(), token) == nil {
		t.Fatal("a token made after two-step was turned on works")
	}
	if ParseToken(ctx(), oldToken) != nil {
		t.Fatal("from the cache, the old token is still refused")
	}

	// a value cached by 19.70 (the stored value alone) is not trusted
	cache.Set(cache.Context(), "nio:user:alice", stored, time.Minute)
	if ParseToken(ctx(), oldToken) != nil {
		t.Fatal("an old cache value must not skip the check")
	}
}

// Registrations sent at the same moment for one mailbox written different
// ways make one account (19.71: they all passed the check and some failed
// on the same bind_id).
func TestRegistrationsAtOnceMakeOneAccount(t *testing.T) {
	db, _, _ := loginTestEnv(t)
	if _, err := db.Exec(`ALTER TABLE auth ADD COLUMN bind_id INTEGER`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE UNIQUE INDEX auth_bind ON auth (bind_id)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE auth ADD COLUMN token TEXT`); err != nil {
		t.Fatal(err)
	}
	emails := []string{"a.bc@gmail.com", "ab.c@gmail.com", "abc+2@gmail.com", "abc@googlemail.com", "a.b.c@gmail.com", "abc+x@gmail.com"}
	var wg sync.WaitGroup
	errs := make([]error, len(emails))
	for i, email := range emails {
		wg.Add(1)
		go func(i int, email string) {
			defer wg.Done()
			errs[i] = insertNewUser(db, &User{Username: "u" + string(rune('a'+i)), Password: "h", Email: email, Token: "t"})
		}(i, email)
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		} else if !strings.Contains(err.Error(), "email is already taken") {
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("one mailbox, one account: %d", ok)
	}
	// different people at the same moment all get in
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = insertNewUser(db, &User{Username: "p" + string(rune('a'+i)), Password: "h", Email: "p" + string(rune('a'+i)) + "@example.com", Token: "t"})
		}(i)
	}
	wg.Wait()
	for _, err := range errs[:5] {
		if err != nil {
			t.Fatalf("a different mailbox: %v", err)
		}
	}
}
