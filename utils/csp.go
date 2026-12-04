package utils

import (
	"chat/globals"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

// Content-Security-Policy for the website's pages (19.77). It tells the
// browser which scripts may run: the site's own files and the few inline
// scripts its pages have (by their hash) — a script slipped into a page
// (an XSS bug like the mermaid one fixed in 19.70) is refused. Images,
// videos and connections stay open (generated images and videos come from
// many places); plugins are off; other sites may not frame the pages.
//
// The admin chooses (security.csp in config.yaml):
//   - "off": no policy
//   - "report" (default): the browser only reports what the policy would
//     block, nothing changes for users; the reports are listed in the
//     admin panel
//   - "enforce": the browser blocks it

const (
	CSPOff     = "off"
	CSPReport  = "report"
	CSPEnforce = "enforce"
)

// CSPMode is the current setting.
func CSPMode() string {
	switch m := strings.ToLower(strings.TrimSpace(viper.GetString("security.csp"))); m {
	case CSPOff, CSPEnforce:
		return m
	}
	return CSPReport
}

// SaveCSPMode stores the setting.
func SaveCSPMode(mode string) error {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != CSPOff && mode != CSPReport && mode != CSPEnforce {
		return fmt.Errorf("unknown mode %q (off, report or enforce)", mode)
	}
	return SaveConfig("security", map[string]interface{}{"csp": mode})
}

const cspReportPath = "/api/csp-report"

// inline script hashes per page file, kept while the file is unchanged
type pageHashes struct {
	modTime time.Time
	size    int64
	hashes  []string
}

var (
	hashMu    sync.Mutex
	hashCache = map[string]pageHashes{}
)

var inlineScript = regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script>`)

// inlineScriptHashes returns 'sha256-...' for every inline script of an
// HTML page (scripts with src= are covered by 'self').
func inlineScriptHashes(html string) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range inlineScript.FindAllStringSubmatch(html, -1) {
		if strings.Contains(strings.ToLower(m[1]), "src=") || m[2] == "" {
			continue
		}
		sum := sha256.Sum256([]byte(m[2]))
		h := "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

func fileScriptHashes(file string) []string {
	info, err := os.Stat(file)
	if err != nil {
		return nil
	}
	hashMu.Lock()
	defer hashMu.Unlock()
	if cached, ok := hashCache[file]; ok && cached.modTime.Equal(info.ModTime()) && cached.size == info.Size() {
		return cached.hashes
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	hashes := inlineScriptHashes(string(data))
	hashCache[file] = pageHashes{modTime: info.ModTime(), size: info.Size(), hashes: hashes}
	return hashes
}

// pageFile is the HTML file served for a page path ("" when it is not a
// page: an asset, an API path).
func pageFile(path string) string {
	if strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/v1/") || strings.HasPrefix(path, "/assets/") {
		return ""
	}
	name := path[strings.LastIndex(path, "/")+1:]
	switch {
	case path == "/" || !strings.Contains(name, "."):
		return "./app/dist/index.cache.html"
	case strings.HasSuffix(name, ".html"):
		clean := filepath.Clean("/" + path)
		file := filepath.Join("./app/dist", clean)
		if _, err := os.Stat(file); err != nil {
			return "./app/dist/index.cache.html" // unknown page: the app answers it
		}
		return file
	}
	return ""
}

// originOf: "https://host" of a configured address, "" when there is none.
func originOf(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// BuildCSP is the policy for a page with these inline script hashes.
func BuildCSP(hashes []string, extraConnect ...string) string {
	script := append([]string{"'self'"}, hashes...)
	// Google Analytics (when the site has a tracking id) and Cloudflare Web
	// Analytics (Cloudflare adds its beacon when it is turned on there)
	script = append(script, "https://www.googletagmanager.com", "https://static.cloudflareinsights.com")
	// 'report-sample': a report carries the first 40 characters of a blocked
	// inline script, so the admin page can tell what it was (19.102)
	script = append(script, "'report-sample'")
	connect := []string{"'self'", "https:", "wss:", "data:", "blob:"}
	for _, origin := range extraConnect {
		if origin != "" && strings.HasPrefix(origin, "http://") {
			connect = append(connect, origin)
		}
	}
	directives := []string{
		"default-src 'self'",
		"script-src " + strings.Join(script, " "),
		"style-src 'self' 'unsafe-inline'",
		"img-src * data: blob:",
		"media-src * data: blob:",
		"font-src 'self' data:",
		"connect-src " + strings.Join(connect, " "),
		"worker-src 'self' blob:",
		"manifest-src 'self'",
		"frame-src 'self' https:",
		"object-src 'none'",
		"base-uri 'self'",
		"frame-ancestors 'self'",
		// report-uri: sent at once (with report-to, Chrome would batch the
		// reports through the Reporting API, sometimes minutes later)
		"report-uri " + cspReportPath,
	}
	return strings.Join(directives, "; ")
}

// SetPageSecurityHeaders adds the policy to a page response.
func SetPageSecurityHeaders(c *gin.Context) {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		return
	}
	file := pageFile(c.Request.URL.Path)
	if file == "" {
		return
	}
	// A page (a few KB) is always sent whole, never "304 Not Modified":
	// browsers keep the headers of their cached copy and add the 304's, so
	// after the admin turned the policy back to "report" or "off" the old
	// enforcing header stayed until the page file changed.
	c.Request.Header.Del("If-Modified-Since")
	c.Request.Header.Del("If-None-Match")
	mode := CSPMode()
	if mode == CSPOff {
		return
	}
	policy := BuildCSP(fileScriptHashes(file), originOf(viper.GetString("system.general.file")))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
	if mode == CSPEnforce {
		c.Header("Content-Security-Policy", policy)
		c.Header("X-Frame-Options", "SAMEORIGIN")
	} else {
		c.Header("Content-Security-Policy-Report-Only", policy)
	}
}

// ---- reports ----

// CSPReportEntry groups the reports of one kind of violation.
type CSPReportEntry struct {
	Directive string   `json:"directive"`
	Blocked   string   `json:"blocked"` // the blocked address (only scheme and host), "inline" or "eval"
	Page      string   `json:"page"`    // the page path
	Source    string   `json:"source"`  // file:line of the code that did it
	Sample    string   `json:"sample"`
	Browsers  []string `json:"browsers"` // the browsers that sent it, e.g. "夸克 / 安卓" (19.102)
	Count     int      `json:"count"`
	First     string   `json:"first"`
	Last      string   `json:"last"`
}

const cspReportsKept = 100

var (
	reportMu sync.Mutex
	reports  = map[string]*CSPReportEntry{}
)

// shortBlocked keeps the scheme, host and path of a blocked address (19.102:
// the path tells which script it was; the query and fragment are dropped,
// they can hold tokens).
func shortBlocked(blocked string) string {
	blocked = strings.TrimSpace(blocked)
	switch blocked {
	case "", "inline", "eval", "wasm-eval", "trusted-types-policy", "trusted-types-sink", "self", "data", "blob":
		return blocked
	}
	if u, err := url.Parse(blocked); err == nil && u.Host != "" {
		path := u.EscapedPath()
		if path == "/" {
			path = ""
		}
		return LogSafe(u.Scheme+"://"+u.Host+path, 160)
	} else if err == nil && u.Scheme != "" {
		return u.Scheme + ":"
	}
	return LogSafe(blocked, 60)
}

func pagePath(document string) string {
	if u, err := url.Parse(document); err == nil && u.Path != "" {
		return u.Path
	}
	return LogSafe(document, 80)
}

const cspBrowsersKept = 6

func recordCSP(directive, blocked, document, source string, line int, sample, browser string) {
	fields := strings.Fields(directive)
	if len(fields) == 0 {
		return
	}
	directive = fields[0]
	e := CSPReportEntry{
		Directive: LogSafe(directive, 40),
		Blocked:   shortBlocked(blocked),
		Page:      LogSafe(pagePath(document), 120),
		Sample:    LogSafe(sample, 80),
	}
	if source != "" {
		src := source
		if u, err := url.Parse(source); err == nil && u.Path != "" {
			src = u.Path
		}
		e.Source = LogSafe(fmt.Sprintf("%s:%d", src, line), 120)
	}
	key := e.Directive + "|" + e.Blocked + "|" + e.Page + "|" + e.Source
	now := time.Now().Format("2006-01-02 15:04:05")
	reportMu.Lock()
	defer reportMu.Unlock()
	if old, ok := reports[key]; ok {
		old.Count++
		old.Last = now
		if browser != "" && len(old.Browsers) < cspBrowsersKept && !containsString(old.Browsers, browser) {
			old.Browsers = append(old.Browsers, browser)
		}
		if old.Sample == "" {
			old.Sample = e.Sample
		}
		return
	}
	if len(reports) >= cspReportsKept {
		// drop the oldest
		var oldestKey, oldest string
		for k, v := range reports {
			if oldest == "" || v.Last < oldest {
				oldestKey, oldest = k, v.Last
			}
		}
		delete(reports, oldestKey)
	}
	e.Count, e.First, e.Last = 1, now, now
	if browser != "" {
		e.Browsers = []string{browser}
	}
	reports[key] = &e
	globals.Warn(fmt.Sprintf("[csp] %s blocked %s on %s (%s) %s [%s]", e.Directive, e.Blocked, e.Page, e.Source, e.Sample, browser))
}

// CSPReports lists the violations seen since the start, newest first.
func CSPReports() []CSPReportEntry {
	reportMu.Lock()
	defer reportMu.Unlock()
	out := make([]CSPReportEntry, 0, len(reports))
	for _, e := range reports {
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Last > out[j].Last })
	return out
}

// ClearCSPReports empties the list.
func ClearCSPReports() {
	reportMu.Lock()
	defer reportMu.Unlock()
	reports = map[string]*CSPReportEntry{}
}

// CSPReportAPI receives the browsers' reports: the classic format
// ({"csp-report": {...}}) and the Reporting API one ([{type, body}]).
func CSPReportAPI(c *gin.Context) {
	data, err := io.ReadAll(io.LimitReader(c.Request.Body, 64<<10))
	if err != nil || len(data) == 0 {
		c.AbortWithStatus(http.StatusNoContent)
		return
	}
	browser := BrowserLabel(c.GetHeader("User-Agent"))
	var classic struct {
		Report struct {
			Document  string `json:"document-uri"`
			Violated  string `json:"violated-directive"`
			Effective string `json:"effective-directive"`
			Blocked   string `json:"blocked-uri"`
			Source    string `json:"source-file"`
			Line      int    `json:"line-number"`
			Sample    string `json:"script-sample"`
		} `json:"csp-report"`
	}
	if json.Unmarshal(data, &classic) == nil && (classic.Report.Effective != "" || classic.Report.Violated != "") {
		r := classic.Report
		directive := r.Effective
		if directive == "" {
			directive = r.Violated
		}
		recordCSP(directive, r.Blocked, r.Document, r.Source, r.Line, r.Sample, browser)
		c.AbortWithStatus(http.StatusNoContent)
		return
	}
	var modern []struct {
		Type string `json:"type"`
		Body struct {
			Document  string `json:"documentURL"`
			Effective string `json:"effectiveDirective"`
			Blocked   string `json:"blockedURL"`
			Source    string `json:"sourceFile"`
			Line      int    `json:"lineNumber"`
			Sample    string `json:"sample"`
		} `json:"body"`
	}
	if json.Unmarshal(data, &modern) == nil {
		for i, r := range modern {
			if i >= 20 {
				break
			}
			if r.Type == "csp-violation" && r.Body.Effective != "" {
				recordCSP(r.Body.Effective, r.Body.Blocked, r.Body.Document, r.Body.Source, r.Body.Line, r.Body.Sample, browser)
			}
		}
	}
	c.AbortWithStatus(http.StatusNoContent)
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// browserApps: browsers and apps known by their User-Agent, checked in order
// (most of them also say "Chrome" or "Safari", so those come last).
var browserApps = []struct{ mark, name string }{
	{"Quark", "夸克"}, {"UCBrowser", "UC"}, {"UCWEB", "UC"}, {"MicroMessenger", "微信"},
	{"MQQBrowser", "QQ 浏览器"}, {"QQBrowser", "QQ 浏览器"}, {" QQ/", "QQ"}, {"DingTalk", "钉钉"},
	{"AlipayClient", "支付宝"}, {"AliApp(TB", "淘宝"}, {"AliApp(TM", "天猫"}, {"Weibo", "微博"},
	{"aweme", "抖音"}, {"Lark", "飞书"}, {"baiduboxapp", "百度"}, {"MetaSr", "搜狗"}, {"SogouMobileBrowser", "搜狗"},
	{"QihooBrowser", "360"}, {"360SE", "360"}, {"360EE", "360"}, {"HuaweiBrowser", "华为浏览器"},
	{"HarmonyOS", "华为浏览器"}, {"MiuiBrowser", "小米浏览器"}, {"XiaoMi", "小米浏览器"}, {"VivoBrowser", "vivo 浏览器"},
	{"HeyTapBrowser", "OPPO 浏览器"}, {"SamsungBrowser", "三星浏览器"}, {"Edg", "Edge"}, {"OPR/", "Opera"},
	{"Firefox/", "Firefox"}, {"FxiOS", "Firefox"}, {"CriOS", "Chrome"}, {"Chrome/", "Chrome"}, {"Safari/", "Safari"},
}

var browserSystems = []struct{ mark, name string }{
	{"HarmonyOS", "鸿蒙"}, {"Android", "安卓"}, {"iPhone", "iOS"}, {"iPad", "iPadOS"},
	{"Windows", "Windows"}, {"Mac OS X", "Mac"}, {"CrOS", "ChromeOS"}, {"Linux", "Linux"},
}

// BrowserLabel names the browser and system of a User-Agent, e.g. "夸克 / 安卓"
// (19.102: shown with the security-policy reports, so a script a browser
// slipped into the page can be traced to it).
func BrowserLabel(ua string) string {
	ua = strings.TrimSpace(ua)
	if ua == "" {
		return ""
	}
	name, system := "其他", ""
	for _, b := range browserApps {
		if strings.Contains(ua, b.mark) {
			name = b.name
			break
		}
	}
	for _, o := range browserSystems {
		if strings.Contains(ua, o.mark) {
			system = o.name
			break
		}
	}
	if system == "" {
		return name
	}
	return name + " / " + system
}
