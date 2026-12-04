package utils

import (
	"fmt"
	"net/http"
	"strings"

	"chat/globals"

	"github.com/gin-gonic/gin"
)

// NormalizeAPIPath fixes a doubled /v1 ("/v1/v1/chat/completions"), which
// some clients send when the API address already ends with /v1 and they
// append another /v1 themselves.
func NormalizeAPIPath(path string) string {
	for strings.HasPrefix(path, "/v1/v1/") || strings.HasPrefix(path, "/api/v1/v1/") {
		path = strings.Replace(path, "/v1/v1/", "/v1/", 1)
	}
	return path
}

// PathNormalizer applies NormalizeAPIPath before routing, so the fixed path
// goes through the normal routes, authentication and sub-key checks.
func PathNormalizer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fixed := NormalizeAPIPath(r.URL.Path); fixed != r.URL.Path {
			r.URL.Path = fixed
			r.URL.RawPath = ""
		}
		next.ServeHTTP(w, r)
	})
}

// LogSafe trims a client-supplied value (such as a User-Agent) for logging:
// one line, at most max characters.
func LogSafe(value string, max int) string {
	value = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, value)
	if runes := []rune(value); len(runes) > max {
		value = string(runes[:max]) + "…"
	}
	return value
}

// apiNotFound answers an unknown API path with a JSON 404 (shaped for both
// OpenAI and Anthropic clients) instead of the website's HTML page, and logs
// it so unsupported client calls (for example /v1/responses) are visible.
func apiNotFound(c *gin.Context) {
	path := strings.TrimPrefix(c.Request.URL.Path, "/api")
	message := fmt.Sprintf("unknown api path: %s %s", c.Request.Method, path)
	globals.Info(fmt.Sprintf("[api] %s (ua: %s)", message, LogSafe(c.GetHeader("User-Agent"), 100)))
	c.JSON(http.StatusNotFound, gin.H{
		"type":    "error",
		"code":    404,
		"message": message,
		"error":   gin.H{"message": message, "type": "not_found_error"},
	})
}

// staticNoRoute serves the website for unknown page paths and a JSON 404
// for unknown API paths.
func staticNoRoute(c *gin.Context) {
	if strings.HasPrefix(c.Request.URL.Path, "/api/") {
		apiNotFound(c)
		return
	}
	if strings.HasPrefix(c.Request.URL.Path, "/assets/") {
		// a file of an older version: 404, so the page knows to reload
		// (it used to get the HTML page instead, and broke)
		c.Header("Cache-Control", "no-store")
		c.String(http.StatusNotFound, "not found")
		return
	}
	c.Header("Cache-Control", "no-cache")
	c.File("./app/dist/index.cache.html")
}

// StaticNoRouteForTest exposes staticNoRoute to other packages' tests.
var StaticNoRouteForTest = staticNoRoute
