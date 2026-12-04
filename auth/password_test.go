package auth

import (
	"chat/globals"
	"chat/utils"
	"database/sql"
	"encoding/base64"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/golang-jwt/jwt/v4"
	"github.com/spf13/viper"
)

func TestPasswordHashing(t *testing.T) {
	long := strings.Repeat("密", 36) // 108 bytes: more than bcrypt reads
	for _, password := range []string{"secret123", long} {
		hash, err := HashPassword(password)
		if err != nil || !isBcryptHash(hash) {
			t.Fatalf("hash: %q %v", hash, err)
		}
		if ok, upgrade := CheckPassword(hash, password); !ok || upgrade {
			t.Fatal("the right password")
		}
		if ok, _ := CheckPassword(hash, password+"x"); ok {
			t.Fatal("a wrong password")
		}
	}
	if ok, _ := CheckPassword(mustHash(t, long), strings.Repeat("密", 35)+"码"); ok {
		t.Fatal("a long password is checked whole (not cut at 72 bytes)")
	}
	a, _ := HashPassword("same-password")
	b, _ := HashPassword("same-password")
	if a == b {
		t.Fatal("salted: the same password is stored differently")
	}

	legacy := utils.Sha2Encrypt("old-password")
	if ok, upgrade := CheckPassword(legacy, "old-password"); !ok || !upgrade {
		t.Fatal("an old value works once and is to be replaced")
	}
	if ok, _ := CheckPassword(legacy, "other"); ok {
		t.Fatal("an old value with a wrong password")
	}
	for _, bad := range []string{"", "plain", strings.Repeat("z", 64)} {
		if ok, _ := CheckPassword(bad, "plain"); ok {
			t.Fatalf("not a stored value: %q", bad)
		}
	}
}

func mustHash(t *testing.T, password string) string {
	t.Helper()
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestTokenCarriesNoPasswordValue(t *testing.T) {
	viper.Set("secret", "test-secret-test-secret-test-secret")
	stored := mustHash(t, "secret123")
	token, err := (&User{Username: "alice", Password: stored}).GenerateToken()
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	if strings.Contains(string(payload), stored) || strings.Contains(string(payload), "password") {
		t.Fatalf("the token shows the stored value: %s", payload)
	}

	version := passwordVersion(stored)
	if !tokenMatches(version, "", stored) || tokenMatches(version, "", mustHash(t, "secret123")) {
		t.Fatal("a new token works until the password changes")
	}
	legacy := utils.Sha2Encrypt("secret123")
	if !tokenMatches("", legacy, legacy) {
		t.Fatal("a token made before the change keeps working")
	}
	if tokenMatches("", legacy, stored) || tokenMatches("", stored, stored) {
		t.Fatal("once the value is bcrypt, an old token (or one carrying the bcrypt value) does not work")
	}
	if tokenMatches("", "", legacy) || tokenMatches(version, "", "") {
		t.Fatal("empty")
	}
	if _, err := (&User{Username: "nobody"}).GenerateToken(); err == nil {
		t.Fatal("no token without a stored value")
	}
}

// loginTestEnv: a SQLite database with the auth table, and the test Redis
// (REDIS_TEST_ADDR) for the login cache.
func loginTestEnv(t *testing.T) (*sql.DB, *redis.Client, func() *gin.Context) {
	t.Helper()
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR not set")
	}
	cache := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { _ = cache.Close() })
	cache.FlushDB(cache.Context())

	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "login.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT UNIQUE, email TEXT, password TEXT, is_banned BOOLEAN DEFAULT FALSE, is_admin BOOLEAN DEFAULT FALSE)`); err != nil {
		t.Fatal(err)
	}
	viper.Set("secret", "test-secret-test-secret-test-secret")
	gin.SetMode(gin.TestMode)
	ctx := func() *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/", nil)
		c.Set("db", db)
		c.Set("cache", cache)
		return c
	}
	return db, cache, ctx
}

