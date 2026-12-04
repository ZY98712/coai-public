package middleware

import (
	"chat/auth"
	"chat/globals"
	"chat/risk"
	"chat/utils"
	"database/sql"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/spf13/viper"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func ProcessToken(c *gin.Context, token string) *auth.User {
	if user := auth.ParseToken(c, token); user != nil {
		c.Set("auth", true)
		c.Set("user", user.Username)
		c.Set("agent", "token")
		return user
	}

	c.Set("auth", false)
	c.Set("user", "")
	c.Set("agent", "")
	return nil
}

func ProcessKey(c *gin.Context, key string) *auth.User {
	addr := c.ClientIP()
	cache := utils.GetCacheFromContext(c)

	if utils.IsInBlackList(cache, addr) {
		// Too many wrong keys from this IP. A 429 (not 401) so clients do not
		// report the key the user entered now as wrong; the block lifts 20
		// minutes after the last wrong key.
		message := "这个 IP 用错误的 API Key 请求次数过多，已被临时限制，最后一次错误请求 20 分钟后自动解除（too many requests with wrong api keys from this ip, retry in 20 minutes）"
		logRejectedKey(c, http.StatusTooManyRequests, "ip blocked after too many wrong keys", "ip")
		c.Header("Retry-After", "1200")
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
			"type":    "error",
			"code":    429,
			"message": message,
			"error":   gin.H{"message": message, "type": "rate_limit_error"},
		})
		return nil
	}

	if user := auth.ParseApiKey(c, key); user != nil {
		// The account key is for programs (the /v1 model APIs and the
		// balance endpoints clients read). The account, wallet and admin
		// pages need the website login: a key pasted into some tool must not
		// be able to change the password, spend the balance on cards or run
		// the admin panel.
		if !isAccountKeyPath(c.Request.URL.Path) {
			logRejectedKey(c, http.StatusForbidden, "path is not an api the account key may call", "account key")
			message := "API Key 只能调用 /v1 接口；账户、钱包和后台请在网页登录后使用（this api key can only be used for the /v1 apis; please log in on the website for account pages）"
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"code":    403,
				"message": message,
				"error":   gin.H{"message": message, "type": "permission_error"},
			})
			return nil
		}
		db := utils.GetDBFromContext(c)
		if apiLocked(c, db, user, "account key") {
			return nil
		}
		trackKeyIP(c, db, cache, user, "main", addr)
		c.Set("auth", true)
		c.Set("user", user.Username)
		c.Set("agent", "api")
		return user
	}

	// Sub-keys: usable only for the model APIs, never for account endpoints,
	// because a sub-key may be handed to someone other than its owner.
	db := utils.GetDBFromContext(c)
	user, token, err := auth.ParseTokenKey(db, key, addr)
	if err != nil {
		// A key whose quota is used up is valid: report a billing problem
		// (402, as Anthropic does), not a refused credential.
		status, errType := http.StatusUnauthorized, "authentication_error"
		if errors.Is(err, auth.ErrTokenQuotaExhausted) {
			status, errType = http.StatusPaymentRequired, "billing_error"
		}
		logRejectedKey(c, status, err.Error(), "sub-key")
		c.AbortWithStatusJSON(status, gin.H{
			"type":    "error",
			"code":    status,
			"message": err.Error(),
			"error":   gin.H{"message": err.Error(), "type": errType},
		})
		return nil
	}
	if user != nil {
		if !isSubKeyPath(c.Request.URL.Path) {
			logRejectedKey(c, http.StatusForbidden, "path is not a model api a sub-key may call", fmt.Sprintf("sub-key #%d", token.Id))
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"code":    403,
				"message": "子 Key 只能调用 /v1 模型接口（this api key can only be used for the /v1 model apis）",
				"error":   gin.H{"message": "子 Key 只能调用 /v1 模型接口（this api key can only be used for the /v1 model apis）", "type": "permission_error"},
			})
			return nil
		}
		if isRateLimitedRequest(c.Request.Method, c.Request.URL.Path, viper.GetBool("serve_static")) {
			if ok, retry := auth.CheckTokenRate(cache, token, time.Now()); !ok {
				message := fmt.Sprintf("这把 API Key 每分钟最多请求 %d 次，请 %d 秒后再试（this api key is limited to %d requests per minute, please retry in %d seconds）",
					token.RateLimit, retry, token.RateLimit, retry)
				globals.Info(fmt.Sprintf("[api-key] key %d hit its rate limit (%d per minute)", token.Id, token.RateLimit))
				c.Header("Retry-After", strconv.Itoa(retry))
				// Shaped for both OpenAI and Anthropic clients.
				c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
					"type":    "error",
					"code":    429,
					"message": message,
					"error":   gin.H{"message": message, "type": "rate_limit_error"},
				})
				return nil
			}
		}
		if apiLocked(c, db, user, fmt.Sprintf("sub-key #%d", token.Id)) {
			return nil
		}
		trackKeyIP(c, db, cache, user, strconv.FormatInt(token.Id, 10), addr)
		c.Set("auth", true)
		c.Set("user", user.Username)
		c.Set("agent", "api")
		c.Set(auth.TokenContextKey, token)
		return user
	}

	if auth.IsSuspendedApiKey(db, key) {
		logRejectedKey(c, http.StatusForbidden, "the account is suspended", "account key")
		message := auth.ErrAccountSuspended.Error()
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
			"type":    "error",
			"code":    403,
			"message": message,
			"error":   gin.H{"message": message, "type": "permission_error"},
		})
		return nil
	}

	utils.IncrIP(cache, addr)
	logRejectedKey(c, http.StatusUnauthorized, "no such api key", fmt.Sprintf("unknown key (length %d)", len(key)))
	c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
		"code":    401,
		"message": "API Key 无效，请检查是否填写正确（Access denied. Please provide correct api key.）",
	})
	return nil
}

