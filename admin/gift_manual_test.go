package admin

import (
	"chat/gift"
	"chat/globals"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// 19.83: points the owner gave by hand are recorded on the margin page and
// come off the revenue like the other gifts.
func TestManualGift(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "mg.db"))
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
		`INSERT INTO auth (id, username, is_admin) VALUES (5, 'customer', FALSE), (77, '42', FALSE), (9, 'root', TRUE)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	gift.CreateTable(db)
	gift.CreateTable(db) // the note column is added once, again is fine
	now := time.Date(2026, 11, 22, 15, 0, 0, 0, time.Local)

	g, err := gift.RecordManual(db, "customer", 720, "2026-11-10", "售后补偿", now)
	if err != nil || g.UserID != 5 || g.Date != "2026-11-10" || g.Note != "售后补偿" {
		t.Fatalf("by name: %+v %v", g, err)
	}
	if g, err := gift.RecordManual(db, "5", 30, "", "", now); err != nil || g.UserID != 5 || g.Date != "2026-11-22" {
		t.Fatalf("by id: %+v %v", g, err)
	}
	// a user called "42" is found by name first
	if g, err := gift.RecordManual(db, "42", 1, "", "", now); err != nil || g.UserID != 77 {
		t.Fatalf("name before id: %+v %v", g, err)
	}
	for _, bad := range []struct {
		user   string
		points float64
		day    string
	}{{"nobody", 10, ""}, {"", 10, ""}, {"customer", 0, ""}, {"customer", -5, ""}, {"customer", 10, "2026-11-23"}, {"customer", 10, "2025-01-01"}, {"customer", 10, "22/11/2026"}} {
		if _, err := gift.RecordManual(db, bad.user, bad.points, bad.day, "", now); err == nil {
			t.Fatalf("refused: %+v", bad)
		}
	}

	list, err := gift.ListManual(db, "2026-11-01 00:00:00")
	if err != nil || len(list) != 3 || list[0].Username == "" || list[len(list)-1].Points != 720 {
		t.Fatalf("list: %+v %v", list, err)
	}

	r, err := buildMarginReport(db, marginParams{Days: 30, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}, now)
	if err != nil {
		t.Fatal(err)
	}
	// 19.91: a gift costs only what its use costs upstream; nothing was used
	// yet, so nothing comes off. It is listed with the losses.
	var manual LossRow
	for _, row := range r.Losses {
		if row.Kind == lossGift {
			manual = row
		}
	}
	if manual.Given != 3 || manual.GivenPoints != 751 || manual.Points != 0 || manual.Cost != 0 || r.Total.Gift != 0 || len(r.Gifts) != 0 {
		t.Fatalf("margin: %+v gifts %+v total %v", manual, r.Gifts, r.Total.Gift)
	}
	// a 7-day report leaves out the gift of the 10th
	r7, _ := buildMarginReport(db, marginParams{Days: 7, YuanPerPoint: 0.1, PointsPerUSD: 127.2, CostPerUSD: 7, FeePercent: 2.6, Admin: AdminAsCost}, now)
	for _, row := range r7.Losses {
		if row.Kind == lossGift && (row.Given != 2 || row.GivenPoints != 31) {
			t.Fatalf("7 days: %+v", row)
		}
	}

	// deleting: only manual records
	if _, err := db.Exec(`INSERT INTO quota_gift (user_id, kind, points, created_at) VALUES (5, 'invitation', 7, '2026-11-20 10:00:00')`); err != nil {
		t.Fatal(err)
	}
	var inv int64
	_ = db.QueryRow(`SELECT id FROM quota_gift WHERE kind = 'invitation'`).Scan(&inv)
	if err := gift.DeleteManual(db, inv); err == nil {
		t.Fatal("other kinds cannot be deleted")
	}
	if err := gift.DeleteManual(db, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if after, _ := gift.ListManual(db, "2026-11-01 00:00:00"); len(after) != 2 {
		t.Fatalf("after delete: %d", len(after))
	}
}
