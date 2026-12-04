package utils

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRealClientIP(t *testing.T) {
	h := func(kv ...string) http.Header {
		out := http.Header{}
		for i := 0; i+1 < len(kv); i += 2 {
			out.Set(kv[i], kv[i+1])
		}
		return out
	}
	const nginx = "172.18.0.5:41234" // nginx on the Docker network
	const edge = "162.158.10.20"     // a Cloudflare address
	const user = "36.112.5.6"        // the real user
	for name, tc := range map[string]struct {
		remote string
		header http.Header
		want   string
	}{
		"Cloudflare then nginx ($proxy_add_x_forwarded_for)":  {nginx, h("X-Forwarded-For", user+", "+edge, "X-Real-IP", edge, "CF-Connecting-IP", user), user},
		"the client wrote its own address first (ignored)":    {nginx, h("X-Forwarded-For", "8.8.8.8, "+user+", "+edge, "X-Real-IP", edge), user},
		"nginx kept only Cloudflare's address":                {nginx, h("X-Forwarded-For", edge, "X-Real-IP", edge, "CF-Connecting-IP", user), user},
		"nginx set only X-Real-IP (Cloudflare's header kept)": {nginx, h("X-Forwarded-For", "1.1.1.1, "+user, "X-Real-IP", edge), user},
		"straight to the server, not through Cloudflare":      {nginx, h("X-Forwarded-For", "8.8.8.8, 45.1.2.3", "X-Real-IP", "45.1.2.3", "CF-Connecting-IP", "9.9.9.9"), "45.1.2.3"},
		"a fake Cloudflare header without Cloudflare":         {nginx, h("X-Forwarded-For", "45.1.2.3", "CF-Connecting-IP", user), "45.1.2.3"},
		// Caddy (production): X-Forwarded-For is the address that connected
		// to it; a client's own X-Real-IP passes through and is ignored
		"Caddy behind Cloudflare, forged X-Real-IP (19.70)": {nginx, h("X-Forwarded-For", edge, "CF-Connecting-IP", user, "X-Real-IP", "203.0.113.7"), user},
		"Caddy direct, forged X-Real-IP (19.70)":            {nginx, h("X-Forwarded-For", "45.1.2.3", "X-Real-IP", "203.0.113.7"), "45.1.2.3"},
		"only X-Real-IP from a proxy: not trusted":          {nginx, h("X-Real-IP", "203.0.113.7"), "172.18.0.5"},
		"a direct connection (headers not trusted)":         {"45.1.2.3:5555", h("X-Forwarded-For", user, "CF-Connecting-IP", user), "45.1.2.3"},
		"local request without headers":                     {"127.0.0.1:9000", h(), "127.0.0.1"},
		"IPv6 user through Cloudflare":                      {nginx, h("X-Forwarded-For", "2408:8000::1, 2400:cb00::7", "X-Real-IP", "2400:cb00::7"), "2408:8000::1"},
	} {
		if got := RealClientIP(tc.remote, tc.header); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

func TestGinUsesTheRealAddress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	UseRealClientIP(engine)
	var seen []string
	engine.GET("/x", func(c *gin.Context) { seen = append(seen, c.ClientIP()) })
	engine.GET("/again", func(c *gin.Context) {
		// passing through the engine a second time keeps the address
		c.Request.URL.Path = "/x"
		engine.HandleContext(c)
	})
	for _, path := range []string{"/x", "/again"} {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.RemoteAddr = "172.18.0.5:1234"
		r.Header.Set("X-Forwarded-For", "8.8.8.8, 36.112.5.6, 162.158.10.20")
		r.Header.Set("X-Real-IP", "162.158.10.20")
		engine.ServeHTTP(httptest.NewRecorder(), r)
	}
	if len(seen) != 2 || seen[0] != "36.112.5.6" || seen[1] != "36.112.5.6" {
		t.Fatalf("%v", seen)
	}
}
