package admin

import (
	"chat/channel"
	"chat/globals"
	"database/sql"
	"math"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

func TestMarginReport(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE usage_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, token_id INT, agent TEXT, model TEXT,
			input_tokens INT, output_tokens INT, cache_read_tokens INT, cache_write_tokens INT, quota REAL,
			usage_source TEXT, subscription BOOLEAN, created_at TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT DEFAULT 1, amount INT, state TEXT, paid_at TEXT, refunded_at TEXT)`,
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`INSERT INTO auth (id, username, is_admin) VALUES (1, 'alice', FALSE), (9, 'root', TRUE)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)
	add := func(day, model string, in, out int, quota float64) {
		if _, err := db.Exec(`INSERT INTO usage_log (user_id, model, input_tokens, output_tokens, quota, created_at) VALUES (1, ?, ?, ?, ?, ?)`,
			model, in, out, quota, day+" 10:00:00"); err != nil {
			t.Fatal(err)
		}
	}
	add("2026-11-20", "claude-sonnet-5-5", 1000, 500, 127.2) // one official dollar
	add("2026-11-20", "claude-sonnet-5-5", 1000, 500, 127.2)
	add("2026-11-19", "gpt-6.2-sol", 100, 100, 12.72)
	add("2026-10-01", "gpt-6.2-sol", 100, 100, 999) // outside the period
	_, _ = db.Exec(`INSERT INTO payment_order (amount, state, paid_at) VALUES (5000, 'paid', '2026-11-19 09:00:00'), (1000, 'refunded', '2026-11-18 09:00:00')`)
	_, _ = db.Exec(`UPDATE payment_order SET refunded_at = '2026-11-19 12:00:00' WHERE state = 'refunded'`)

	p := marginParams{Days: 30, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}
	r, err := buildMarginReport(db, p, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Rows) != 2 || r.Rows[0].Day != "2026-11-20" || r.Rows[0].Requests != 2 {
		t.Fatalf("rows: %+v", r.Rows)
	}
	// 254.4 points: 25.44 yuan revenue, 14 yuan cost, 0.66 fee
	row := r.Rows[0]
	if row.Revenue != 25.44 || row.Cost != 14 || row.Fee != 0.66 || math.Abs(row.Margin-10.78) > 0.011 {
		t.Fatalf("sonnet: %+v", row)
	}
	if len(r.Models) != 2 || r.Models[0].Model != "claude-sonnet-5-5" || r.Total.Requests != 3 {
		t.Fatalf("models %+v total %+v", r.Models, r.Total)
	}
	if r.Paid != 60 || r.Refunded != 10 {
		t.Fatalf("paid %v refunded %v", r.Paid, r.Refunded)
	}
	// a 7-day report leaves out nothing here; a 1-day report keeps today only
	p.Days = 1
	if r, _ = buildMarginReport(db, p, now); len(r.Rows) != 1 || r.Total.Requests != 2 {
		t.Fatalf("1 day: %+v", r.Rows)
	}

	// root's usage: one official dollar on sonnet today, and a paid test order
	if _, err := db.Exec(`INSERT INTO usage_log (user_id, model, input_tokens, output_tokens, quota, created_at) VALUES (9, 'claude-sonnet-5-5', 1000, 500, 127.2, '2026-11-20 11:00:00')`); err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`INSERT INTO payment_order (user_id, amount, state, paid_at) VALUES (9, 100, 'paid', '2026-11-20 09:00:00')`)
	p.Days = 30

	// as test cost: 7 yuan more cost, no revenue, its order not counted
	r, _ = buildMarginReport(db, p, now)
	row = r.Rows[0]
	if row.Requests != 3 || row.TestRequests != 1 || row.Revenue != 25.44 || row.Cost != 21 || row.TestCost != 7 || row.Points != 254.4 || r.Paid != 60 {
		t.Fatalf("as cost: %+v paid %v", row, r.Paid)
	}
	if r.Total.TestCost != 7 || math.Abs(r.Total.Margin-(r.Total.Revenue-r.Total.Fee-r.Total.Cost)) > 0.011 {
		t.Fatalf("total: %+v", r.Total)
	}
	// left out: as before root's usage
	p.Admin = AdminExcluded
	r, _ = buildMarginReport(db, p, now)
	if row := r.Rows[0]; row.Requests != 2 || row.Cost != 14 || row.TestCost != 0 || r.Paid != 60 {
		t.Fatalf("excluded: %+v paid %v", row, r.Paid)
	}
	// like a user: revenue too, and its order counted
	p.Admin = AdminAsCustomer
	r, _ = buildMarginReport(db, p, now)
	if row := r.Rows[0]; row.Requests != 3 || row.Revenue != 38.16 || row.TestRequests != 0 || r.Paid != 61 {
		t.Fatalf("include: %+v paid %v", row, r.Paid)
	}
}

