package auth

import (
	"chat/globals"
	"chat/utils"
	"database/sql"
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Usage export (19.61): the user's usage rows as a CSV file Excel opens
// (UTF-8 with a BOM), for checking their bill or charging their own
// customers per key.

const maxUsageExportRows = 100000

// csvCell keeps a spreadsheet from running a cell as a formula (key names
// are typed by users).
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func usageKeyLabel(tokenID int64, name, agent string) string {
	switch {
	case tokenID > 0 && name != "":
		return name
	case tokenID > 0:
		return fmt.Sprintf("已删除的密钥 #%d", tokenID)
	case agent == "api":
		return "主 API Key"
	default:
		return "网页对话"
	}
}

// ExportUsageAPI: GET /v1/usage/export?token=&model=&days=
func ExportUsageAPI(c *gin.Context) {
	user := getTokenManager(c)
	if user == nil {
		return
	}
	db := utils.GetDBFromContext(c)
	filter := UsageFilter{TokenID: -1, Model: c.Query("model")}
	if token := strings.TrimSpace(c.Query("token")); token != "" && token != "all" {
		id, err := strconv.ParseInt(token, 10, 64)
		if err != nil || id < 0 {
			c.JSON(http.StatusOK, gin.H{"status": false, "error": "invalid token"})
			return
		}
		filter.TokenID = id
	}
	days, _ := strconv.Atoi(c.DefaultQuery("days", "30"))
	if days <= 0 || days > UsageRetentionDays {
		days = UsageRetentionDays
	}
	where, args := filter.where(user.GetID(db))
	from := startOfDay(time.Now()).AddDate(0, 0, -(days - 1))
	where += " AND l.created_at >= ?"
	args = append(args, usageTime(from))

	rows, err := globals.QueryDb(db, `
		SELECT l.token_id, t.name, l.agent, l.model, l.input_tokens, l.output_tokens,
			l.cache_read_tokens, l.cache_write_tokens, l.quota, l.usage_source, l.subscription, l.created_at,
			l.upstream_id, l.upstream_model
		FROM usage_log l LEFT JOIN api_token t ON t.id = l.token_id AND t.user_id = l.user_id
		WHERE `+where+`
		ORDER BY l.id DESC LIMIT ?
	`, append(args, maxUsageExportRows)...)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	defer rows.Close()

	name := fmt.Sprintf("usage-%s-%s.csv", from.Format("20060102"), time.Now().Format("20060102"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)
	_, _ = c.Writer.Write([]byte("\xEF\xBB\xBF")) // BOM: Excel reads it as UTF-8

	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{"时间（北京时间）", "来源", "模型", "输入 tokens", "输出 tokens", "缓存读取 tokens", "缓存写入 tokens", "扣点", "约合人民币（元）", "点卡抵扣", "用量来源", "服务商编号", "服务商返回的模型"})
	for rows.Next() {
		var tokenID int64
		var token, created sql.NullString
		var agent, model, source string
		var in, out, cacheRead, cacheWrite int
		var quota float64
		var sub sql.NullBool
		var upstreamID, upstreamModel string
		if err := rows.Scan(&tokenID, &token, &agent, &model, &in, &out, &cacheRead, &cacheWrite, &quota, &source, &sub, &created,
			&upstreamID, &upstreamModel); err != nil {
			break
		}
		subscription := "否"
		if sub.Valid && sub.Bool {
			subscription = "是"
		}
		sourceName := "服务商返回"
		if source != "upstream" {
			sourceName = "估算"
		}
		_ = w.Write([]string{
			formatTokenTime(created),
			csvCell(usageKeyLabel(tokenID, token.String, agent)),
			csvCell(model),
			strconv.Itoa(in), strconv.Itoa(out), strconv.Itoa(cacheRead), strconv.Itoa(cacheWrite),
			strconv.FormatFloat(quota, 'f', -1, 64),
			strconv.FormatFloat(quota/10, 'f', 4, 64),
			subscription, sourceName,
			csvCell(upstreamID), csvCell(upstreamModel),
		})
	}
	w.Flush()
}
