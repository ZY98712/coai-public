package middleware

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSubKeyPaths(t *testing.T) {
	allowed := []string{
		"/v1/chat/completions", "/api/v1/chat/completions",
		"/v1/images/generations", "/v1/images/edits", "/v1/videos", "/v1/videos/abc/content",
		"/v1/models", "/v1/charge",
		"/v1/messages", "/api/v1/messages", "/v1/messages/count_tokens",
		"/v1/responses", "/api/v1/responses", "/v1/responses/compact",
	}
	denied := []string{
		"/apikey", "/api/apikey", "/resetkey", "/buy", "/subscribe", "/userinfo", "/quota",
		"/v1/list_keys", "/v1/update_key", "/v1/delete_key",
		"/conversation/list", "/admin/charge/list", "/v1/chat/completionsX",
	}
	for _, p := range allowed {
		if !isSubKeyPath(p) {
			t.Errorf("%s should be allowed for sub-keys", p)
		}
	}
	for _, p := range denied {
		if isSubKeyPath(p) {
			t.Errorf("%s must not be reachable with a sub-key", p)
		}
	}
}

func TestRateLimitedRequests(t *testing.T) {
	type req struct {
		method, path string
		static       bool
	}
	counted := []req{
		{"POST", "/v1/chat/completions", false}, {"POST", "/api/v1/chat/completions", true},
		{"POST", "/v1/messages", false}, {"POST", "/api/v1/messages", true},
		{"POST", "/v1/images/generations", false}, {"POST", "/api/v1/videos", true},
		{"POST", "/v1/images/edits", false}, {"POST", "/api/v1/images/edits", true},
		{"POST", "/v1/responses", false}, {"POST", "/api/v1/responses", true},
		// 19.101: these spent points without being counted
		{"POST", "/v1/responses/compact", false}, {"POST", "/api/v1/responses/compact", true},
		{"GET", "/v1/realtime", false}, {"GET", "/api/v1/realtime", true},
	}
	notCounted := []req{
		// serve_static: the first pass on /v1/* is re-dispatched as /api/v1/*
		// and counted there, so it must not count here as well.
		{"POST", "/v1/messages", true}, {"POST", "/v1/chat/completions", true},
		{"GET", "/v1/models", false}, {"POST", "/v1/messages/count_tokens", false},
		{"POST", "/api/v1/messages/count_tokens", true}, {"GET", "/v1/videos/abc", false},
		{"GET", "/v1/videos/abc/content", false}, {"GET", "/api/v1/market", true},
		{"OPTIONS", "/v1/chat/completions", false},
		{"GET", "/v1/realtime", true}, {"GET", "/v1/mcp", false}, {"POST", "/v1/mcp", false},
		{"GET", "/v1/chat/completions", false},
	}
	for _, r := range counted {
		if !isRateLimitedRequest(r.method, r.path, r.static) {
			t.Errorf("%s %s (serve_static=%v) must count against the key's rate limit", r.method, r.path, r.static)
		}
	}
	for _, r := range notCounted {
		if isRateLimitedRequest(r.method, r.path, r.static) {
			t.Errorf("%s %s (serve_static=%v) must not count against the key's rate limit", r.method, r.path, r.static)
		}
	}
}

func TestRejectedKeyMessageNeverHasTheKey(t *testing.T) {
	key := "sk-SECRETSECRETSECRETSECRETSECRETSECRETSECRETSECRET"
	msg := rejectedKeyMessage("POST", "/v1/responses", 403, "path is not a model api a sub-key may call",
		"sub-key #8", "SomeApp/1.0\nINJECTED")
	want := "[api-key] rejected POST /v1/responses with 403: path is not a model api a sub-key may call (sub-key #8, ua: SomeApp/1.0 INJECTED)"
	if msg != want {
		t.Fatalf("got  %s\nwant %s", msg, want)
	}
	if strings.Contains(msg, key) {
		t.Fatal("the key must never be logged")
	}
}

func TestCORSPreflightAllowsSDKHeaders(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(CORSMiddleware())
	r.POST("/v1/chat/completions", func(c *gin.Context) { c.Status(200) })
	w := httptest.NewRecorder()
	req := httptest.NewRequest("OPTIONS", "/v1/chat/completions", nil)
	req.Header.Set("Origin", "https://lobechat.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	req.Header.Set("Access-Control-Request-Headers", "authorization,content-type,x-stainless-os,x-api-key,anthropic-version")
	r.ServeHTTP(w, req)
	allowed := strings.ToLower(w.Header().Get("Access-Control-Allow-Headers"))
	if w.Code != 200 || !strings.Contains(allowed, "x-stainless-os") || !strings.Contains(allowed, "x-api-key") {
		t.Fatalf("preflight: %d %q", w.Code, allowed)
	}
}

func TestAccountKeyPaths(t *testing.T) {
	for _, p := range []string{
		"/v1/chat/completions", "/api/v1/messages", "/v1/models", "/v1/list_keys", "/v1/realtime",
		"/dashboard/billing/usage", "/api/dashboard/billing/subscription",
	} {
		if !isAccountKeyPath(p) {
			t.Errorf("%s is an api the account key may call", p)
		}
	}
	for _, p := range []string{
		"/admin/user/list", "/api/admin/user/root", "/userinfo", "/reset", "/apikey/reset",
		"/buy", "/conversation/list", "/api/affiliate/withdraw", "/v1x", "/api/v2/x",
	} {
		if isAccountKeyPath(p) {
			t.Errorf("%s needs the website login", p)
		}
	}
}

// 19.108: the Gemini API format (Gemini CLI, Antigravity, GenAI SDKs).
func TestGeminiFormatPaths(t *testing.T) {
	for _, p := range []string{
		"/v1beta/models", "/api/v1beta/models", "/v1beta/models/gemini-4-neon:streamGenerateContent",
		"/api/v1beta/models/claude-opus-5-5:generateContent", "/v1/models/gpt-6.2-sol:generateContent",
	} {
		if !isSubKeyPath(p) || !isAccountKeyPath(p) {
			t.Errorf("%s must be reachable with an api key", p)
		}
	}
	for _, p := range []string{"/v1betax", "/api/v1beta", "/v1beta/files", "/v1beta/cachedContents"} {
		if isSubKeyPath(p) || isAccountKeyPath(p) {
			t.Errorf("%s must not be reachable with an api key", p)
		}
	}
	paid := []string{
		"/api/v1beta/models/gemini-4-neon:streamGenerateContent", "/api/v1beta/models/x:generateContent",
		"/api/v1/models/x:generateContent",
	}
	for _, p := range paid {
		if !isPaidModelPath(p) || !isRateLimitedRequest("POST", p, true) {
			t.Errorf("%s spends points: paid and rate limited", p)
		}
	}
	free := []string{"/api/v1beta/models", "/api/v1beta/models/x:countTokens", "/api/v1beta/models/gemini-4-neon"}
	for _, p := range free {
		if isPaidModelPath(p) || isRateLimitedRequest("POST", p, true) {
			t.Errorf("%s is free", p)
		}
	}
	// the first pass on /v1beta/* (re-dispatched as /api/v1beta/*) is not counted
	if isRateLimitedRequest("POST", "/v1beta/models/x:generateContent", true) {
		t.Error("counted twice under serve_static")
	}
}

func TestGoogleKeyHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/v1beta/models", nil)
	c.Request.Header.Set("x-goog-api-key", "not-a-site-key")
	if ProcessAuthorization(c) != nil || c.GetString("agent") != "" {
		t.Fatal("only sk- keys are read from x-goog-api-key")
	}
}