func TestMarginLosses(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "l.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE usage_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, input_tokens INT, output_tokens INT, quota REAL, created_at TEXT)`,
		`CREATE TABLE usage_loss (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, kind TEXT, input_tokens INT, output_tokens INT, points REAL, reason TEXT DEFAULT '', created_at TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, amount INT, state TEXT, paid_at TEXT, refunded_at TEXT)`,
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`INSERT INTO auth (id, username, is_admin) VALUES (1, 'alice', FALSE), (9, 'root', TRUE)`,
		// alice: one official dollar charged
		`INSERT INTO usage_log (user_id, model, input_tokens, output_tokens, quota, created_at) VALUES (1, 'gpt-6.2-sol', 1000, 100, 127.2, '2026-11-20 10:00:00')`,
		// paid alone: memory helper (half a dollar), an empty answer (a quarter), a lost video (a dollar)
		`INSERT INTO usage_loss (user_id, model, kind, points, created_at) VALUES
			(1, 'claude-haiku-5-5', 'helper', 63.6, '2026-11-20 10:01:00'),
			(1, 'grok-imagine-video', 'video', 127.2, '2026-11-19 10:00:00'),
			(9, 'gpt-6.2-sol', 'helper', 127.2, '2026-11-20 10:03:00')`,
		`INSERT INTO usage_loss (user_id, model, kind, points, reason, created_at) VALUES (1, 'gpt-6.2-sol', 'empty', 31.8, 'length', '2026-11-20 10:02:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)
	p := marginParams{Days: 30, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}
	r, err := buildMarginReport(db, p, now)
	if err != nil {
		t.Fatal(err)
	}
	// alice's losses: 3.5 + 1.75 + 7 yuan; root's helper call is test cost
	if r.Total.Loss != 12.25 || r.Total.LossRequests != 3 || r.Total.TestCost != 7 || r.Total.Cost != 14 {
		t.Fatalf("total: %+v", r.Total)
	}
	want := r.Total.Revenue - r.Total.Fee - r.Total.Cost - r.Total.Loss
	if math.Abs(r.Total.Margin-want) > 0.011 {
		t.Fatalf("margin %v, want %v", r.Total.Margin, want)
	}
	if len(r.Losses) != 3 || r.Losses[0].Kind != "video" || r.Losses[0].Cost != 7 {
		t.Fatalf("losses: %+v", r.Losses)
	}
	// each kind names its models (19.72)
	for _, l := range r.Losses {
		want := map[string]string{"video": "grok-imagine-video", "empty": "gpt-6.2-sol", "helper": "claude-haiku-5-5"}[l.Kind]
		if len(l.Models) != 1 || l.Models[0].Model != want || l.Models[0].Requests != 1 || l.Models[0].Cost != l.Cost {
			t.Fatalf("models of %s: %+v", l.Kind, l.Models)
		}
		if l.Kind == "empty" && l.Models[0].Reason != "length" {
			t.Fatalf("the reason an answer was empty: %+v", l.Models[0])
		}
	}
	var sol MarginRow
	for _, m := range r.Models {
		if m.Model == "gpt-6.2-sol" {
			sol = m
		}
	}
	if sol.Loss != 1.75 || sol.LossRequests != 1 || sol.TestCost != 7 {
		t.Fatalf("gpt-6.2-sol: %+v", sol)
	}
	// admin left out: its helper call is gone, alice's losses stay
	p.Admin = AdminExcluded
	r, _ = buildMarginReport(db, p, now)
	if r.Total.Loss != 12.25 || r.Total.TestCost != 0 || r.Total.Cost != 7 {
		t.Fatalf("excluded: %+v", r.Total)
	}
	// admin like a user: its helper call is a loss too
	p.Admin = AdminAsCustomer
	r, _ = buildMarginReport(db, p, now)
	if r.Total.Loss != 19.25 || r.Total.LossRequests != 4 {
		t.Fatalf("include: %+v", r.Total)
	}
}

// 19.68: points given away bring no money: their face value comes off the
// revenue (and the payment fee on it), so spending them shows as a loss.
func TestMarginGifts(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "g.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE usage_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, input_tokens INT, output_tokens INT, quota REAL, created_at TEXT)`,
		`CREATE TABLE usage_loss (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, kind TEXT, input_tokens INT, output_tokens INT, points REAL, reason TEXT DEFAULT '', created_at TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, amount INT, state TEXT, paid_at TEXT, refunded_at TEXT)`,
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`CREATE TABLE quota_gift (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, kind TEXT, points REAL, created_at TEXT)`,
		`INSERT INTO auth (id, username, is_admin) VALUES (1, 'new1', FALSE), (2, 'new2', FALSE), (9, 'root', TRUE)`,
		// two new users spent their 10 free points each
		`INSERT INTO usage_log (user_id, model, input_tokens, output_tokens, quota, created_at) VALUES
			(1, 'gpt-6.2-sol', 1000, 100, 10, '2026-11-20 10:00:00'),
			(2, 'gpt-6.2-sol', 1000, 100, 10, '2026-11-20 11:00:00')`,
		`INSERT INTO quota_gift (user_id, kind, points, created_at) VALUES
			(1, 'signup', 10, '2026-11-20 09:00:00'),
			(2, 'signup', 10, '2026-11-20 09:30:00'),
			(9, 'signup', 10, '2026-11-20 09:40:00'),
			(1, 'signup', 10, '2026-09-01 09:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)
	p := marginParams{Days: 30, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}
	r, err := buildMarginReport(db, p, now)
	if err != nil {
		t.Fatal(err)
	}
	// 20 points used, all of them the sign-up gift: no revenue at all
	// (19.81), the upstream cost is a loss; root's gift is not counted
	if r.Total.Gift != 0 || len(r.Gifts) != 0 || r.Total.Revenue != 0 || r.Total.Points != 20 || r.Total.GiftPoints != 20 {
		t.Fatalf("gifts: %+v total %+v", r.Gifts, r.Total)
	}
	if r.Total.Fee != 0 {
		t.Fatalf("no payment fee on given points: %v", r.Total.Fee)
	}
	cost := 20 / 127.2 * 7
	if math.Abs(r.Total.Margin-(-cost)) > 0.011 || r.Total.Cost != 0 || math.Abs(r.Total.Loss-cost) > 0.011 {
		t.Fatalf("margin %v cost %v loss %v, want -%v", r.Total.Margin, r.Total.Cost, r.Total.Loss, cost)
	}
	if len(r.Losses) != 1 || r.Losses[0].Kind != "signup" || r.Losses[0].Requests != 2 || r.Losses[0].Given != 2 ||
		r.Losses[0].Accounts != 2 || r.Losses[0].Points != 20 || len(r.Losses[0].Models) != 1 {
		t.Fatalf("losses: %+v", r.Losses)
	}
	if len(r.Models) != 1 || r.Models[0].Revenue != 0 || r.Models[0].Margin >= 0 {
		t.Fatalf("the model row has no revenue from the gift: %+v", r.Models)
	}
}

// 19.71: monthly cards give more points per yuan; the extra points of a card
// bought in the period are a discount (from the paid orders), and the unused
// card points taken back at the end come back (negative gift).
func TestMarginPlanBonus(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "p.db"))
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
		`INSERT INTO auth (id, username, is_admin) VALUES (1, 'u', FALSE)`,
		// a 29.90 yuan card with 359 points, and a plain 10 yuan top-up
		`INSERT INTO payment_order (user_id, amount, quota, plan_id, state, paid_at) VALUES
			(1, 2990, 359, 'month-std', 'paid', '2026-11-10 10:00:00'),
			(1, 1000, 100, '', 'paid', '2026-11-11 10:00:00')`,
		// 50 card points taken back unused at the end of an earlier period
		`INSERT INTO quota_gift (user_id, kind, points, created_at) VALUES (1, 'plan_return', -50, '2026-11-12 00:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)
	r, err := buildMarginReport(db, marginParams{Days: 30, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}, now)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]GiftRow{}
	for _, g := range r.Gifts {
		kinds[g.Kind] = g
	}
	// 359 points x 0.1 = 35.90 for 29.90 paid: 6.00 of discount; the top-up
	// has none; 50 points taken back = -5.00
	if g := kinds["plan"]; g.Count != 1 || g.Value != 6 || g.Points != 60 {
		t.Fatalf("card bonus: %+v", kinds)
	}
	if g := kinds["plan_return"]; g.Value != -5 {
		t.Fatalf("taken back: %+v", kinds)
	}
	if r.Total.Gift != 1 {
		t.Fatalf("total gift %v, want 1 (6 - 5)", r.Total.Gift)
	}
}

