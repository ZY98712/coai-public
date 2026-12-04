package auth

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func privacyTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db := riskTestDB(t)
	for _, stmt := range []string{
		`ALTER TABLE auth ADD COLUMN email TEXT`,
		`ALTER TABLE auth ADD COLUMN token TEXT`,
		`CREATE TABLE quota (user_id INTEGER PRIMARY KEY, quota REAL, used REAL)`,
		`CREATE TABLE conversation (id INTEGER PRIMARY KEY, user_id INTEGER, conversation_id INTEGER, data TEXT)`,
		`CREATE TABLE apikey (id INTEGER PRIMARY KEY, user_id INTEGER, api_key TEXT)`,
		`CREATE TABLE user_memory (id INTEGER PRIMARY KEY, user_id INTEGER, content TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY, user_id INTEGER, amount INTEGER)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	CreatePrivacyTable(db)
	return db
}

func TestConsentRecord(t *testing.T) {
	db := privacyTestDB(t)
	if HasConsent(db, 101) {
		t.Fatal("consent before agreeing")
	}
	if err := RecordConsent(db, 101, "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	if !HasConsent(db, 101) {
		t.Fatal("no consent after agreeing")
	}
	// agreeing again updates the row
	if err := RecordConsent(db, 101, "203.0.113.10"); err != nil {
		t.Fatal(err)
	}
	var n int
	var ip string
	_ = db.QueryRow(`SELECT COUNT(*), MAX(ip) FROM privacy_consent WHERE user_id = 101`).Scan(&n, &ip)
	if n != 1 || ip != "203.0.113.10" {
		t.Fatalf("rows = %d, ip = %s", n, ip)
	}
	// an older version of the policy asks again
	_, _ = db.Exec(`UPDATE privacy_consent SET version = '2020-01-01' WHERE user_id = 101`)
	if HasConsent(db, 101) {
		t.Fatal("an old version counts as agreed")
	}
}

func TestDeleteAccount(t *testing.T) {
	db := privacyTestDB(t)
	hash, err := HashPassword("secret-pass")
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`UPDATE auth SET password = '` + hash + `', email = 'old1@example.org' WHERE id = 101`,
		`INSERT INTO quota VALUES (101, 42.5, 3)`,
		`INSERT INTO conversation (user_id, conversation_id, data) VALUES (101, 1, 'hi'), (102, 1, 'other')`,
		`INSERT INTO apikey (user_id, api_key) VALUES (101, 'sk-old1')`,
		`INSERT INTO user_memory (user_id, content) VALUES (101, 'likes tea')`,
		`INSERT INTO payment_order (user_id, amount) VALUES (101, 1000)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	_ = RecordConsent(db, 101, "x")
	dir := filepath.Join(t.TempDir(), "run")
	_ = os.MkdirAll(filepath.Join(dir, "storage", "videos", "101"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "storage", "videos", "101", "v.mp4"), []byte("x"), 0o644)
	old, _ := os.Getwd()
	_ = os.Chdir(dir)
	defer os.Chdir(old)

	u := &User{ID: 101, Username: "old1"}
	if err := DeleteAccount(db, nil, u, "secret-pass", "删除"); err != ErrDeleteConfirm {
		t.Fatalf("wrong confirm word: %v", err)
	}
	if err := DeleteAccount(db, nil, u, "wrong", "注销"); err != ErrDeletePassword {
		t.Fatalf("wrong password: %v", err)
	}
	if err := DeleteAccount(db, nil, &User{ID: 103, Username: "boss"}, "x", "注销"); err != ErrDeleteAdmin {
		t.Fatalf("admin: %v", err)
	}
	if err := DeleteAccount(db, nil, u, "secret-pass", " 注销 "); err != nil {
		t.Fatal(err)
	}

	count := func(q string) int {
		var n int
		if err := db.QueryRow(q).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(`SELECT COUNT(*) FROM conversation WHERE user_id = 101`) != 0 ||
		count(`SELECT COUNT(*) FROM apikey WHERE user_id = 101`) != 0 ||
		count(`SELECT COUNT(*) FROM user_memory WHERE user_id = 101`) != 0 ||
		count(`SELECT COUNT(*) FROM privacy_consent WHERE user_id = 101`) != 0 {
		t.Fatal("the account's data is left")
	}
	if count(`SELECT COUNT(*) FROM conversation WHERE user_id = 102`) != 1 {
		t.Fatal("another account's data was deleted")
	}
	if count(`SELECT COUNT(*) FROM payment_order WHERE user_id = 101`) != 1 {
		t.Fatal("payment orders must be kept")
	}
	var quota float64
	_ = db.QueryRow(`SELECT quota FROM quota WHERE user_id = 101`).Scan(&quota)
	if quota != 0 {
		t.Fatalf("points left: %v", quota)
	}
	var name, email, pass string
	var banned bool
	_ = db.QueryRow(`SELECT username, email, password, is_banned FROM auth WHERE id = 101`).Scan(&name, &email, &pass, &banned)
	if name != "deleted-101" || email != "deleted-101@deleted.invalid" || !banned {
		t.Fatalf("account not locked: %s %s %v", name, email, banned)
	}
	if ok, _ := CheckPassword(pass, "secret-pass"); ok {
		t.Fatal("the old password still works")
	}
	if _, err := os.Stat(filepath.Join("storage", "videos", "101")); !os.IsNotExist(err) {
		t.Fatal("videos left")
	}
	// the username and email can be registered again
	if IsUserExist(db, "old1") {
		t.Fatal("the username is still taken")
	}

	// "deleted-102" taken in advance (19.71): the account gets another
	// placeholder, and nothing is deleted before the rename
	if _, err := db.Exec(`INSERT INTO auth (id, username, password) VALUES (900, 'deleted-102', 'x')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE auth SET password = ? WHERE id = 102`, hash); err != nil {
		t.Fatal(err)
	}
	if err := DeleteAccount(db, nil, &User{ID: 102, Username: "old2"}, "secret-pass", "注销"); err != nil {
		t.Fatalf("the placeholder was taken: %v", err)
	}
	_ = db.QueryRow(`SELECT username FROM auth WHERE id = 102`).Scan(&name)
	if !strings.HasPrefix(name, "deleted-102-") {
		t.Fatalf("another placeholder: %s", name)
	}
	if count(`SELECT COUNT(*) FROM conversation WHERE user_id = 102`) != 0 {
		t.Fatal("the data of 102 is left")
	}
	if validateUsername("deleted-5") || validateUsername("Deleted-77") || !validateUsername("delete-me") {
		t.Fatal("usernames starting with deleted- are refused at registration")
	}
}
