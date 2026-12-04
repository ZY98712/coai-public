package manager

import (
	"chat/auth"
	"chat/channel"
	"chat/connection"
	"chat/globals"
	"database/sql"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

// Codex-style stream: 10000 input tokens of which 9000 cached, 300 output
// (200 of them reasoning).
const sampleResponsesStream = "event: response.created\n" +
	`data: {"type":"response.created","response":{"id":"resp_1","status":"in_progress"}}` + "\n\n" +
	"event: response.output_text.delta\n" +
	`data: {"type":"response.output_text.delta","delta":"Hello"}` + "\n\n" +
	"event: response.function_call_arguments.delta\n" +
	`data: {"type":"response.function_call_arguments.delta","delta":"{\"cmd\":\"ls\"}"}` + "\n\n" +
	"event: response.completed\n" +
	`data: {"type":"response.completed","response":{"id":"resp_1","status":"completed","usage":{"input_tokens":10000,"input_tokens_details":{"cached_tokens":9000},"output_tokens":300,"output_tokens_details":{"reasoning_tokens":200},"total_tokens":10300}}}` + "\n\n"

// gpt-6.1-sol cached input is 0.05x (OpenAI pricing): 1000 + 9000*0.05 =
// 1450 input-equivalent tokens at 1 point/1K, plus 300 output at 2/1K.
const wantResponsesQuota = 1.45 + 0.6

func TestUpstreamResponsesURL(t *testing.T) {
	cases := map[string]string{
		"https://api.openai.com":     "https://api.openai.com/v1/responses",
		"https://api.openai.com/v1":  "https://api.openai.com/v1/responses",
		"https://api.x.ai/v1/":       "https://api.x.ai/v1/responses",
		" https://proxy.example.com": "https://proxy.example.com/v1/responses",
	}
	for in, want := range cases {
		if got := upstreamResponsesURL(in, ""); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
	if got := upstreamResponsesURL("https://api.openai.com/v1", "/compact"); got != "https://api.openai.com/v1/responses/compact" {
		t.Errorf("compact: %s", got)
	}
}

func TestResponsesUsageReasoningOutsideOutput(t *testing.T) {
	in, out, total := 100, 50, 180 // reasoning reported outside output_tokens
	u := (&responsesUsage{InputTokens: &in, OutputTokens: &out, TotalTokens: &total}).tokenUsage()
	if *u.OutputTokens != 80 {
		t.Fatalf("reasoning outside output_tokens must still be billed once: %d", *u.OutputTokens)
	}
	total = 150
	u = (&responsesUsage{InputTokens: &in, OutputTokens: &out, TotalTokens: &total}).tokenUsage()
	if *u.OutputTokens != 50 {
		t.Fatalf("OpenAI-style usage: %d", *u.OutputTokens)
	}
}

func TestCollectTextSkipsEncryptedReasoningAndDataURLs(t *testing.T) {
	raw := json.RawMessage(`[{"type":"reasoning","encrypted_content":"` + strings.Repeat("A", 5000) + `"},
		{"role":"user","content":[{"type":"input_text","text":"hi"},{"type":"input_image","image_url":"data:image/png;base64,` + strings.Repeat("B", 5000) + `"}]}]`)
	var out strings.Builder
	collectText(raw, &out)
	if strings.Contains(out.String(), "AAAA") || strings.Contains(out.String(), "BBBB") {
		t.Fatal("encrypted reasoning and data URLs must not count as prompt text")
	}
	if !strings.Contains(out.String(), "hi") {
		t.Fatalf("text must be kept: %q", out.String())
	}
}

func TestRelayResponsesStreamPassesThroughAndBills(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sampleResponsesStream)), Header: http.Header{}}
	buffer := testBuffer("gpt-6.1-sol")
	if err := relayResponsesStream(c, resp, buffer, func() {}); err != nil {
		t.Fatal(err)
	}
	if w.Body.String() != sampleResponsesStream {
		t.Fatalf("the stream must be passed through unchanged:\n%s", w.Body.String())
	}
	if buffer.CountInputToken() != 10000 || buffer.CountOutputToken(false) != 300 || buffer.UsageSource() != "upstream" {
		t.Fatalf("usage: in %d out %d source %s", buffer.CountInputToken(), buffer.CountOutputToken(false), buffer.UsageSource())
	}
	if math.Abs(float64(buffer.GetQuota())-wantResponsesQuota) > 1e-4 {
		t.Fatalf("quota: got %v want %v", buffer.GetQuota(), wantResponsesQuota)
	}
}

func TestRelayResponsesJSONBills(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body := `{"id":"resp_2","object":"response","output":[{"type":"message","content":[{"type":"output_text","text":"Hello"}]}],"usage":{"input_tokens":10000,"input_tokens_details":{"cached_tokens":9000},"output_tokens":300,"output_tokens_details":{"reasoning_tokens":200},"total_tokens":10300}}`
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
	buffer := testBuffer("gpt-6.1-sol")
	if err := relayResponsesJSON(c, resp, buffer, false); err != nil {
		t.Fatal(err)
	}
	if w.Body.String() != body {
		t.Fatal("the body must be passed through unchanged")
	}
	if math.Abs(float64(buffer.GetQuota())-wantResponsesQuota) > 1e-4 {
		t.Fatalf("quota: got %v want %v", buffer.GetQuota(), wantResponsesQuota)
	}
}

