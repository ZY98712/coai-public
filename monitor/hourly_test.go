package monitor

import (
	"chat/globals"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func hourlyDB(t *testing.T) *sql.DB {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "m.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	CreateTables(db)
	return db
}

func TestHourlyCountsAndHealth(t *testing.T) {
	Reset()
	db := hourlyDB(t)
	base := time.Date(2026, 11, 22, 10, 30, 0, 0, time.Local)
	now = func() time.Time { return base }
	defer func() { now = time.Now }()

	for i := 0; i < 8; i++ {
		RecordModel("gpt-6.2-sol", nil)
		RecordChannel("openai", nil)
	}
	overload := errors.New("upstream status 529: overloaded")
	for i := 0; i < 3; i++ {
		RecordModel("claude-sonnet-5-5", overload)
		RecordChannel("claude", overload)
	}
	RecordModel("claude-sonnet-5-5", nil)
	RecordModel("claude-sonnet-5-5", errors.New("upstream status 400: prompt is too long")) // the client's mistake: not counted
	RecordProbe("bedrock", errors.New("upstream status 403: no access"))
	Flush(db)
	// a later hour, flushed separately: added to the same rows
	now = func() time.Time { return base.Add(time.Hour) }
	RecordModel("claude-sonnet-5-5", overload)
	RecordModel("claude-sonnet-5-5", errors.New("timeout"))

	rows, series, err := Health(db, 24)
	if err != nil {
		t.Fatal(err)
	}
	find := func(kind, name string) *HealthRow {
		for i := range rows {
			if rows[i].Kind == kind && rows[i].Name == name {
				return &rows[i]
			}
		}
		return nil
	}
	claude := find(KindModel, "claude-sonnet-5-5")
	if claude == nil || claude.Ok != 1 || claude.Fail != 5 || claude.LastFail != "2026-11-22 11:00:00" {
		t.Fatalf("claude model: %+v", claude)
	}
	if len(claude.TopErrors) != 2 || claude.TopErrors[0].Count != 4 || claude.TopErrors[0].Message != "upstream status 529: overloaded" {
		t.Fatalf("top errors, most frequent first: %+v", claude.TopErrors)
	}
	if gpt := find(KindModel, "gpt-6.2-sol"); gpt == nil || gpt.Ok != 8 || gpt.Fail != 0 || gpt.LastFail != "" {
		t.Fatalf("gpt: %+v", gpt)
	}
	if p := find(KindProbe, "bedrock"); p == nil || p.Fail != 1 {
		t.Fatalf("probe row: %+v", p)
	}
	if rows[0].Fail == 0 {
		t.Fatal("rows with failures come first")
	}
	if len(series) != 2 || series[0].Ok != 9 || series[0].Fail != 3 || series[1].Fail != 2 {
		t.Fatalf("hourly series (models): %+v", series)
	}
	// a shorter period leaves the first hour out
	rows, _, _ = Health(db, 1)
	if c := func() *HealthRow {
		for i := range rows {
			if rows[i].Name == "claude-sonnet-5-5" {
				return &rows[i]
			}
		}
		return nil
	}(); c == nil || c.Fail != 2 || c.Ok != 0 {
		t.Fatalf("last hour only: %+v", c)
	}
	// 30 days later the counts are removed
	now = func() time.Time { return base.AddDate(0, 0, 31) }
	Cleanup(db)
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM monitor_hourly`).Scan(&n)
	if n != 0 {
		t.Fatalf("old rows removed: %d", n)
	}
}
