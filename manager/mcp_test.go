package manager

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func mcpServer(user string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("user", user)
		c.Set("agent", map[bool]string{true: "api", false: ""}[user != ""])
	})
	r.POST("/v1/mcp", MCPAPI)
	r.GET("/v1/mcp", MCPGetAPI)
	return r
}

func mcpCall(t *testing.T, r *gin.Engine, body string, headers ...string) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	req := httptest.NewRequest("POST", "/v1/mcp", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Host = "chat.example.com"
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func TestMCPProtocol(t *testing.T) {
	r := mcpServer("alice")

	w, out := mcpCall(t, r, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"claude-code","version":"2"}}}`)
	result, _ := out["result"].(map[string]interface{})
	if w.Code != 200 || result["protocolVersion"] != "2025-06-18" || result["capabilities"] == nil {
		t.Fatalf("initialize: %d %s", w.Code, w.Body.String())
	}
	_, out = mcpCall(t, r, `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2099-01-01"}}`)
	if out["result"].(map[string]interface{})["protocolVersion"] != mcpProtocolVersions[0] {
		t.Fatal("an unknown version gets the newest supported one")
	}

	if w, _ := mcpCall(t, r, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); w.Code != http.StatusAccepted {
		t.Fatalf("notification: %d", w.Code)
	}

	_, out = mcpCall(t, r, `{"jsonrpc":"2.0","id":"x","method":"tools/list"}`)
	tools := out["result"].(map[string]interface{})["tools"].([]interface{})
	if len(tools) != 2 || tools[0].(map[string]interface{})["name"] != "generate_video" || out["id"] != "x" {
		t.Fatalf("tools/list: %v", out)
	}

	_, out = mcpCall(t, r, `{"jsonrpc":"2.0","id":3,"method":"ping"}`)
	if out["error"] != nil {
		t.Fatalf("ping: %v", out)
	}
	_, out = mcpCall(t, r, `{"jsonrpc":"2.0","id":4,"method":"resources/list"}`)
	if e, _ := out["error"].(map[string]interface{}); e == nil || e["code"] != float64(-32601) {
		t.Fatalf("unknown method: %v", out)
	}
	_, out = mcpCall(t, r, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"generate_video","arguments":{}}}`)
	if res := out["result"].(map[string]interface{}); res["isError"] != true {
		t.Fatalf("a missing prompt is a tool error: %v", out)
	}

	if w, _ := mcpCall(t, r, `{"jsonrpc":"2.0","id":6,"method":"ping"}`, "Origin", "https://evil.example"); w.Code != http.StatusForbidden {
		t.Fatalf("foreign origin: %d", w.Code)
	}
	if w, _ := mcpCall(t, mcpServer(""), `{"jsonrpc":"2.0","id":7,"method":"ping"}`); w.Code != http.StatusUnauthorized ||
		!strings.Contains(w.Header().Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("no key: %d", w.Code)
	}
	req := httptest.NewRequest("GET", "/v1/mcp", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", w.Code)
	}
}
