package auth

import (
	"chat/utils"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

// ListUsageAPI returns one page of the user's usage rows.
// Query: token ("" or "all" for every key, "0" for the website and the main
// API key, or a sub-key id), model, page (from 0).
func ListUsageAPI(c *gin.Context) {
	user := getTokenManager(c)
	if user == nil {
		return
	}

	filter := UsageFilter{TokenID: -1}
	if token := strings.TrimSpace(c.Query("token")); token != "" && token != "all" {
		id, err := strconv.ParseInt(token, 10, 64)
		if err != nil || id < 0 {
			c.JSON(http.StatusOK, gin.H{"status": false, "error": "invalid token"})
			return
		}
		filter.TokenID = id
	}
	filter.Model = c.Query("model")
	if page, err := strconv.Atoi(c.DefaultQuery("page", "0")); err == nil && page > 0 {
		filter.Page = page
	}

	records, total, err := user.ListUsage(utils.GetDBFromContext(c), filter)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"status":    true,
		"data":      records,
		"total":     total,
		"page":      filter.Page,
		"page_size": UsagePageSize,
	})
}

// UsageSummaryAPI returns the user's spending totals.
func UsageSummaryAPI(c *gin.Context) {
	user := getTokenManager(c)
	if user == nil {
		return
	}

	summary, err := user.GetUsageSummary(utils.GetDBFromContext(c))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": summary})
}
