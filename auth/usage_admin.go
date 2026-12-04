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

// Usage records for the admin panel (19.78, "使用记录"): every account's
// requests in one list, filtered by account, model, source and dates, with
// the totals of the filter and a CSV export. It reads usage_log, the table
// behind each user's own usage page (90 days are kept).

// AdminUsageFilter selects rows. User is an account id or (part of) a
// username; Source is "", "web" or "api"; From and To are dates
// (YYYY-MM-DD, both included).
type AdminUsageFilter struct {
	User   string
	Model  string
	Source string
	From   string
	To     string
	Page   int
}

// AdminUsageRecord is one row with its account.
type AdminUsageRecord struct {
	UsageRecord
	UserId   int64  `json:"user_id"`
	Username string `json:"username"`
}

// AdminUsageTotals sums the rows the filter selects.
type AdminUsageTotals struct {
	Count  int     `json:"count"`
	Quota  float64 `json:"quota"`
	Input  int64   `json:"input_tokens"`
	Output int64   `json:"output_tokens"`
	Users  int     `json:"users"`
}

const dateLayout = "2006-01-02"

func (f AdminUsageFilter) where() (string, []interface{}, error) {
	clauses := []string{"1 = 1"}
	var args []interface{}
	if user := strings.TrimSpace(f.User); user != "" {
		// "#12": exactly account 12 (a click on a user name, 19.84; "12"
		// alone also finds names containing 12)
		if exact, err := strconv.ParseInt(strings.TrimPrefix(user, "#"), 10, 64); strings.HasPrefix(user, "#") && err == nil && exact > 0 {
			clauses = append(clauses, "l.user_id = ?")
			args = append(args, exact)
		} else if id, err := strconv.ParseInt(user, 10, 64); err == nil && id > 0 {
			clauses = append(clauses, "(l.user_id = ? OR a.username LIKE ? ESCAPE '!')")
			args = append(args, id, "%"+escapeLike(user)+"%")
		} else {
			clauses = append(clauses, "a.username LIKE ? ESCAPE '!'")
			args = append(args, "%"+escapeLike(user)+"%")
		}
	}
	if model := strings.TrimSpace(f.Model); model != "" {
		clauses = append(clauses, "l.model = ?")
		args = append(args, model)
	}
	switch f.Source {
	case "web":
		clauses = append(clauses, "l.token_id = 0 AND l.agent <> 'api'")
	case "api":
		clauses = append(clauses, "(l.agent = 'api' OR l.token_id > 0)")
	case "":
	default:
		return "", nil, fmt.Errorf("unknown source %q", f.Source)
	}
	if from := strings.TrimSpace(f.From); from != "" {
		day, err := time.ParseInLocation(dateLayout, from, time.Local)
		if err != nil {
			return "", nil, fmt.Errorf("invalid start date %q", from)
		}
		clauses = append(clauses, "l.created_at >= ?")
		args = append(args, usageTime(day))
	}
	if to := strings.TrimSpace(f.To); to != "" {
		day, err := time.ParseInLocation(dateLayout, to, time.Local)
		if err != nil {
			return "", nil, fmt.Errorf("invalid end date %q", to)
		}
		clauses = append(clauses, "l.created_at < ?")
		args = append(args, usageTime(day.AddDate(0, 0, 1)))
	}
	return strings.Join(clauses, " AND "), args, nil
}

const adminUsageFrom = `FROM usage_log l
	LEFT JOIN auth a ON a.id = l.user_id
	LEFT JOIN api_token t ON t.id = l.token_id AND t.user_id = l.user_id`

// ListAllUsage returns one page (UsagePageSize rows, newest first) and the
// totals of every matching row.
func ListAllUsage(db *sql.DB, f AdminUsageFilter) ([]AdminUsageRecord, AdminUsageTotals, error) {
	var totals AdminUsageTotals
	where, args, err := f.where()
	if err != nil {
		return nil, totals, err
	}
	if f.Page < 0 {
		f.Page = 0
	}
	if err := globals.QueryRowDb(db, `
		SELECT COUNT(*), COALESCE(SUM(l.quota), 0), COALESCE(SUM(l.input_tokens), 0),
			COALESCE(SUM(l.output_tokens), 0), COUNT(DISTINCT l.user_id)
		`+adminUsageFrom+` WHERE `+where, args...).
		Scan(&totals.Count, &totals.Quota, &totals.Input, &totals.Output, &totals.Users); err != nil {
		return nil, totals, err
	}

	rows, err := globals.QueryDb(db, `
		SELECT l.id, l.user_id, a.username, l.token_id, t.name, l.agent, l.model, l.input_tokens, l.output_tokens,
			l.cache_read_tokens, l.cache_write_tokens, l.quota, l.usage_source, l.subscription, l.created_at,
			l.upstream_id, l.upstream_model
		`+adminUsageFrom+` WHERE `+where+`
		ORDER BY l.id DESC LIMIT ? OFFSET ?`, append(args, UsagePageSize, f.Page*UsagePageSize)...)
	if err != nil {
		return nil, totals, err
	}
	defer rows.Close()
	records := make([]AdminUsageRecord, 0)
	for rows.Next() {
		var r AdminUsageRecord
		var username, token, created sql.NullString
		if err := rows.Scan(&r.Id, &r.UserId, &username, &r.TokenId, &token, &r.Agent, &r.Model, &r.InputTokens,
			&r.OutputTokens, &r.CacheReadTokens, &r.CacheWriteTokens, &r.Quota, &r.UsageSource, &r.Subscription, &created,
			&r.UpstreamID, &r.UpstreamModel); err != nil {
			return nil, totals, err
		}
		r.Username = username.String
		r.TokenName = token.String
		r.CreatedAt = formatTokenTime(created)
		records = append(records, r)
	}
	return records, totals, rows.Err()
}

