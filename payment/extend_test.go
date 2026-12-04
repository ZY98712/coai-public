package payment

import (
	"chat/connection"
	"database/sql"
	"testing"
	"time"
)

// Outage compensation: every running card moves by the days, ended or
// settled cards do not, and the extension is recorded.
func TestExtendRunningPlans(t *testing.T) {
	e := newEnv(t)
	db := e.db
	connection.CreateUserPlanTable(db)
	CreatePlanExtensionTable(db)
	now := time.Date(2026, 11, 21, 12, 0, 0, 0, time.Local)
	f := func(t time.Time) string { return t.Format(timeLayout) }
	for _, stmt := range []struct {
		user    int
		expires time.Time
		settled bool
	}{
		{1, now.AddDate(0, 0, 10), false}, // running
		{2, now.Add(time.Hour), false},    // running, ends soon
		{3, now.Add(-time.Hour), true},    // ended and settled
	} {
		if _, err := db.Exec(`INSERT INTO user_plan (user_id, plan_id, points, started_at, expires_at, settled) VALUES (?, 'month-std', 720, ?, ?, ?)`,
			stmt.user, f(stmt.expires.AddDate(0, 0, -30)), f(stmt.expires), stmt.settled); err != nil {
			t.Fatal(err)
		}
	}
	if n := RunningPlanCount(db, now); n != 2 {
		t.Fatalf("running = %d, want 2", n)
	}
	if _, err := ExtendRunningPlans(db, 0, "x", now); err == nil {
		t.Fatal("0 days accepted")
	}
	if _, err := ExtendRunningPlans(db, 1, "  ", now); err == nil {
		t.Fatal("no reason accepted")
	}
	n, err := ExtendRunningPlans(db, 2, "Claude 全部模型不可用约 30 小时", now)
	if err != nil || n != 2 {
		t.Fatalf("extended %d, %v", n, err)
	}
	end := func(user int) string {
		var s sql.NullString
		_ = db.QueryRow(`SELECT expires_at FROM user_plan WHERE user_id = ?`, user).Scan(&s)
		return formatTime(s)
	}
	if end(1) != f(now.AddDate(0, 0, 12)) || end(2) != f(now.Add(time.Hour).AddDate(0, 0, 2)) {
		t.Fatalf("ends: %s, %s", end(1), end(2))
	}
	if end(3) != f(now.Add(-time.Hour)) {
		t.Fatalf("a settled card moved: %s", end(3))
	}
	list := ListPlanExtensions(db, 10)
	if len(list) != 1 || list[0].Days != 2 || list[0].Plans != 2 || list[0].Reason == "" {
		t.Fatalf("record: %+v", list)
	}
}
