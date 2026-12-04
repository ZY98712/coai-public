package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestAdminUsageFiltersAndTotals(t *testing.T) {
	db := newUsageTestDB(t)
	if _, err := db.Exec(`INSERT INTO auth (id, username, password) VALUES (3, 'a_b', 'h3'), (4, 'axb', 'h4')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO api_token (id, user_id, name, key_hash, key_preview) VALUES (7, 2, 'bob-key', 'x', 'sk-...tail')`); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	add := func(user, token int64, agent, model string, quota float64, in, out int, at time.Time) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO usage_log (user_id, token_id, agent, model, input_tokens, output_tokens, quota, usage_source, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 'upstream', ?)`, user, token, agent, model, in, out, quota, usageTime(at)); err != nil {
			t.Fatal(err)
		}
	}
	add(1, 0, "web", "gpt-6.2-sol", 1.5, 100, 50, now)
	add(1, 0, "api", "claude-sonnet-5-5", 2, 200, 80, now)
	add(2, 7, "api", "claude-sonnet-5-5", 3, 300, 90, now.AddDate(0, 0, -2))
	add(3, 0, "web", "gpt-6.2-sol", 0.5, 10, 5, now.AddDate(0, 0, -10))
	add(4, 0, "web", "gpt-6.2-sol", 0.25, 10, 5, now)

	list, totals, err := ListAllUsage(db, AdminUsageFilter{})
	if err != nil || totals.Count != 5 || totals.Users != 4 || totals.Input != 620 || len(list) != 5 {
		t.Fatalf("all: %v %+v %d", err, totals, len(list))
	}
	if list[0].Username != "axb" || list[2].Username != "bob" || list[2].TokenName != "bob-key" {
		t.Fatalf("newest first, with the account and the key name: %+v", list[:3])
	}

	_, totals, _ = ListAllUsage(db, AdminUsageFilter{Source: "api"})
	if totals.Count != 2 || totals.Quota != 5 {
		t.Fatalf("api = main key (agent api) + sub-keys: %+v", totals)
	}
	_, totals, _ = ListAllUsage(db, AdminUsageFilter{Source: "web"})
	if totals.Count != 3 {
		t.Fatalf("web: %+v", totals)
	}
	_, totals, _ = ListAllUsage(db, AdminUsageFilter{Model: "claude-sonnet-5-5"})
	if totals.Count != 2 || totals.Users != 2 {
		t.Fatalf("model: %+v", totals)
	}
	// "a_b" is matched literally: the underscore is not a wildcard (axb is
	// not included)
	list, totals, _ = ListAllUsage(db, AdminUsageFilter{User: "a_b"})
	if totals.Count != 1 || list[0].Username != "a_b" {
		t.Fatalf("username search must be literal: %+v %+v", totals, list)
	}
	_, totals, _ = ListAllUsage(db, AdminUsageFilter{User: "2"})
	if totals.Count != 1 {
		t.Fatalf("by id: %+v", totals)
	}
	_, totals, _ = ListAllUsage(db, AdminUsageFilter{User: "ALICE"})
	if totals.Count != 2 {
		t.Fatalf("username search ignores case: %+v", totals)
	}
	day := func(d time.Time) string { return d.Format("2006-01-02") }
	_, totals, _ = ListAllUsage(db, AdminUsageFilter{From: day(now.AddDate(0, 0, -3)), To: day(now.AddDate(0, 0, -1))})
	if totals.Count != 1 || totals.Quota != 3 {
		t.Fatalf("dates (both included): %+v", totals)
	}
	_, totals, _ = ListAllUsage(db, AdminUsageFilter{To: day(now)})
	if totals.Count != 5 {
		t.Fatalf("the end day is included: %+v", totals)
	}
	if _, _, err := ListAllUsage(db, AdminUsageFilter{From: "2026-13-40"}); err == nil {
		t.Fatal("a wrong date is refused")
	}
	if _, _, err := ListAllUsage(db, AdminUsageFilter{Source: "x"}); err == nil {
		t.Fatal("an unknown source is refused")
	}
	if models := UsageModels(db); len(models) != 2 || models[0] != "gpt-6.2-sol" {
		t.Fatalf("models, most used first: %v", models)
	}
	// 19.84: "1" finds account 1 and names containing 1; "#1" (a click on
	// a user name) only account 1
	if _, err := db.Exec(`INSERT INTO auth (id, username, password) VALUES (5, 'u1x', 'h5')`); err != nil {
		t.Fatal(err)
	}
	add(5, 0, "web", "gpt-6.2-sol", 0.1, 1, 1, now)
	if _, totals, _ = ListAllUsage(db, AdminUsageFilter{User: "1"}); totals.Users != 2 {
		t.Fatalf("plain number: id or name: %+v", totals)
	}
	if list, totals, _ = ListAllUsage(db, AdminUsageFilter{User: "#1"}); totals.Users != 1 || totals.Count != 2 || list[0].UserId != 1 {
		t.Fatalf("#1: only account 1: %+v", totals)
	}
}

func TestAdminUsageExportCSV(t *testing.T) {
	db := newUsageTestDB(t)
	if _, err := db.Exec(`UPDATE auth SET username = '=cmd' WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO usage_log (user_id, token_id, agent, model, input_tokens, output_tokens, quota, usage_source, created_at)
		VALUES (1, 0, 'web', 'gpt-6.2-sol', 10, 5, 1.25, 'upstream', ?), (2, 0, 'api', 'claude-sonnet-5-5', 1, 1, 0.5, '', ?)`,
		usageTime(time.Now()), usageTime(time.Now())); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin/usage/export?source=web", nil)
	c.Set("db", db)
	AdminUsageExportAPI(c)
	body := w.Body.String()
	if !strings.HasPrefix(body, "\xEF\xBB\xBF时间") || !strings.Contains(body, ",alice,网页对话,gpt-6.2-sol,10,5,0,0,1.25,0.1250,否,服务商返回") || strings.Contains(body, "claude") {
		t.Fatalf("csv: %q", body)
	}
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin/usage/export?source=api", nil)
	c.Set("db", db)
	AdminUsageExportAPI(c)
	if !strings.Contains(w.Body.String(), ",'=cmd,主 API Key,") {
		t.Fatalf("a username that looks like a formula is quoted: %q", w.Body.String())
	}
}
