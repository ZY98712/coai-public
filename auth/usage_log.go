package auth

import (
	"chat/globals"
	"database/sql"
	"fmt"
	"strings"
	"sync/atomic"
	"time"
)

// Usage log: one row per charged request, written when the request settles
// (manager.CollectQuota). Users read their own rows from the website to see
// what each request and each sub-key cost.

const (
	UsageRetentionDays = 90
	UsagePageSize      = 50
	usageCleanupEvery  = 6 * time.Hour
	maxUsageModelLen   = 128
)

// UsageEntry is what a settled request records.
type UsageEntry struct {
	UserID           int64
	TokenID          int64
	Agent            string
	Model            string
	InputTokens      int
	OutputTokens     int
	CacheReadTokens  int
	CacheWriteTokens int
	Quota            float32
	UsageSource      string
	Subscription     bool
	// what the provider answered with (19.104): msg_..., chatcmpl-...
	UpstreamID    string
	UpstreamModel string
}

// UsageRecord is the JSON shape of one usage row for the frontend
// (app/src/api/usage.ts).
type UsageRecord struct {
	Id               int64   `json:"id"`
	TokenId          int64   `json:"token_id"`
	TokenName        string  `json:"token_name"`
	Agent            string  `json:"agent"`
	Model            string  `json:"model"`
	InputTokens      int     `json:"input_tokens"`
	OutputTokens     int     `json:"output_tokens"`
	CacheReadTokens  int     `json:"cache_read_tokens"`
	CacheWriteTokens int     `json:"cache_write_tokens"`
	Quota            float32 `json:"quota"`
	UsageSource      string  `json:"usage_source"`
	Subscription     bool    `json:"subscription"`
	CreatedAt        string  `json:"created_at"`
	UpstreamID       string  `json:"upstream_id"`    // the provider's id for the answer (19.104)
	UpstreamModel    string  `json:"upstream_model"` // the model the provider says answered
}

// UsageKeySummary is the spending of one key (token_id 0: website and the
// main API key) over the summary period.
type UsageKeySummary struct {
	TokenId    int64   `json:"token_id"`
	TokenName  string  `json:"token_name"`
	Count      int     `json:"count"`
	Quota      float32 `json:"quota"`
	TodayQuota float32 `json:"today_quota"`
}

// UsageSummary is the user's spending today, in the last 7 days and in the
// last 30 days, and per key over the last 30 days.
type UsageSummary struct {
	TodayQuota float32           `json:"today_quota"`
	TodayCount int               `json:"today_count"`
	WeekQuota  float32           `json:"week_quota"`
	MonthQuota float32           `json:"month_quota"`
	MonthCount int               `json:"month_count"`
	Keys       []UsageKeySummary `json:"keys"`
}

// lastUsageCleanup is when old rows were last removed. It starts at process
// start, so the first cleanup runs usageCleanupEvery after startup.
var lastUsageCleanup atomic.Int64

func init() {
	lastUsageCleanup.Store(time.Now().Unix())
}

