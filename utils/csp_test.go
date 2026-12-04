package utils

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

func TestInlineScriptHashes(t *testing.T) {
	page := `<html><head><script src="/workbox.js" defer></script><script>// theme
document.documentElement.dataset.theme = "light";</script>
<script type="module" crossorigin src="/assets/index.js"></script>
<SCRIPT>a()</SCRIPT><script>a()</script></head></html>`
	got := inlineScriptHashes(page)
	sum := sha256.Sum256([]byte("// theme\ndocument.documentElement.dataset.theme = \"light\";"))
	want := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	if len(got) != 2 || got[0] != want {
		t.Fatalf("hashes of the two different inline scripts (src scripts skipped, duplicates once): %v", got)
	}
}

func TestPageFile(t *testing.T) {
	for path, want := range map[string]string{
		"/":                   "./app/dist/index.cache.html",
		"/admin/subscription": "./app/dist/index.cache.html",
		"/share/abc":          "./app/dist/index.cache.html",
		"/assets/index.js":    "",
		"/api/chat":           "",
		"/v1/models":          "",
		"/favicon.ico":        "",
	} {
		if got := pageFile(path); got != want {
			t.Fatalf("%s: %q, want %q", path, got, want)
		}
	}
}

func TestBuildCSP(t *testing.T) {
	csp := BuildCSP([]string{"'sha256-abc'"}, "http://10.0.0.2:8080", "https://blob.example.com")
	for _, part := range []string{
		"script-src 'self' 'sha256-abc' https://www.googletagmanager.com https://static.cloudflareinsights.com 'report-sample';",
		"object-src 'none'", "base-uri 'self'", "frame-ancestors 'self'",
		"img-src * data: blob:", "connect-src 'self' https: wss: data: blob: http://10.0.0.2:8080;",
		"report-uri /api/csp-report",
	} {
		if !strings.Contains(csp, part) {
			t.Fatalf("missing %q in %s", part, csp)
		}
	}
	if strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
		t.Fatalf("scripts must not be opened up: %s", csp)
	}
}

func TestPageSecurityHeadersByMode(t *testing.T) {
	gin.SetMode(gin.TestMode)
	defer viper.Set("security.csp", nil)
	run := func(path string) http.Header {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, path, nil)
		SetPageSecurityHeaders(c)
		return w.Header()
	}
	viper.Set("security.csp", nil) // default: report only
	if h := run("/"); h.Get("Content-Security-Policy-Report-Only") == "" || h.Get("Content-Security-Policy") != "" {
		t.Fatalf("default must only report: %v", h)
	}
	viper.Set("security.csp", "enforce")
	if h := run("/chat"); h.Get("Content-Security-Policy") == "" || h.Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatalf("enforce: %v", h)
	}
	if h := run("/assets/index.js"); h.Get("Content-Security-Policy") != "" {
		t.Fatalf("not on assets: %v", h)
	}
	viper.Set("security.csp", "off")
	if h := run("/"); h.Get("Content-Security-Policy") != "" || h.Get("Content-Security-Policy-Report-Only") != "" {
		t.Fatalf("off: %v", h)
	}
}

func TestPagesAreNeverNotModified(t *testing.T) {
	gin.SetMode(gin.TestMode)
	defer viper.Set("security.csp", nil)
	for _, mode := range []string{"off", "report", "enforce"} {
		viper.Set("security.csp", mode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/chat", nil)
		c.Request.Header.Set("If-Modified-Since", "Sat, 21 Nov 2026 00:00:00 GMT")
		c.Request.Header.Set("If-None-Match", `"x"`)
		SetPageSecurityHeaders(c)
		if c.Request.Header.Get("If-Modified-Since") != "" || c.Request.Header.Get("If-None-Match") != "" {
			t.Fatalf("%s: a page must be sent whole (a 304 keeps the old policy header in the browser)", mode)
		}
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/assets/index.js", nil)
	c.Request.Header.Set("If-None-Match", `"x"`)
	SetPageSecurityHeaders(c)
	if c.Request.Header.Get("If-None-Match") == "" {
		t.Fatal("assets keep their caching")
	}
}

func TestCSPReportAPIBothFormats(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ClearCSPReports()
	post := func(ct, body string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/csp-report", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", ct)
		c.Request.Header.Set("User-Agent", "Mozilla/5.0 (Linux; U; Android 14; zh-CN; V2309A Build/UP1A) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/123.0.6312.80 Quark/7.4.5.680 Mobile Safari/537.36")
		CSPReportAPI(c)
		return w.Code
	}
	classic := `{"csp-report":{"document-uri":"https://site/chat?token=secret","violated-directive":"script-src-elem","effective-directive":"script-src-elem","blocked-uri":"https://evil.example/x.js?t=abc","source-file":"https://site/assets/index.js","line-number":12}}`
	if post("application/csp-report", classic) != 204 || post("application/csp-report", classic) != 204 {
		t.Fatal("status")
	}
	modern := `[{"type":"csp-violation","body":{"documentURL":"https://site/share/x","effectiveDirective":"script-src-elem","blockedURL":"inline","sample":"alert(1)"}}]`
	post("application/reports+json", modern)
	post("application/json", `not json`)
	list := CSPReports()
	if len(list) != 2 {
		t.Fatalf("2 kinds expected: %+v", list)
	}
	var evil *CSPReportEntry
	for i := range list {
		if list[i].Blocked == "https://evil.example/x.js" {
			evil = &list[i]
		}
	}
	if evil == nil || evil.Count != 2 || evil.Page != "/chat" || strings.Contains(evil.Page+evil.Blocked, "secret") || strings.Contains(evil.Blocked, "abc") {
		t.Fatalf("grouped, without queries: %+v", list)
	}
	if len(evil.Browsers) != 1 || evil.Browsers[0] != "夸克 / 安卓" {
		t.Fatalf("the browser that sent it: %+v", evil.Browsers)
	}
	for _, e := range list {
		if e.Blocked == "inline" && e.Sample != "alert(1)" {
			t.Fatalf("the inline sample is kept: %+v", e)
		}
	}
	ClearCSPReports()
	if len(CSPReports()) != 0 {
		t.Fatal("clear")
	}
}

func TestBrowserLabel(t *testing.T) {
	cases := map[string]string{
		"Mozilla/5.0 (Linux; U; Android 13; zh-CN; 22081212C Build/TKQ1) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/100.0.4896.58 UCBrowser/16.6.2.1291 Mobile Safari/537.36": "UC / 安卓",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.50":                                                "微信 / iOS",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36 Edg/140.0.0.0":                                                      "Edge / Windows",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36":                                                                    "Chrome / Windows",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15":                                                                 "Safari / Mac",
		"":         "",
		"curl/8.0": "其他",
	}
	for ua, want := range cases {
		if got := BrowserLabel(ua); got != want {
			t.Errorf("%q: got %q, want %q", ua, got, want)
		}
	}
}
