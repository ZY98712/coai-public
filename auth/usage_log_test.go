package auth

import (
	"chat/connection"
	"database/sql"
	"math"
	"strings"
	"testing"
	"time"
)

func newUsageTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db := newTokenTestDB(t)
	connection.CreateUsageLogTable(db)
	// Keep the background cleanup out of these tests.
	lastUsageCleanup.Store(time.Now().Unix())
	return db
}

func insertOldUsage(t *testing.T, db *sql.DB, tokenID int64, model string, quota float32, daysAgo int) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO usage_log (user_id, token_id, agent, model, quota, created_at) VALUES (1, ?, 'api', ?, ?, ?)`,
		tokenID, model, quota, usageTime(time.Now().AddDate(0, 0, -daysAgo))); err != nil {
		t.Fatal(err)
	}
}

func nearQuota(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-4 }

func TestUsageListFiltersAndSummary(t *testing.T) {
	db := newUsageTestDB(t)
	u := alice(db)
	token, err := u.CreateToken(db, ApiToken{Name: "app", Quota: 10})
	if err != nil {
		t.Fatal(err)
	}

	insertOldUsage(t, db, token.Id, "old-40d", 100, 40) // outside 30 days
	insertOldUsage(t, db, token.Id, "old-10d", 1, 10)   // in 30 days, not in 7 days
	RecordUsage(db, UsageEntry{UserID: 1, TokenID: token.Id, Agent: "api", Model: "claude-sonnet-5-5",
		InputTokens: 10, OutputTokens: 30, CacheReadTokens: 1000, CacheWriteTokens: 200, Quota: 0.4075, UsageSource: "upstream"})
	RecordUsage(db, UsageEntry{UserID: 1, Agent: "token", Model: "gpt-4o-mini", InputTokens: 5, OutputTokens: 6,
		Quota: 0.01, UsageSource: "estimated"})
	RecordUsage(db, UsageEntry{UserID: 2, Agent: "token", Model: "gpt-4o-mini", Quota: 5}) // bob

	all, total, err := u.ListUsage(db, UsageFilter{TokenID: -1})
	if err != nil {
		t.Fatal(err)
	}
	if total != 4 || len(all) != 4 {
		t.Fatalf("alice must see only her 4 rows, got total %d len %d", total, len(all))
	}
	if all[0].Model != "gpt-4o-mini" || all[1].Model != "claude-sonnet-5-5" {
		t.Fatalf("rows must be newest first: %+v", all)
	}
	r := all[1]
	if r.TokenId != token.Id || r.TokenName != "app" || r.InputTokens != 10 || r.OutputTokens != 30 ||
		r.CacheReadTokens != 1000 || r.CacheWriteTokens != 200 || !nearQuota(r.Quota, 0.4075) ||
		r.UsageSource != "upstream" || r.Agent != "api" || r.CreatedAt == "" {
		t.Fatalf("unexpected row: %+v", r)
	}
	if _, err := time.ParseInLocation(tokenTimeLayout, r.CreatedAt, time.Local); err != nil {
		t.Fatalf("created_at must be local %q: %v", tokenTimeLayout, r.CreatedAt)
	}

	keyRows, total, _ := u.ListUsage(db, UsageFilter{TokenID: token.Id})
	if total != 3 || len(keyRows) != 3 {
		t.Fatalf("key filter: total %d", total)
	}
	webRows, total, _ := u.ListUsage(db, UsageFilter{TokenID: 0})
	if total != 1 || webRows[0].Model != "gpt-4o-mini" || webRows[0].TokenName != "" {
		t.Fatalf("website filter: %+v", webRows)
	}
	modelRows, total, _ := u.ListUsage(db, UsageFilter{TokenID: -1, Model: "claude-sonnet-5-5"})
	if total != 1 || modelRows[0].Model != "claude-sonnet-5-5" {
		t.Fatalf("model filter: %+v", modelRows)
	}

	s, err := u.GetUsageSummary(db)
	if err != nil {
		t.Fatal(err)
	}
	if !nearQuota(s.TodayQuota, 0.4175) || s.TodayCount != 2 || !nearQuota(s.WeekQuota, 0.4175) ||
		!nearQuota(s.MonthQuota, 1.4175) || s.MonthCount != 3 {
		t.Fatalf("summary: %+v", s)
	}
	if len(s.Keys) != 2 || s.Keys[0].TokenId != token.Id || s.Keys[0].TokenName != "app" ||
		!nearQuota(s.Keys[0].Quota, 1.4075) || !nearQuota(s.Keys[0].TodayQuota, 0.4075) || s.Keys[0].Count != 2 ||
		s.Keys[1].TokenId != 0 || !nearQuota(s.Keys[1].Quota, 0.01) {
		t.Fatalf("per-key summary: %+v", s.Keys)
	}

	// Deleting a key keeps its history.
	if err := u.DeleteToken(db, token.Id); err != nil {
		t.Fatal(err)
	}
	keyRows, total, _ = u.ListUsage(db, UsageFilter{TokenID: token.Id})
	if total != 3 || keyRows[0].TokenName != "" || keyRows[0].TokenId != token.Id {
		t.Fatalf("history of a deleted key: %+v", keyRows)
	}
}

func TestUsagePagination(t *testing.T) {
	db := newUsageTestDB(t)
	u := alice(db)
	for i := 0; i < 120; i++ {
		RecordUsage(db, UsageEntry{UserID: 1, Agent: "token", Model: "m", Quota: 0.001})
	}
	first, total, _ := u.ListUsage(db, UsageFilter{TokenID: -1, Page: 0})
	last, _, _ := u.ListUsage(db, UsageFilter{TokenID: -1, Page: 2})
	beyond, _, _ := u.ListUsage(db, UsageFilter{TokenID: -1, Page: 9})
	if total != 120 || len(first) != UsagePageSize || len(last) != 20 || len(beyond) != 0 {
		t.Fatalf("pages: total %d first %d last %d beyond %d", total, len(first), len(last), len(beyond))
	}
	if first[0].Id <= last[0].Id {
		t.Fatal("pages must go from newest to oldest")
	}
}

func TestUsageCleanupRemovesOnlyOldRows(t *testing.T) {
	db := newUsageTestDB(t)
	insertOldUsage(t, db, 0, "old", 1, UsageRetentionDays+5)
	insertOldUsage(t, db, 0, "recent", 1, UsageRetentionDays-5)
	cleanupUsage(db, time.Now())

	var models []string
	rows, err := db.Query(`SELECT model FROM usage_log`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var m string
		_ = rows.Scan(&m)
		models = append(models, m)
	}
	if len(models) != 1 || models[0] != "recent" {
		t.Fatalf("after cleanup: %v", models)
	}
}

func TestRecordUsageIgnoresAnonymousAndClampsInput(t *testing.T) {
	db := newUsageTestDB(t)
	RecordUsage(db, UsageEntry{UserID: 0, Model: "m", Quota: 1})
	long := make([]byte, 300)
	for i := range long {
		long[i] = 'a'
	}
	RecordUsage(db, UsageEntry{UserID: 1, Model: string(long), Quota: -3})

	var count int
	var model string
	var quota float32
	if err := db.QueryRow(`SELECT COUNT(*), MAX(model), MAX(quota) FROM usage_log`).Scan(&count, &model, &quota); err != nil {
		t.Fatal(err)
	}
	if count != 1 || len(model) != maxUsageModelLen || quota != 0 {
		t.Fatalf("count %d model len %d quota %v", count, len(model), quota)
	}
}

// 19.104: each record keeps the id and model the provider answered with.
func TestUsageKeepsTheProviderID(t *testing.T) {
	db := newUsageTestDB(t)
	u := alice(db)
	RecordUsage(db, UsageEntry{UserID: 1, Agent: "api", Model: "claude-sonnet-5-5", InputTokens: 10, OutputTokens: 5, Quota: 1,
		UsageSource: "upstream", UpstreamID: "msg_01ABCDEF", UpstreamModel: "claude-sonnet-5-5"})
	RecordUsage(db, UsageEntry{UserID: 1, Agent: "web", Model: "gpt-6.2-sol", Quota: 1, UsageSource: "upstream",
		UpstreamID: strings.Repeat("x", 200)})
	rows, _, err := u.ListUsage(db, UsageFilter{TokenID: -1})
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %v %v", rows, err)
	}
	var claude, long UsageRecord
	for _, r := range rows {
		if r.Model == "claude-sonnet-5-5" {
			claude = r
		} else {
			long = r
		}
	}
	if claude.UpstreamID != "msg_01ABCDEF" || claude.UpstreamModel != "claude-sonnet-5-5" {
		t.Fatalf("claude row: %+v", claude)
	}
	if len(long.UpstreamID) != 96 || long.UpstreamModel != "" {
		t.Fatalf("a long id is cut to 96: %d %q", len(long.UpstreamID), long.UpstreamModel)
	}
}
