package auth

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/spf13/viper"
)

// RFC 6238 test vector (SHA1, secret "12345678901234567890", T = 59 s):
// 94287082, last 6 digits 287082.
func TestTOTPVector(t *testing.T) {
	secret := b32.EncodeToString([]byte("12345678901234567890"))
	if got := totpCode(secret, 59/30); got != "287082" {
		t.Fatalf("code %s", got)
	}
	if matchTOTP(secret, "287082", time.Unix(59, 0)) != 1 || matchTOTP(secret, "287082", time.Unix(59+30, 0)) != 1 {
		t.Fatal("drift of one step not accepted")
	}
	if matchTOTP(secret, "287082", time.Unix(59+90, 0)) != 0 {
		t.Fatal("an old code accepted")
	}
}

func TestTwoFactorFlow(t *testing.T) {
	viper.Set("secret", "test-secret-for-2fa")
	db := privacyTestDB(t)
	CreateTwoFactorTable(db)
	hash, _ := HashPassword("pass-old1")
	_, _ = db.Exec(`UPDATE auth SET password = ? WHERE id = 101`, hash)

	secret, uri, err := TwoFactorSetup(db, 101, "old1")
	if err != nil || len(secret) < 16 || uri == "" {
		t.Fatalf("setup: %v %s", err, uri)
	}
	var stored string
	_ = db.QueryRow(`SELECT secret FROM user_totp WHERE user_id = 101`).Scan(&stored)
	if stored == secret {
		t.Fatal("the secret is stored in plain text")
	}
	if TwoFactorEnabled(db, 101) {
		t.Fatal("enabled before the first code")
	}
	if _, err := TwoFactorEnable(db, 101, "000000"); err != ErrTwoFactorCode {
		t.Fatalf("wrong code: %v", err)
	}
	now := time.Now()
	codes, err := TwoFactorEnable(db, 101, totpCode(secret, now.Unix()/30))
	if err != nil || len(codes) != 10 || !TwoFactorEnabled(db, 101) {
		t.Fatalf("enable: %v %v", err, codes)
	}
	// the code used to enable cannot be used again
	if err := TwoFactorVerify(db, 101, totpCode(secret, now.Unix()/30)); err == nil {
		t.Fatal("a used code accepted again")
	}
	// the next step's code works once
	next := totpCode(secret, now.Unix()/30+1)
	if err := TwoFactorVerify(db, 101, next); err != nil {
		t.Fatalf("next code: %v", err)
	}
	if err := TwoFactorVerify(db, 101, next); err == nil {
		t.Fatal("replay accepted")
	}
	// a backup code works once
	if err := TwoFactorVerify(db, 101, codes[3]); err != nil {
		t.Fatalf("backup code: %v", err)
	}
	if err := TwoFactorVerify(db, 101, codes[3]); err == nil {
		t.Fatal("backup code reused")
	}
	if TwoFactorBackupsLeft(db, 101) != 9 {
		t.Fatal("backup count")
	}

	// the login ticket
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr != "" {
		cache := redis.NewClient(&redis.Options{Addr: addr})
		defer cache.Close()
		cache.Del(context.Background(), twoFactorFailKey(101), twoFactorFailKey(102))
		ticket, err := newTwoFactorTicket(cache, 101)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 4; i++ {
			if _, err := LoginTwoFactor(db, cache, ticket, "111111"); err != ErrTwoFactorCode {
				t.Fatalf("wrong code %d: %v", i, err)
			}
		}
		if _, err := LoginTwoFactor(db, cache, ticket, "111111"); err != ErrTwoFactorTicket {
			t.Fatalf("5th wrong code should end the ticket: %v", err)
		}
		ticket, _ = newTwoFactorTicket(cache, 101)
		token, err := LoginTwoFactor(db, cache, ticket, codes[5])
		if err != nil || token == "" {
			t.Fatalf("login with a backup code: %v", err)
		}
		if _, err := LoginTwoFactor(db, cache, ticket, codes[6]); err != ErrTwoFactorTicket {
			t.Fatal("a ticket used twice")
		}

		// wrong codes are counted per account: new tickets do not reset them
		for i := 0; i < twoFactorMaxFails; i++ {
			ticket, _ = newTwoFactorTicket(cache, 101)
			if _, err := LoginTwoFactor(db, cache, ticket, "111111"); err != ErrTwoFactorCode {
				t.Fatalf("wrong code %d: %v", i, err)
			}
		}
		ticket, _ = newTwoFactorTicket(cache, 101)
		if _, err := LoginTwoFactor(db, cache, ticket, codes[7]); err != ErrTwoFactorLocked {
			t.Fatalf("the account should be locked even with a right code: %v", err)
		}
		if err := TwoFactorDisable(db, cache, &User{ID: 101, Username: "old1"}, "pass-old1", codes[7]); err != ErrTwoFactorLocked {
			t.Fatalf("turning it off is locked too: %v", err)
		}
		cache.Del(context.Background(), twoFactorFailKey(101))
	}

	// admins cannot turn it off; others with password and code
	if err := TwoFactorDisable(db, nil, &User{ID: 103, Username: "boss"}, "x", "x"); err != ErrTwoFactorAdmin {
		t.Fatalf("admin disable: %v", err)
	}
	if err := TwoFactorDisable(db, nil, &User{ID: 101, Username: "old1"}, "wrong", codes[0]); err == nil {
		t.Fatal("disabled with a wrong password")
	}
	if err := TwoFactorDisable(db, nil, &User{ID: 101, Username: "old1"}, "pass-old1", codes[0]); err != nil || TwoFactorEnabled(db, 101) {
		t.Fatalf("disable: %v", err)
	}
}