// UsageModels lists the models that appear in the kept usage (for the
// filter's choices), most used first.
func UsageModels(db *sql.DB) []string {
	models := make([]string, 0)
	rows, err := globals.QueryDb(db, `SELECT model FROM usage_log WHERE model <> '' GROUP BY model ORDER BY COUNT(*) DESC LIMIT 200`)
	if err != nil {
		return models
	}
	defer rows.Close()
	for rows.Next() {
		var m string
		if rows.Scan(&m) == nil {
			models = append(models, m)
		}
	}
	return models
}

func adminUsageFilterFrom(c *gin.Context) AdminUsageFilter {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "0"))
	return AdminUsageFilter{
		User:   c.Query("user"),
		Model:  c.Query("model"),
		Source: c.Query("source"),
		From:   c.Query("from"),
		To:     c.Query("to"),
		Page:   page,
	}
}

// AdminUsageAPI: GET /admin/usage?user=&model=&source=&from=&to=&page=
func AdminUsageAPI(c *gin.Context) {
	db := utils.GetDBFromContext(c)
	f := adminUsageFilterFrom(c)
	records, totals, err := ListAllUsage(db, f)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	resp := gin.H{
		"status":    true,
		"data":      records,
		"totals":    totals,
		"page":      f.Page,
		"page_size": UsagePageSize,
	}
	if c.Query("models") == "1" {
		resp["models"] = UsageModels(db)
	}
	c.JSON(http.StatusOK, resp)
}

// AdminUsageExportAPI: GET /admin/usage/export with the same filter, as a
// CSV file Excel opens (at most maxUsageExportRows rows, newest first).
func AdminUsageExportAPI(c *gin.Context) {
	db := utils.GetDBFromContext(c)
	f := adminUsageFilterFrom(c)
	where, args, err := f.where()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	rows, err := globals.QueryDb(db, `
		SELECT l.user_id, a.username, l.token_id, t.name, l.agent, l.model, l.input_tokens, l.output_tokens,
			l.cache_read_tokens, l.cache_write_tokens, l.quota, l.usage_source, l.subscription, l.created_at
		`+adminUsageFrom+` WHERE `+where+`
		ORDER BY l.id DESC LIMIT ?`, append(args, maxUsageExportRows)...)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	defer rows.Close()

	name := fmt.Sprintf("all-usage-%s.csv", time.Now().Format("20060102-1504"))
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)
	_, _ = c.Writer.Write([]byte("\xEF\xBB\xBF")) // BOM: Excel reads it as UTF-8

	w := csv.NewWriter(c.Writer)
	_ = w.Write([]string{"时间（北京时间）", "用户 ID", "用户名", "来源", "模型", "输入 tokens", "输出 tokens", "缓存读取 tokens", "缓存写入 tokens", "扣点", "约合人民币（元）", "点卡抵扣", "用量来源"})
	for rows.Next() {
		var userID, tokenID int64
		var username, token, created sql.NullString
		var agent, model, source string
		var in, out, cacheRead, cacheWrite int
		var quota float64
		var sub sql.NullBool
		if err := rows.Scan(&userID, &username, &tokenID, &token, &agent, &model, &in, &out, &cacheRead, &cacheWrite,
			&quota, &source, &sub, &created); err != nil {
			break
		}
		subscription := "否"
		if sub.Valid && sub.Bool {
			subscription = "是"
		}
		_ = w.Write([]string{
			formatTokenTime(created),
			strconv.FormatInt(userID, 10),
			csvCell(username.String),
			csvCell(usageKeyLabel(tokenID, token.String, agent)),
			csvCell(model),
			strconv.Itoa(in), strconv.Itoa(out), strconv.Itoa(cacheRead), strconv.Itoa(cacheWrite),
			strconv.FormatFloat(quota, 'f', -1, 64),
			strconv.FormatFloat(quota/10, 'f', 4, 64),
			subscription, usageSourceName(source),
		})
	}
	w.Flush()
}

// usageSourceName: where the token counts came from.
func usageSourceName(source string) string {
	switch source {
	case "upstream":
		return "服务商返回"
	case "refund":
		return "退回"
	}
	return "估算"
}