// Sign-up gifts are taken off as they are used, not when given (19.72):
// many new accounts never use theirs.
func TestMarginSignupGiftCountedWhenUsed(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE usage_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, input_tokens INT, output_tokens INT, quota REAL, created_at TEXT)`,
		`CREATE TABLE usage_loss (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, kind TEXT, input_tokens INT, output_tokens INT, points REAL, reason TEXT DEFAULT '', created_at TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, amount INT, state TEXT, paid_at TEXT, refunded_at TEXT)`,
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`CREATE TABLE quota_gift (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, kind TEXT, points REAL, created_at TEXT)`,
		`INSERT INTO auth (id, username) VALUES (1, 'idle'), (2, 'some'), (3, 'paid'), (4, 'early')`,
		// 1 never used it; 2 used 4 of 10; 3 used 25 (10 gift + 15 bought);
		// 4 used all 10 before the period (counted then, not again)
		`INSERT INTO quota_gift (user_id, kind, points, created_at) VALUES
			(1, 'signup', 10, '2026-11-19 09:00:00'),
			(2, 'signup', 10, '2026-11-19 09:00:00'),
			(3, 'signup', 10, '2026-11-19 09:00:00'),
			(4, 'signup', 10, '2026-11-01 09:00:00')`,
		`INSERT INTO usage_log (user_id, model, input_tokens, output_tokens, quota, created_at) VALUES
			(2, 'gpt-6.2-sol', 1, 1, 4, '2026-11-20 10:00:00'),
			(3, 'gpt-6.2-sol', 1, 1, 25, '2026-11-20 10:00:00'),
			(4, 'gpt-6.2-sol', 1, 1, 10, '2026-11-02 10:00:00'),
			(4, 'gpt-6.2-sol', 1, 1, 30, '2026-11-20 10:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)
	p := marginParams{Days: 7, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}
	r, err := buildMarginReport(db, p, now)
	if err != nil {
		t.Fatal(err)
	}
	var s LossRow
	for _, l := range r.Losses {
		if l.Kind == "signup" {
			s = l
		}
	}
	if s.Given != 3 || s.Accounts != 2 || s.Points != 14 || s.Requests != 2 || r.Total.Gift != 0 || r.Total.GiftPoints != 14 {
		t.Fatalf("given 3 in the period, 2 used 4 + 10 points: %+v (total %+v)", s, r.Total)
	}
	// revenue: 4 + 25 + 30 points charged, 14 of them the gift
	if r.Total.Points != 59 || math.Abs(r.Total.Revenue-4.5) > 0.001 {
		t.Fatalf("revenue %v points %v", r.Total.Revenue, r.Total.Points)
	}
	if math.Abs(s.Cost-14/127.2*7) > 0.011 || math.Abs(r.Total.Cost-45/127.2*7) > 0.011 {
		t.Fatalf("gift cost %v, paid cost %v", s.Cost, r.Total.Cost)
	}
}

