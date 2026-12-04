package admin

import (
	"chat/auth"
	"chat/globals"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestSourceReport(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`CREATE TABLE quota (user_id INT UNIQUE, quota REAL, used REAL)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, amount INT, state TEXT, paid_at TEXT, refunded_at TEXT)`,
		`CREATE TABLE user_source (user_id INT PRIMARY KEY, source TEXT NOT NULL, referrer TEXT NOT NULL DEFAULT '', landing TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	users := []struct {
		id     int64
		admin  bool
		source string
		at     string
		used   float64
		orders []int // fen, paid
		refund int   // fen, refunded
	}{
		{1, true, "zhihu", "2026-11-10 10:00:00", 50, []int{100000}, 0}, // admin: left out
		{2, false, "zhihu", "2026-11-10 11:00:00", 12.5, []int{1000, 2000}, 0},
		{3, false, "zhihu", "2026-11-11 09:00:00", 0, nil, 0},
		{4, false, "xhs", "2026-11-12 09:00:00", 3, nil, 500}, // only a refunded order
		{5, false, "direct", "2026-11-20 23:59:59", 1, []int{600}, 0},
		{6, false, "zhihu", "2026-10-31 23:59:59", 9, []int{9900}, 0}, // before the period
	}
	for _, u := range users {
		db.Exec(`INSERT INTO auth (id, username, is_admin) VALUES (?, ?, ?)`, u.id, "u", u.admin)
		db.Exec(`INSERT INTO quota (user_id, quota, used) VALUES (?, 0, ?)`, u.id, u.used)
		db.Exec(`INSERT INTO user_source (user_id, source, created_at) VALUES (?, ?, ?)`, u.id, u.source, u.at)
		for _, amount := range u.orders {
			db.Exec(`INSERT INTO payment_order (user_id, amount, state, paid_at) VALUES (?, ?, 'paid', '2026-11-25 10:00:00')`, u.id, amount)
		}
		if u.refund > 0 {
			db.Exec(`INSERT INTO payment_order (user_id, amount, state, paid_at, refunded_at) VALUES (?, ?, 'refunded', '2026-11-13 10:00:00', '2026-11-14 10:00:00')`, u.id, u.refund)
		}
	}
	report, err := GetSourceReport(db, "2026-11-01", "2026-11-20")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]SourceRow{}
	for _, r := range report.Rows {
		got[r.Source] = r
	}
	z := got["zhihu"]
	if z.Registered != 2 || z.Active != 1 || z.Paid != 1 || z.Amount != 30 || z.Used != 12.5 || z.Conversion != 50 {
		t.Fatalf("zhihu: %+v", z)
	}
	if x := got["xhs"]; x.Registered != 1 || x.Paid != 0 || x.Amount != 0 || x.Active != 1 {
		t.Fatalf("a refunded top-up is not counted: %+v", x)
	}
	if d := got["direct"]; d.Registered != 1 || d.Amount != 6 {
		t.Fatalf("the last day of the period is included: %+v", d)
	}
	if report.Total.Registered != 4 || report.Total.Paid != 2 || report.Total.Amount != 36 {
		t.Fatalf("total: %+v", report.Total)
	}
	// a test account is left out like an admin (19.107)
	if err := SetTestAccount(db, 5, true); err != nil {
		t.Fatal(err)
	}
	report, err = GetSourceReport(db, "2026-11-01", "2026-11-20")
	if err != nil {
		t.Fatal(err)
	}
	if report.Total.Registered != 3 || report.Total.Amount != 30 {
		t.Fatalf("test account counted: %+v", report.Total)
	}
	if err := SetTestAccount(db, 5, false); err != nil {
		t.Fatal(err)
	}
	if report.Rows[0].Source != "zhihu" {
		t.Fatalf("sorted by top-ups: %+v", report.Rows)
	}
	if report.Since != "2026-10-31" {
		t.Fatalf("since: %q", report.Since)
	}
	all, _ := GetSourceReport(db, "", "")
	if all.Total.Registered != 5 {
		t.Fatalf("all time (admins left out): %+v", all.Total)
	}

	// recording a sign-up end to end
	auth.RecordSource(db, 7, "", "https://www.bilibili.com/video/x", "/why.html?x=1", false, "chat.example.com")
	var source, ref, landing string
	if err := db.QueryRow(`SELECT source, referrer, landing FROM user_source WHERE user_id = 7`).Scan(&source, &ref, &landing); err != nil {
		t.Fatal(err)
	}
	if source != "ref:bilibili.com" || ref != "bilibili.com" || landing != "/why.html" {
		t.Fatalf("recorded %q %q %q", source, ref, landing)
	}
}
