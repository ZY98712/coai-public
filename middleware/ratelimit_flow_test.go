package middleware

import (
	"chat/auth"
	"chat/connection"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

type flowServer struct {
	handler http.Handler
	cache   *redis.Client
	db      *sql.DB
	key     string
	hits    map[string]int
}

func (f *flowServer) send(method, path string) (int, string) {
	req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
	req.Header.Set("x-api-key", f.key)
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

// newFlowServer builds the production request flow: the doubled-/v1 fix in
// front of gin, serve_static re-dispatching /v1/* as /api/v1/* (so the
// global middleware runs twice), the JSON 404 for unknown API paths, a real
// Redis and a sub-key with the given rate limit. Set REDIS_TEST_ADDR to run.
func newFlowServer(t *testing.T, rateLimit int) *flowServer {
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
	viper.Set("serve_static", true)
	t.Cleanup(func() { viper.Set("serve_static", false) })

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "flow.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, stmt := range []string{
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT UNIQUE, password TEXT, is_banned BOOLEAN DEFAULT FALSE, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE apikey (id INTEGER PRIMARY KEY, user_id INTEGER, api_key TEXT)`,
		`INSERT INTO auth (id, username, password) VALUES (1, 'alice', 'h')`,
		`INSERT INTO apikey (user_id, api_key) VALUES (1, 'sk-main-test-key')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	connection.CreateApiTokenTable(db)
	user := &auth.User{Username: "alice"}
	token, err := user.CreateToken(db, auth.ApiToken{Name: "flow", Quota: 10, RateLimit: rateLimit})
	if err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(BuiltinMiddleWare(db, cache))
	engine.Use(AuthMiddleware())
	f := &flowServer{cache: cache, db: db, key: token.ApiKey, hits: map[string]int{}}
	for _, p := range []string{"/api/v1/messages", "/api/v1/messages/count_tokens", "/api/v1/chat/completions", "/api/v1/responses"} {
		path := p
		engine.POST(path, func(c *gin.Context) { f.hits[path]++; c.String(200, "ok") })
	}
	engine.Any("/v1/*path", func(c *gin.Context) {
		c.Request.URL.Path = "/api" + c.Request.URL.Path
		engine.HandleContext(c)
	})
	engine.NoRoute(utils.StaticNoRouteForTest)
	f.handler = utils.PathNormalizer(engine.Handler())
	return f
}

func minuteKey() string { return strconv.FormatInt(time.Now().Unix()/60, 10) }

// TestSubKeyRateLimitThroughStaticRedirect: each request counts once even
// though the middleware runs on both passes.
func TestSubKeyRateLimitThroughStaticRedirect(t *testing.T) {
	f := newFlowServer(t, 1)
	startMinute := minuteKey()

	if code, _ := f.send("POST", "/v1/messages/count_tokens"); code != 200 {
		t.Fatalf("count_tokens: %d", code)
	}
	if code, _ := f.send("POST", "/v1/messages"); code != 200 {
		t.Fatalf("first request in the minute must pass, got %d", code)
	}
	if code, _ := f.send("POST", "/v1/messages"); code != http.StatusTooManyRequests {
		t.Fatalf("second request in the minute must get 429, got %d", code)
	}
	if code, _ := f.send("POST", "/api/v1/messages"); code != http.StatusTooManyRequests {
		t.Fatalf("a direct /api call shares the same count, got %d", code)
	}
	if f.hits["/api/v1/messages"] != 1 {
		t.Fatalf("the handler must run once, ran %d times", f.hits["/api/v1/messages"])
	}
	if minuteKey() != startMinute {
		t.Skip("crossed a minute boundary; counts are split")
	}
	if n, _ := f.cache.Get(f.cache.Context(), "token-rpm:1:"+startMinute).Int(); n != 3 {
		t.Fatalf("each request must count exactly once: counter %d after 3 requests", n)
	}
}

// TestDoubledV1AndUnknownPaths: a client that sends /v1/v1/... reaches the
// real API; an unsupported API path gets a JSON error, never the website.
func TestDoubledV1AndUnknownPaths(t *testing.T) {
	f := newFlowServer(t, 0)

	for _, path := range []string{"/v1/v1/chat/completions", "/api/v1/v1/chat/completions", "/v1/v1/messages"} {
		if code, body := f.send("POST", path); code != 200 {
			t.Fatalf("%s must reach the API, got %d %s", path, code, body)
		}
	}
	if f.hits["/api/v1/chat/completions"] != 2 || f.hits["/api/v1/messages"] != 1 {
		t.Fatalf("handler hits: %v", f.hits)
	}

	// Sub-keys may call /v1/responses (Codex).
	if code, body := f.send("POST", "/v1/responses"); code != 200 || f.hits["/api/v1/responses"] != 1 {
		t.Fatalf("sub-key on /v1/responses: %d %s", code, body)
	}

	// A main API key passes the key check; an unknown path gets JSON.
	req := httptest.NewRequest("POST", "/v1/files", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer sk-main-test-key")
	req.Header.Set("User-Agent", "AgentApp/2.1")
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `"not_found_error"`) {
		t.Fatalf("main key on /v1/files must get a JSON 404, got %d %s", w.Code, w.Body.String())
	}

	// Sub-keys may only call the model APIs: /v1/files is refused.
	if code, body := f.send("POST", "/v1/files"); code != http.StatusForbidden || !strings.Contains(body, "only be used for the /v1 model apis") {
		t.Fatalf("sub-key on /v1/files: %d %s", code, body)
	}
}

// TestKeyRefusalsClientsCanTellApart: a key whose quota is used up is a
// billing problem (402) and an IP blocked after many wrong keys is a 429, so
// clients such as the Claude desktop app do not tell the user that the key
// they entered is wrong.
func TestKeyRefusalsClientsCanTellApart(t *testing.T) {
	f := newFlowServer(t, 0)

	if _, err := f.db.Exec(`UPDATE api_token SET used_quota = quota`); err != nil {
		t.Fatal(err)
	}
	code, body := f.send("POST", "/v1/messages")
	if code != http.StatusPaymentRequired || !strings.Contains(body, `"billing_error"`) || !strings.Contains(body, "额度已用完") {
		t.Fatalf("used-up key: got %d %s", code, body)
	}

	// httptest requests come from 192.0.2.1.
	f.cache.Set(f.cache.Context(), ":ip-rate:192.0.2.1", 51, time.Minute)
	code, body = f.send("POST", "/v1/messages")
	if code != http.StatusTooManyRequests || !strings.Contains(body, `"rate_limit_error"`) || !strings.Contains(body, "20 分钟") {
		t.Fatalf("blocked ip: got %d %s", code, body)
	}
	if f.hits["/api/v1/messages"] != 0 {
		t.Fatal("refused requests must not reach the handler")
	}
}
