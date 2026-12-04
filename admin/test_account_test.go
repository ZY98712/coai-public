package admin

import (
	"chat/globals"
	"database/sql"
	"math"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// A test account (19.107) is left out of every figure of the margin report,
// whatever the admin setting, and shown on a line of its own.
func TestMarginLeavesOutTestAccounts(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE usage_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, input_tokens INT, output_tokens INT, quota REAL, created_at TEXT)`,
		`CREATE TABLE usage_loss (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, kind TEXT, input_tokens INT, output_tokens INT, points REAL, reason TEXT DEFAULT '', created_at TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, amount INT, quota REAL, plan_id TEXT DEFAULT '', state TEXT, paid_at TEXT, refunded_at TEXT)`,
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`CREATE TABLE quota_gift (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, kind TEXT, points REAL, created_at TEXT)`,
		`INSERT INTO auth (id, username, is_admin) VALUES (1, 'alice', FALSE), (63, 'tester', FALSE)`,
		// alice: one official dollar, paid 50 yuan
		`INSERT INTO usage_log (user_id, model, input_tokens, output_tokens, quota, created_at) VALUES
			(1, 'claude-sonnet-5-5', 1000, 500, 127.2, '2026-11-20 10:00:00'),
			(63, 'claude-sonnet-5-5', 1000, 500, 127.2, '2026-11-20 11:00:00'),
			(63, 'gpt-6.2-sol', 100, 100, 0, '2026-11-20 11:05:00')`,
		`INSERT INTO usage_loss (user_id, model, kind, points, created_at) VALUES (63, 'claude-haiku-5-5', 'helper', 63.6, '2026-11-20 11:01:00')`,
		`INSERT INTO payment_order (user_id, amount, quota, state, paid_at) VALUES (1, 5000, 500, 'paid', '2026-11-19 09:00:00'), (63, 1000, 100, 'paid', '2026-11-19 10:00:00')`,
		`INSERT INTO quota_gift (user_id, kind, points, created_at) VALUES (63, 'signup', 10, '2026-11-20 09:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetTestAccount(db, 63, true); err != nil {
		t.Fatal(err)
	}
	if err := SetTestAccount(db, 63, true); err != nil { // twice is fine
		t.Fatal(err)
	}
	if !IsTestAccount(db, 63) || IsTestAccount(db, 1) {
		t.Fatal("test account mark")
	}

	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)
	for _, mode := range []string{AdminAsCost, AdminExcluded, AdminAsCustomer} {
		p := marginParams{Days: 30, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: mode}
		r, err := buildMarginReport(db, p, now)
		if err != nil {
			t.Fatal(err)
		}
		// only alice: 12.72 yuan, 7 yuan cost, 50 yuan paid, nothing lost
		if r.Total.Requests != 1 || math.Abs(r.Total.Revenue-12.72) > 0.001 || r.Total.Cost != 7 ||
			r.Total.Loss != 0 || r.Total.TestRequests != 0 || r.Paid != 50 {
			t.Fatalf("%s: total %+v paid %v", mode, r.Total, r.Paid)
		}
		for _, l := range r.Losses {
			if l.Given > 0 || l.Requests > 0 {
				t.Fatalf("%s: the test account's gift counted: %+v", mode, r.Losses)
			}
		}
		// apart: 3 requests (two charged, one free) and the helper call;
		// 127.2 + 63.6 points of cost plus the free call's tokens
		if r.Excluded.Accounts != 1 || r.Excluded.Requests != 3 || r.Excluded.Cost < 10.5 {
			t.Fatalf("%s: excluded %+v", mode, r.Excluded)
		}
	}

	// taken off: counted again
	if err := SetTestAccount(db, 63, false); err != nil {
		t.Fatal(err)
	}
	p := marginParams{Days: 30, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}
	r, err := buildMarginReport(db, p, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.Total.Requests != 3 || r.Paid != 60 || r.Excluded.Requests != 0 || r.Excluded.Accounts != 0 {
		t.Fatalf("after taking the mark off: total %+v paid %v excluded %+v", r.Total, r.Paid, r.Excluded)
	}
}