// paidModelPaths: the requests that spend points. An account that never
// topped up cannot make them with an API key (19.57); listing models and
// prices, reading the balance and counting tokens stay open.
var paidModelPaths = map[string]bool{
	"/v1/chat/completions":     true,
	"/v1/messages":             true,
	"/v1/responses":            true,
	"/v1/responses/compact":    true,
	"/v1/images/generations":   true,
	"/v1/images/edits":         true,
	"/v1/videos":               true,
	"/v1/embeddings":           true,
	"/v1/audio/transcriptions": true,
	"/v1/audio/speech":         true,
	"/v1/realtime":             true,
	"/v1/mcp":                  true,
}

func isPaidModelPath(path string) bool {
	path = strings.TrimPrefix(path, "/api")
	return paidModelPaths[path] || isGeminiGeneratePath(path)
}

// isGeminiGeneratePath: a model call in the Gemini API format (19.108),
// /v1beta/models/{model}:generateContent or :streamGenerateContent (also
// under /v1). Listing models and counting tokens are free.
func isGeminiGeneratePath(path string) bool {
	path = strings.TrimPrefix(path, "/api")
	if !strings.HasPrefix(path, "/v1beta/models/") && !strings.HasPrefix(path, "/v1/models/") {
		return false
	}
	return strings.HasSuffix(path, ":generateContent") || strings.HasSuffix(path, ":streamGenerateContent")
}

// apiLocked refuses a paid request made with a key of an account that
// never topped up (the website chat is not affected).
func apiLocked(c *gin.Context, db *sql.DB, user *auth.User, who string) bool {
	if !isPaidModelPath(c.Request.URL.Path) || auth.CanUseAPI(db, user) {
		return false
	}
	logRejectedKey(c, http.StatusForbidden, "the account has not topped up yet", who)
	message := auth.ErrAPILocked.Error()
	c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
		"type":    "error",
		"code":    403,
		"message": message,
		"error":   gin.H{"message": message, "type": "permission_error"},
	})
	return true
}

// trackKeyIP counts the addresses each key is used from (an alert when one
// key is used from many places in an hour: leaked or resold). Counted once
// per paid request.
func trackKeyIP(c *gin.Context, db *sql.DB, cache *redis.Client, user *auth.User, key, addr string) {
	if !isPaidModelPath(c.Request.URL.Path) {
		return
	}
	if viper.GetBool("serve_static") && !strings.HasPrefix(c.Request.URL.Path, "/api/") {
		return
	}
	id := user.GetID(db)
	go risk.TrackKeyIP(db, cache, id, key, addr)
	go risk.TrackKeyRequests(db, cache, id, key) // 19.98
}

// logRejectedKey records a request refused by key checks: what was called,
// why, and by which client, so integration problems can be diagnosed from
// the logs. The key itself is never logged.
func logRejectedKey(c *gin.Context, status int, reason, key string) {
	globals.Info(rejectedKeyMessage(c.Request.Method, c.Request.URL.Path, status, reason, key, c.GetHeader("User-Agent")))
}

func rejectedKeyMessage(method, path string, status int, reason, key, userAgent string) string {
	return fmt.Sprintf("[api-key] rejected %s %s with %d: %s (%s, ua: %s)",
		method, utils.LogSafe(path, 200), status, reason, key, utils.LogSafe(userAgent, 100))
}

// subKeyPaths are the model API paths a sub-key may call.
var subKeyPaths = []string{
	"/v1/chat/completions",
	"/v1/messages",
	"/v1/responses",
	"/v1/images/generations",
	"/v1/images/edits",
	"/v1/videos",
	"/v1/embeddings",
	"/v1/audio/transcriptions",
	"/v1/audio/speech",
	"/v1/realtime",
	"/v1/mcp",
	"/v1/models",
	"/v1/market",
	"/v1/charge",
	"/v1/plans",
	"/v1beta/models", // Gemini API format (19.108)
}