func TestRelayResponsesStreamWithoutUsageEstimates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	cut := strings.Split(sampleResponsesStream, "event: response.completed")[0]
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(cut)), Header: http.Header{}}
	buffer := testBuffer("gpt-6.1-sol")
	_ = relayResponsesStream(c, resp, buffer, func() {})
	if buffer.IsEmpty() || buffer.CountOutputToken(false) == 0 || buffer.GetQuota() <= 0 || buffer.UsageSource() == "upstream" {
		t.Fatalf("a cut stream must still be estimated and charged: out %d quota %v source %s",
			buffer.CountOutputToken(false), buffer.GetQuota(), buffer.UsageSource())
	}
}

// TestResponsesRelayEndToEnd sends a Codex-style request through the relay
// to a fake OpenAI upstream configured as a channel, and checks the upstream
// request, the passthrough and the charge.
func TestResponsesRelayEndToEnd(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR not set (request statistics need Redis)")
	}
	cache := redis.NewClient(&redis.Options{Addr: addr})
	defer cache.Close()
	oldCache := connection.Cache
	connection.Cache = cache
	t.Cleanup(func() { connection.Cache = oldCache })

	var gotAuth, gotPath, gotModel string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.Path
		var body map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotModel, _ = body["model"].(string)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, sampleResponsesStream)
	}))
	defer upstream.Close()

	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	viper.Set("channel", []map[string]interface{}{{
		"id": 1, "name": "openai-test", "type": "openai", "priority": 0, "weight": 1,
		"models": []string{"gpt-6.2-sol"}, "retry": 1, "secret": "sk-upstream",
		"endpoint": upstream.URL + "/v1", "state": true, "group": []string{},
	}})
	viper.Set("charge", []map[string]interface{}{{
		"id": 1, "type": globals.TokenBilling, "models": []string{"gpt-6.2-sol"}, "input": 1, "output": 2,
	}})
	t.Cleanup(func() { viper.Set("channel", nil); viper.Set("charge", nil) })
	channel.InitManager()

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "resp.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	connection.CreateUserTable(db)
	connection.CreateQuotaTable(db)
	connection.CreateSubscriptionTable(db)
	connection.CreateApiTokenTable(db)
	connection.CreateUsageLogTable(db)
	for _, stmt := range []string{
		// CreateUserTable already made root (id 1); alice is id 2.
		`INSERT INTO auth (id, username, password, email, is_admin, bind_id, token) VALUES (2, 'alice', 'h', 'a@example.com', 0, 2, 't')`,
		`INSERT INTO quota (user_id, quota, used) VALUES (2, 100, 0)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/responses",
		strings.NewReader(`{"model":"gpt-6.2-sol","stream":true,"input":[{"role":"user","content":"ls"}],"tools":[{"type":"function","name":"shell"}]}`))
	c.Set("db", db)
	c.Set("cache", cache)
	c.Set("user", "alice")
	c.Set("agent", "api")
	c.Set(auth.TokenContextKey, &auth.TokenContext{Id: 0})

	ResponsesRelayAPI(c)

	if w.Code != 200 || w.Body.String() != sampleResponsesStream {
		t.Fatalf("client response: %d\n%s", w.Code, w.Body.String())
	}
	if gotPath != "/v1/responses" || gotAuth != "Bearer sk-upstream" || gotModel != "gpt-6.2-sol" {
		t.Fatalf("upstream request: path %s auth %q model %s", gotPath, gotAuth, gotModel)
	}
	var balance, logged float64
	if err := db.QueryRow(`SELECT quota FROM quota WHERE user_id = 2`).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if math.Abs(balance-(100-wantResponsesQuota)) > 1e-4 {
		t.Fatalf("balance must be charged %v once, now %v", wantResponsesQuota, balance)
	}
	if err := db.QueryRow(`SELECT quota FROM usage_log`).Scan(&logged); err != nil || math.Abs(logged-wantResponsesQuota) > 1e-4 {
		t.Fatalf("usage row: %v %v", logged, err)
	}
}

// TestResponsesUsageCacheWrites reads the usage example of OpenAI's prompt
// caching guide.
func TestResponsesUsageCacheWrites(t *testing.T) {
	var u responsesUsage
	if err := json.Unmarshal([]byte(`{"input_tokens":12000,"output_tokens":100,"input_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000,"cache_write_tokens_details":{"ttl_30m_tokens":3000,"ttl_12h_tokens":4000}}}`), &u); err != nil {
		t.Fatal(err)
	}
	got := u.tokenUsage()
	if *got.InputTokens != 12000 || *got.CacheReadTokens != 4000 || *got.CacheWriteTokens != 7000 || *got.CacheWrite1hTokens != 4000 {
		t.Fatalf("usage: %+v", got)
	}
}
