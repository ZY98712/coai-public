package utils

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestNormalizeAPIPath(t *testing.T) {
	cases := map[string]string{
		"/v1/v1/chat/completions":     "/v1/chat/completions",
		"/v1/v1/v1/models":            "/v1/models",
		"/api/v1/v1/messages":         "/api/v1/messages",
		"/v1/chat/completions":        "/v1/chat/completions",
		"/api/v1/messages":            "/api/v1/messages",
		"/account":                    "/account",
		"/v1v1/models":                "/v1v1/models",
		"/attachments/v1/v1/file.png": "/attachments/v1/v1/file.png",
	}
	for in, want := range cases {
		if got := NormalizeAPIPath(in); got != want {
			t.Errorf("NormalizeAPIPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLogSafe(t *testing.T) {
	if got := LogSafe("a\nb\rc\td", 100); got != "a b c d" {
		t.Fatalf("newlines must not split log lines: %q", got)
	}
	if got := LogSafe("abcdef", 3); got != "abc…" {
		t.Fatalf("long values are cut: %q", got)
	}
}

func TestUnknownAPIPathIsJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/responses", nil)
	staticNoRoute(c)

	if w.Code != http.StatusNotFound {
		t.Fatalf("status %d", w.Code)
	}
	var body struct {
		Type  string `json:"type"`
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("an API client must get JSON, not the website: %v %s", err, w.Body.String())
	}
	if body.Type != "error" || body.Error.Type != "not_found_error" || body.Error.Message != "unknown api path: POST /v1/responses" {
		t.Fatalf("body: %+v", body)
	}
}