// The gift is used up in order: what earlier requests (before the period)
// used is not counted again, a request that used the last of it is split,
// and each day and model gets its own part (19.81).
func TestMarginSignupGiftByRequest(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE usage_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, input_tokens INT, output_tokens INT, quota REAL, created_at TEXT)`,
		`CREATE TABLE usage_loss (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, kind TEXT, input_tokens INT, output_tokens INT, points REAL, reason TEXT DEFAULT '', created_at TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, amount INT, state TEXT, paid_at TEXT, refunded_at TEXT)`,
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`CREATE TABLE quota_gift (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, kind TEXT, points REAL, created_at TEXT)`,
		`INSERT INTO auth (id, username, is_admin) VALUES (1, 'new', FALSE), (2, 'old', FALSE), (9, 'root', TRUE)`,
		`INSERT INTO quota_gift (user_id, kind, points, created_at) VALUES
			(1, 'signup', 10, '2026-11-10 09:00:00'),
			(9, 'signup', 10, '2026-11-18 09:00:00')`,
		// user 1: 6 points before the period, then 3 on Claude and 5 on
		// GPT (1 of them gift, 4 bought) on the 18th, 7 bought on the 19th;
		// user 2 (no gift) pays 10; root's usage is test cost only
		`INSERT INTO usage_log (user_id, model, input_tokens, output_tokens, quota, created_at) VALUES
			(1, 'gpt-6.2-sol', 1, 1, 6, '2026-11-11 10:00:00'),
			(1, 'claude-sonnet-5-5', 1, 1, 3, '2026-11-18 10:00:00'),
			(1, 'gpt-6.2-sol', 1, 1, 5, '2026-11-18 11:00:00'),
			(1, 'gpt-6.2-sol', 1, 1, 7, '2026-11-19 10:00:00'),
			(2, 'gpt-6.2-sol', 1, 1, 10, '2026-11-18 12:00:00'),
			(9, 'gpt-6.2-sol', 1, 1, 8, '2026-11-18 13:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)
	r, err := buildMarginReport(db, marginParams{Days: 7, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}, now)
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]MarginRow{}
	for _, row := range r.Rows {
		rows[row.Day+" "+row.Model] = row
	}
	if g := rows["2026-11-18 claude-sonnet-5-5"]; g.GiftPoints != 3 || g.Revenue != 0 || g.LossRequests != 1 {
		t.Fatalf("claude on the 18th: %+v", g)
	}
	// GPT on the 18th: user 1 paid 4 of 5 (1 gift), user 2 paid 10
	if g := rows["2026-11-18 gpt-6.2-sol"]; g.GiftPoints != 1 || math.Abs(g.Revenue-1.4) > 0.001 || g.LossRequests != 1 || g.TestRequests != 1 {
		t.Fatalf("gpt on the 18th: %+v", g)
	}
	if g := rows["2026-11-19 gpt-6.2-sol"]; g.GiftPoints != 0 || math.Abs(g.Revenue-0.7) > 0.001 {
		t.Fatalf("gpt on the 19th: %+v", g)
	}
	if r.Total.GiftPoints != 4 || len(r.Losses) != 1 || r.Losses[0].Points != 4 || r.Losses[0].Accounts != 1 || r.Losses[0].Given != 0 {
		t.Fatalf("total %+v losses %+v", r.Total, r.Losses)
	}
	if len(r.Losses[0].Models) != 2 {
		t.Fatalf("by model: %+v", r.Losses[0].Models)
	}
}

