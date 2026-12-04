package middleware

import (
	"chat/globals"
	"github.com/gin-gonic/gin"
	"net/http"
)

func CORSMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.Request.Header.Get("Origin")
		if globals.OriginIsOpen(c) || globals.OriginIsAllowed(origin) {
			c.Writer.Header().Set("Access-Control-Allow-Origin", origin)
			c.Writer.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			// Browser clients (and the OpenAI / Anthropic SDKs running in a
			// browser) send more headers than the usual ones: x-api-key,
			// anthropic-version, anthropic-beta, x-stainless-*, OpenAI-Beta.
			// Allow what the preflight asks for, so they are not blocked.
			allowed := "Origin, Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, X-Auth-Token, X-Requested-With, X-Forwarded-For, X-Real-IP, X-Forwarded-Proto, X-Forwarded-Host, X-Forwarded-Port, X-Api-Key, Anthropic-Version, Anthropic-Beta, Anthropic-Dangerous-Direct-Browser-Access, OpenAI-Beta, OpenAI-Organization, OpenAI-Project"
			if requested := c.Request.Header.Get("Access-Control-Request-Headers"); requested != "" {
				allowed = requested
			}
			c.Writer.Header().Set("Access-Control-Allow-Headers", allowed)
			c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")

			if c.Request.Method == "OPTIONS" {
				c.Writer.Header().Set("Access-Control-Max-Age", "7200")
				c.AbortWithStatus(http.StatusOK)
				return
			}
		}

		c.Next()
	}
}