func usageTime(t time.Time) string {
	return t.Format(tokenTimeLayout)
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// RecordUsage stores one usage row. It never fails the request: errors are
// only logged. About every few hours it also removes rows older than
// UsageRetentionDays.
func RecordUsage(db *sql.DB, entry UsageEntry) {
	if db == nil || entry.UserID <= 0 {
		return
	}
	if len(entry.Model) > maxUsageModelLen {
		entry.Model = entry.Model[:maxUsageModelLen]
	}
	if len(entry.Agent) > 16 {
		entry.Agent = entry.Agent[:16]
	}
	if len(entry.UpstreamID) > 96 {
		entry.UpstreamID = entry.UpstreamID[:96]
	}
	if len(entry.UpstreamModel) > 128 {
		entry.UpstreamModel = entry.UpstreamModel[:128]
	}
	if entry.Quota < 0 && entry.UsageSource != "refund" {
		entry.Quota = 0 // only a refund row is negative (19.71)
	}

	now := time.Now()
	if _, err := globals.ExecDb(db, `
		INSERT INTO usage_log (user_id, token_id, agent, model, input_tokens, output_tokens,
			cache_read_tokens, cache_write_tokens, quota, usage_source, subscription, created_at,
			upstream_id, upstream_model)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, entry.UserID, entry.TokenID, entry.Agent, entry.Model, entry.InputTokens, entry.OutputTokens,
		entry.CacheReadTokens, entry.CacheWriteTokens, entry.Quota, entry.UsageSource, entry.Subscription,
		usageTime(now), entry.UpstreamID, entry.UpstreamModel); err != nil {
		globals.Warn(fmt.Sprintf("[usage] failed to record usage (user: %d, model: %s): %s",
			entry.UserID, entry.Model, err.Error()))
	}

	last := lastUsageCleanup.Load()
	if now.Unix()-last >= int64(usageCleanupEvery/time.Second) && lastUsageCleanup.CompareAndSwap(last, now.Unix()) {
		go cleanupUsage(db, now)
	}
}

func cleanupUsage(db *sql.DB, now time.Time) {
	cutoff := usageTime(now.AddDate(0, 0, -UsageRetentionDays))
	for _, table := range []string{"usage_log", "usage_loss"} {
		if _, err := globals.ExecDb(db, `DELETE FROM `+table+` WHERE created_at < ?`, cutoff); err != nil {
			globals.Warn(fmt.Sprintf("[usage] failed to remove old rows of %s: %s", table, err.Error()))
		}
	}
}

// UsageFilter selects usage rows. TokenID < 0 means all keys; 0 means the
// website and the main API key; > 0 means that sub-key.
type UsageFilter struct {
	TokenID int64
	Model   string
	Page    int
}

func (f UsageFilter) where(userID int64) (string, []interface{}) {
	clauses := []string{"l.user_id = ?"}
	args := []interface{}{userID}
	if f.TokenID >= 0 {
		clauses = append(clauses, "l.token_id = ?")
		args = append(args, f.TokenID)
	}
	if model := strings.TrimSpace(f.Model); model != "" {
		clauses = append(clauses, "l.model = ?")
		args = append(args, model)
	}
	return strings.Join(clauses, " AND "), args
}

// ListUsage returns one page (UsagePageSize rows, newest first) of the
// user's usage and the total number of matching rows.
func (u *User) ListUsage(db *sql.DB, filter UsageFilter) ([]UsageRecord, int, error) {
	userID := u.GetID(db)
	if filter.Page < 0 {
		filter.Page = 0
	}
	where, args := filter.where(userID)

	var total int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM usage_log l WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := globals.QueryDb(db, `
		SELECT l.id, l.token_id, t.name, l.agent, l.model, l.input_tokens, l.output_tokens,
			l.cache_read_tokens, l.cache_write_tokens, l.quota, l.usage_source, l.subscription, l.created_at,
			l.upstream_id, l.upstream_model
		FROM usage_log l LEFT JOIN api_token t ON t.id = l.token_id AND t.user_id = l.user_id
		WHERE `+where+`
		ORDER BY l.id DESC LIMIT ? OFFSET ?
	`, append(args, UsagePageSize, filter.Page*UsagePageSize)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	records := make([]UsageRecord, 0)
	for rows.Next() {
		var r UsageRecord
		var name, created sql.NullString
		if err := rows.Scan(&r.Id, &r.TokenId, &name, &r.Agent, &r.Model, &r.InputTokens, &r.OutputTokens,
			&r.CacheReadTokens, &r.CacheWriteTokens, &r.Quota, &r.UsageSource, &r.Subscription, &created,
			&r.UpstreamID, &r.UpstreamModel); err != nil {
			return nil, 0, err
		}
		r.TokenName = name.String
		r.CreatedAt = formatTokenTime(created)
		records = append(records, r)
	}
	return records, total, rows.Err()
}

// GetUsageSummary returns the user's spending totals.
func (u *User) GetUsageSummary(db *sql.DB) (*UsageSummary, error) {
	userID := u.GetID(db)
	now := time.Now()
	today := usageTime(startOfDay(now))
	week := usageTime(startOfDay(now).AddDate(0, 0, -6))
	month := usageTime(startOfDay(now).AddDate(0, 0, -29))

	summary := &UsageSummary{Keys: make([]UsageKeySummary, 0)}
	if err := globals.QueryRowDb(db, `
		SELECT
			COALESCE(SUM(CASE WHEN created_at >= ? THEN quota ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN created_at >= ? THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN created_at >= ? THEN quota ELSE 0 END), 0),
			COALESCE(SUM(quota), 0),
			COUNT(*)
		FROM usage_log WHERE user_id = ? AND created_at >= ?
	`, today, today, week, userID, month).Scan(&summary.TodayQuota, &summary.TodayCount, &summary.WeekQuota,
		&summary.MonthQuota, &summary.MonthCount); err != nil {
		return nil, err
	}

	rows, err := globals.QueryDb(db, `
		SELECT l.token_id, t.name, COUNT(*), COALESCE(SUM(l.quota), 0),
			COALESCE(SUM(CASE WHEN l.created_at >= ? THEN l.quota ELSE 0 END), 0)
		FROM usage_log l LEFT JOIN api_token t ON t.id = l.token_id AND t.user_id = l.user_id
		WHERE l.user_id = ? AND l.created_at >= ?
		GROUP BY l.token_id, t.name
		ORDER BY 4 DESC
	`, today, userID, month)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var k UsageKeySummary
		var name sql.NullString
		if err := rows.Scan(&k.TokenId, &name, &k.Count, &k.Quota, &k.TodayQuota); err != nil {
			return nil, err
		}
		k.TokenName = name.String
		summary.Keys = append(summary.Keys, k)
	}
	return summary, rows.Err()
}