// 19.90: a model whose price was set by hand off the usual rate (here
// GPT-6 Luna at 90 points per official dollar instead of 127.2) is costed at
// its own rate: a dollar of upstream cost is 7 yuan whatever the site
// charged for it. Other models keep 7/127.2 yuan per point.
func TestMarginModelRate(t *testing.T) {
	oldEngine := globals.SqliteEngine
	globals.SqliteEngine = true
	oldCharge := channel.ChargeInstance
	t.Cleanup(func() {
		globals.SqliteEngine = oldEngine
		channel.ChargeInstance = oldCharge
		viper.Set("charge", nil)
	})
	viper.Set("charge", []map[string]interface{}{
		{"id": 1, "type": "token-billing", "models": []string{"gpt-6-luna"}, "input": 0.009, "output": 0.045},
		{"id": 2, "type": "token-billing", "models": []string{"gpt-6.2-sol", "claude-sonnet-5-5"}, "input": 0.2544, "output": 1.272},
	})
	channel.ChargeInstance = channel.NewChargeManager()

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE usage_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, input_tokens INT, output_tokens INT, quota REAL, created_at TEXT)`,
		`CREATE TABLE usage_loss (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, kind TEXT, input_tokens INT, output_tokens INT, points REAL, reason TEXT DEFAULT '', created_at TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, amount INT, state TEXT, paid_at TEXT, refunded_at TEXT)`,
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`INSERT INTO auth (id, username, is_admin) VALUES (1, 'alice', FALSE)`,
		// one official dollar of each: 90 points of Luna, 127.2 of GPT-6.2
		`INSERT INTO usage_log (user_id, model, input_tokens, output_tokens, quota, created_at) VALUES
			(1, 'gpt-6-luna', 1000, 100, 90, '2026-11-20 10:00:00'),
			(1, 'gpt-6.2-sol', 1000, 100, 127.2, '2026-11-20 10:00:00')`,
		// a Luna answer lost: 45 points, half a dollar
		`INSERT INTO usage_loss (user_id, model, kind, points, created_at) VALUES (1, 'gpt-6-luna', 'empty', 45, '2026-11-20 10:01:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)
	p := marginParams{Days: 30, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}
	r, err := buildMarginReport(db, p, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range r.Rows {
		switch row.Model {
		case "gpt-6-luna":
			if row.Revenue != 9 || row.Cost != 7 || row.Loss != 3.5 {
				t.Fatalf("Luna: %+v", row)
			}
		case "gpt-6.2-sol":
			if row.Cost != 7 {
				t.Fatalf("GPT-6.2: %+v", row)
			}
		}
	}
	if len(r.Rates) != 1 || r.Rates[0].Model != "gpt-6-luna" || r.Rates[0].PointsPerUSD != 90 {
		t.Fatalf("rates: %+v", r.Rates)
	}
}

// 19.91: points given away for free (by hand, invitation codes...) cost
// only what their use costs upstream. They are spent before bought points,
// in the order given; points never used cost nothing, and requests made
// before a gift are not paid with it.
func TestMarginFreeGiftsCostOnlyWhenUsed(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "f.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE usage_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, input_tokens INT, output_tokens INT, quota REAL, created_at TEXT)`,
		`CREATE TABLE usage_loss (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, kind TEXT, input_tokens INT, output_tokens INT, points REAL, reason TEXT DEFAULT '', created_at TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, amount INT, state TEXT, paid_at TEXT, refunded_at TEXT)`,
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`CREATE TABLE quota_gift (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, kind TEXT, points REAL, created_at TEXT)`,
		`INSERT INTO auth (id, username, is_admin) VALUES (5, 'customer', FALSE), (6, 'quiet', FALSE)`,
		// 720 points after-sales on the 10th, 50 from an invitation code on the 14th;
		// "quiet" got 1000 and never used them
		`INSERT INTO quota_gift (user_id, kind, points, created_at) VALUES
			(5, 'manual', 720, '2026-11-10 12:00:00'),
			(5, 'invitation', 50, '2026-11-14 12:00:00'),
			(6, 'manual', 1000, '2026-11-10 12:00:00')`,
		`INSERT INTO usage_log (user_id, model, input_tokens, output_tokens, quota, created_at) VALUES
			(5, 'gpt-6.2-sol', 1000, 100, 127.2, '2026-11-09 10:00:00'),
			(5, 'gpt-6.2-sol', 1000, 100, 127.2, '2026-11-12 10:00:00'),
			(5, 'gpt-6.2-sol', 1000, 100, 172.8, '2026-11-13 10:00:00'),
			(5, 'gpt-6.2-sol', 1000, 100, 800, '2026-11-15 10:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 22, 15, 0, 0, 0, time.Local)
	p := marginParams{Days: 30, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}
	r, err := buildMarginReport(db, p, now)
	if err != nil {
		t.Fatal(err)
	}
	// paid: the 127.2 points before the gift and the 330 after both gifts ran out
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.011 }
	if !near(r.Total.Revenue, 45.72) || r.Total.GiftPoints != 770 || r.Total.Gift != 0 || len(r.Gifts) != 0 {
		t.Fatalf("revenue %v gift points %v gift %v %+v", r.Total.Revenue, r.Total.GiftPoints, r.Total.Gift, r.Gifts)
	}
	giftCost := 770 / 127.2 * 7
	if !near(r.Total.Loss, giftCost) || !near(r.Total.Cost, 457.2/127.2*7) {
		t.Fatalf("loss %v (want %v) cost %v", r.Total.Loss, giftCost, r.Total.Cost)
	}
	var row LossRow
	for _, l := range r.Losses {
		if l.Kind == lossGift {
			row = l
		}
	}
	if row.Given != 3 || row.GivenPoints != 1770 || row.Accounts != 1 || row.Points != 770 || row.Requests != 3 || !near(row.Cost, giftCost) {
		t.Fatalf("gift row: %+v", row)
	}
	// margin = revenue - fee - cost - loss: the 1000 unused points cost nothing
	if !near(r.Total.Margin, 45.72-45.72*0.026-457.2/127.2*7-giftCost) {
		t.Fatalf("margin %v", r.Total.Margin)
	}
}

// 19.92: fixed costs are spread over the report's days; the defaults are
// the domain (¥90.25 a year) and the server ($6 a month, at ¥7 a dollar).
// 19.93: 30 days count as a month, so the 30-day report takes exactly a
// month of them.
func TestMarginFixedCosts(t *testing.T) {
	oldEngine := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = oldEngine; viper.Set(fixedCostKey, nil) })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "fc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE usage_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, model TEXT, input_tokens INT, output_tokens INT, quota REAL, created_at TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, amount INT, state TEXT, paid_at TEXT, refunded_at TEXT)`,
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`INSERT INTO auth (id, username) VALUES (1, 'alice')`,
		`INSERT INTO usage_log (user_id, model, input_tokens, output_tokens, quota, created_at) VALUES (1, 'gpt-6.2-sol', 1000, 100, 1272, '2026-11-20 10:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)
	p := marginParams{Days: 30, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}
	r, err := buildMarginReport(db, p, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Fixed) != 2 || r.Fixed[0].Cost != 7.52 || r.Fixed[1].Cost != 42 || r.FixedCost != 49.52 ||
		r.Fixed[0].Monthly != 7.52 || r.Fixed[1].Monthly != 42 || r.FixedMonthly != 49.52 {
		t.Fatalf("fixed: %+v total %v monthly %v", r.Fixed, r.FixedCost, r.FixedMonthly)
	}
	if math.Abs(r.Net-(r.Total.Margin-49.52)) > 0.011 {
		t.Fatalf("net %v margin %v", r.Net, r.Total.Margin)
	}
	// a 7-day report takes 7 days of them
	p.Days = 7
	r7, _ := buildMarginReport(db, p, now)
	if want := round2(90.25/12*7/30) + round2(42*7/30.0); math.Abs(r7.FixedCost-want) > 0.011 || r7.FixedMonthly != 49.52 {
		t.Fatalf("7 days: %v want %v", r7.FixedCost, want)
	}

	// a saved list replaces the defaults; an empty one means none
	saved := []FixedCost(nil)
	old := saveFixedCosts
	saveFixedCosts = func(list []FixedCost) error { saved = list; viper.Set(fixedCostKey, list); return nil }
	t.Cleanup(func() { saveFixedCosts = old })
	if _, err := validateFixedCosts([]FixedCost{{Name: "x", Amount: 1, Currency: "EUR", Period: periodMonth}}); err == nil {
		t.Fatal("unknown currency refused")
	}
	if _, err := validateFixedCosts([]FixedCost{{Name: " ", Amount: 1, Currency: currencyCNY, Period: periodMonth}}); err == nil {
		t.Fatal("empty name refused")
	}
	list, err := validateFixedCosts([]FixedCost{{Name: " COS 备份 ", Amount: 3.456, Currency: currencyCNY, Period: periodMonth}})
	if err != nil || list[0].Name != "COS 备份" || list[0].Amount != 3.46 {
		t.Fatalf("validated: %+v %v", list, err)
	}
	_ = saveFixedCosts(list)
	if got := loadFixedCosts(); len(got) != 1 || got[0].Name != "COS 备份" || len(saved) != 1 {
		t.Fatalf("loaded: %+v", got)
	}
	_ = saveFixedCosts([]FixedCost{})
	p.Days = 30
	r0, _ := buildMarginReport(db, p, now)
	if len(r0.Fixed) != 0 || r0.FixedCost != 0 || r0.Net != r0.Total.Margin {
		t.Fatalf("none: %+v", r0.Fixed)
	}
}

// 19.95: a calendar month instead of the last N days.
func TestMarginMonthPeriod(t *testing.T) {
	now := time.Date(2026, 11, 25, 15, 0, 0, 0, time.Local)
	cur := periodOf(marginParams{Month: "2026-11"}, now)
	if cur.from != "2026-11-01 00:00:00" || cur.to != "2026-12-01 00:00:00" || cur.firstDay != "2026-11-01" ||
		cur.lastDay != "2026-11-25" || cur.days != 25 || cur.monthDays != 30 || math.Abs(cur.months-25.0/30) > 1e-9 || cur.incomplete {
		t.Fatalf("this month: %+v", cur)
	}
	oct := periodOf(marginParams{Month: "2026-10"}, now)
	if oct.from != "2026-10-01 00:00:00" || oct.to != "2026-11-01 00:00:00" || oct.lastDay != "2026-10-31" ||
		oct.days != 31 || oct.months != 1 || oct.incomplete {
		t.Fatalf("October: %+v", oct)
	}
	// on 2027-01-05 October began more than 90 days ago: part of it is gone
	if o := periodOf(marginParams{Month: "2026-10"}, time.Date(2027, 1, 5, 9, 0, 0, 0, time.Local)); !o.incomplete {
		t.Fatalf("a month older than the usage log keeps is marked: %+v", o)
	}
	days := periodOf(marginParams{Days: 7}, now)
	if days.from != "2026-11-19 00:00:00" || days.to != openEnd || days.days != 7 || math.Abs(days.months-7.0/30) > 1e-9 {
		t.Fatalf("7 days: %+v", days)
	}
	for month, ok := range map[string]bool{"2026-11": true, "2026-10": true, "2026-09": true, "2026-08": false, "2026-12": false, "11": false, "": false} {
		if validMonth(month, now) != ok {
			t.Fatalf("validMonth(%q) want %v", month, ok)
		}
	}
	// across a year: January shows the two months before it
	if !validMonth("2026-11", time.Date(2027, 1, 3, 9, 0, 0, 0, time.Local)) {
		t.Fatal("November is two months before January")
	}
}

func TestMarginMonthReport(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	oldCosts := viper.Get(fixedCostKey)
	viper.Set(fixedCostKey, nil) // the defaults: ¥49.52 a month
	t.Cleanup(func() { viper.Set(fixedCostKey, oldCosts) })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "month.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE usage_log (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, token_id INT, agent TEXT, model TEXT,
			input_tokens INT, output_tokens INT, cache_read_tokens INT, cache_write_tokens INT, quota REAL,
			usage_source TEXT, subscription BOOLEAN, created_at TEXT)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT DEFAULT 1, amount INT, state TEXT, paid_at TEXT, refunded_at TEXT)`,
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`INSERT INTO auth (id, username, is_admin) VALUES (1, 'alice', FALSE)`,
		`INSERT INTO usage_log (user_id, model, input_tokens, output_tokens, quota, created_at) VALUES
			(1, 'claude-sonnet-5-5', 100, 100, 127.2, '2026-10-31 23:59:59'),
			(1, 'claude-sonnet-5-5', 100, 100, 254.4, '2026-11-01 00:00:00'),
			(1, 'claude-sonnet-5-5', 100, 100, 12.72, '2026-11-25 10:00:00')`,
		`INSERT INTO payment_order (amount, state, paid_at) VALUES (3000, 'paid', '2026-10-15 09:00:00'), (5000, 'paid', '2026-11-03 09:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 11, 25, 15, 0, 0, 0, time.Local)
	p := marginParams{Days: 30, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}

	p.Month = "2026-10"
	oct, err := buildMarginReport(db, p, now)
	if err != nil {
		t.Fatal(err)
	}
	if oct.Total.Requests != 1 || oct.Total.Points != 127.2 || oct.Paid != 30 || oct.From != "2026-10-01" || oct.To != "2026-10-31" ||
		oct.Params.Days != 31 || oct.Months != 1 || oct.FixedCost != oct.FixedMonthly || oct.FixedMonthly != 49.52 {
		t.Fatalf("October: requests %d points %v paid %v %s..%s days %d months %v fixed %v / %v",
			oct.Total.Requests, oct.Total.Points, oct.Paid, oct.From, oct.To, oct.Params.Days, oct.Months, oct.FixedCost, oct.FixedMonthly)
	}

	p.Month = "2026-11"
	nov, _ := buildMarginReport(db, p, now)
	if nov.Total.Requests != 2 || math.Abs(nov.Total.Points-267.12) > 1e-6 || nov.Paid != 50 || nov.Params.Days != 25 ||
		nov.FixedCost != round2(49.52*25/30) || nov.MonthDays != 30 {
		t.Fatalf("November: requests %d points %v paid %v days %d fixed %v", nov.Total.Requests, nov.Total.Points, nov.Paid, nov.Params.Days, nov.FixedCost)
	}

	// the last 30 days are unchanged: 10-27 .. 11-25
	p.Month = ""
	last, _ := buildMarginReport(db, p, now)
	if last.Total.Requests != 3 || last.Paid != 50 || last.FixedCost != 49.52 || last.From != "2026-10-27" {
		t.Fatalf("30 days: requests %d paid %v fixed %v from %s", last.Total.Requests, last.Paid, last.FixedCost, last.From)
	}
}