func TestLoginUpgradesOldPasswordsAndOldTokensKeepWorking(t *testing.T) {
	db, cache, ctx := loginTestEnv(t)
	legacy := utils.Sha2Encrypt("old-password")
	if _, err := db.Exec(`INSERT INTO auth (id, username, email, password) VALUES (1, 'alice', 'alice@example.com', ?), (2, 'bob@example.com', 'bob2@example.com', ?)`,
		legacy, mustHash(t, "bob-password")); err != nil {
		t.Fatal(err)
	}

	// a token made before this change (it carries the old stored value)
	oldToken, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"username": "alice", "password": legacy, "exp": float64(4102444800),
	}).SignedString([]byte(viper.GetString("secret")))
	if ParseToken(ctx(), oldToken) == nil {
		t.Fatal("an old token works after the update")
	}

	if _, err := Login(ctx(), LoginForm{Username: "alice", Password: "wrong-password"}); err == nil {
		t.Fatal("a wrong password")
	}
	token, err := Login(ctx(), LoginForm{Username: "alice@example.com", Password: "old-password"})
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	_ = db.QueryRow("SELECT password FROM auth WHERE id = 1").Scan(&stored)
	if !isBcryptHash(stored) {
		t.Fatalf("the old value is replaced at login: %q", stored)
	}
	if u := ParseToken(ctx(), token); u == nil || u.Username != "alice" || u.Password != stored {
		t.Fatal("the new token works")
	}
	if ParseToken(ctx(), oldToken) != nil {
		t.Fatal("after the upgrade the old token (carrying the old value) stops working")
	}
	if _, err := Login(ctx(), LoginForm{Username: "alice", Password: "old-password"}); err != nil {
		t.Fatal("the password still works after the upgrade")
	}

	// a username that looks like another account's email: each is tried
	if _, err := Login(ctx(), LoginForm{Username: "bob@example.com", Password: "bob-password"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Login(ctx(), LoginForm{Username: "nobody", Password: "whatever1"}); err == nil {
		t.Fatal("no account")
	}

	// banned: the token stops working at once (the cache is cleared)
	if ParseToken(ctx(), token) == nil {
		t.Fatal("cached")
	}
	_, _ = db.Exec("UPDATE auth SET is_banned = TRUE WHERE id = 1")
	ForgetUser(cache, "alice")
	if ParseToken(ctx(), token) != nil {
		t.Fatal("a banned account cannot use its token")
	}
	if _, err := Login(ctx(), LoginForm{Username: "alice", Password: "old-password"}); err == nil {
		t.Fatal("a banned account cannot log in")
	}
	_, _ = db.Exec("UPDATE auth SET is_banned = FALSE WHERE id = 1")
	ForgetUser(cache, "alice")

	// a new password: tokens made before it stop working
	u := &User{ID: 1, Username: "alice"}
	if err := u.UpdatePassword(db, cache, "new-password"); err != nil {
		t.Fatal(err)
	}
	if ParseToken(ctx(), token) != nil {
		t.Fatal("a token from before the password change")
	}

	// a token signed some other way
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"username": "alice", "pv": "x", "exp": float64(4102444800)}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	if ParseToken(ctx(), none) != nil {
		t.Fatal("unsigned token")
	}
}

func TestWrongCodesThrowTheCodeAway(t *testing.T) {
	_, cache, ctx := loginTestEnv(t)
	c := ctx()
	setCode(c, cache, "a@example.com", "123456")
	for i := 0; i < codeMaxTries-1; i++ {
		if checkCode(c, cache, "a@example.com", "000000") {
			t.Fatal("wrong code")
		}
	}
	if !checkCode(c, cache, "a@example.com", "123456") {
		t.Fatal("the right code within the tries")
	}
	setCode(c, cache, "a@example.com", "654321")
	for i := 0; i < codeMaxTries; i++ {
		checkCode(c, cache, "a@example.com", "111111")
	}
	if checkCode(c, cache, "a@example.com", "654321") {
		t.Fatal("after 5 wrong codes even the right one no longer works")
	}
	setCode(c, cache, "a@example.com", "777777")
	if !checkCode(c, cache, "a@example.com", "777777") {
		t.Fatal("a new code works")
	}
}