func isSubKeyPath(path string) bool {
	path = strings.TrimPrefix(path, "/api")
	for _, allowed := range subKeyPaths {
		if path == allowed || strings.HasPrefix(path, allowed+"/") {
			return true
		}
	}
	return false
}

// isAccountKeyPath: the paths the account key (not a sub-key) may call.
func isAccountKeyPath(path string) bool {
	path = strings.TrimPrefix(path, "/api")
	return path == "/v1" || strings.HasPrefix(path, "/v1/") || strings.HasPrefix(path, "/v1beta/models") ||
		strings.HasPrefix(path, "/dashboard/billing/")
}

// rateLimitedPaths are the paid model requests counted by a sub-key's
// per-minute limit. Listing models, polling a video or counting tokens is
// not counted.
var rateLimitedPaths = map[string]bool{
	"/v1/chat/completions":     true,
	"/v1/messages":             true,
	"/v1/responses":            true,
	"/v1/responses/compact":    true, // 19.101: was not counted
	"/v1/images/generations":   true,
	"/v1/images/edits":         true,
	"/v1/videos":               true,
	"/v1/embeddings":           true,
	"/v1/audio/transcriptions": true,
	"/v1/audio/speech":         true,
}

// rateLimitedGets: paid requests that start with a GET — a realtime voice
// session is a WebSocket opened with GET (19.101: was not counted). Each
// session counts once. MCP video jobs are counted by the tool itself.
var rateLimitedGets = map[string]bool{
	"/v1/realtime": true,
}

// With serve_static, a /v1/* request is re-dispatched internally as
// /api/v1/* and this middleware runs on both passes; only the /api pass is
// counted so each request counts once.
func isRateLimitedRequest(method, path string, serveStatic bool) bool {
	if method != http.MethodPost && method != http.MethodGet {
		return false
	}
	if serveStatic {
		if !strings.HasPrefix(path, "/api/") {
			return false
		}
		path = strings.TrimPrefix(path, "/api")
	}
	if method == http.MethodGet {
		return rateLimitedGets[path]
	}
	return rateLimitedPaths[path] || isGeminiGeneratePath(path)
}

// realtimeProtocolKey reads "openai-insecure-api-key.sk-..." from the
// WebSocket sub-protocols of a realtime request.
func realtimeProtocolKey(header string) string {
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if key := strings.TrimPrefix(part, "openai-insecure-api-key."); key != part && strings.HasPrefix(key, "sk-") {
			return key
		}
	}
	return ""
}

func ProcessAuthorization(c *gin.Context) *auth.User {
	k := strings.TrimSpace(c.GetHeader("Authorization"))
	if k == "" {
		// Anthropic SDKs and Claude Code send the key in x-api-key.
		if key := strings.TrimSpace(c.GetHeader("x-api-key")); strings.HasPrefix(key, "sk-") {
			return ProcessKey(c, key)
		}
		// Google's GenAI SDKs (Gemini CLI) send it in x-goog-api-key (19.108)
		if key := strings.TrimSpace(c.GetHeader("x-goog-api-key")); strings.HasPrefix(key, "sk-") {
			return ProcessKey(c, key)
		}
		// Browsers cannot set headers on a WebSocket: OpenAI's realtime
		// clients put the key in the sub-protocol list instead.
		if key := realtimeProtocolKey(c.GetHeader("Sec-WebSocket-Protocol")); key != "" {
			return ProcessKey(c, key)
		}
	}
	if k != "" {
		if strings.HasPrefix(k, "Bearer ") {
			k = strings.TrimPrefix(k, "Bearer ")
		}

		if strings.HasPrefix(k, "sk-") {
			// api agent
			return ProcessKey(c, k)
		} else {
			// token agent
			return ProcessToken(c, k)
		}
	}

	c.Set("auth", false)
	c.Set("user", "")
	c.Set("agent", "")
	return nil
}

func AuthMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		path := c.Request.URL.Path
		instance := ProcessAuthorization(c)

		if viper.GetBool("serve_static") {
			if !strings.HasPrefix(path, "/api") {
				return
			} else {
				path = strings.TrimPrefix(path, "/api")
			}
		}

		db := utils.GetDBFromContext(c)

		admin := instance != nil && instance.IsAdmin(db)
		c.Set("admin", admin)
		if strings.HasPrefix(path, "/admin") {
			if !admin {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
					"code":    401,
					"message": "Access denied.",
				})
				return
			}
			// admins must use two-step verification (19.61)
			if !auth.TwoFactorEnabled(db, instance.GetID(db)) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{
					"code":    403,
					"status":  false,
					"error":   "2fa_required",
					"message": auth.ErrTwoFactorRequired.Error(),
				})
				return
			}
		}

		c.Next()
	}
}
