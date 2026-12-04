package analysis

import (
	"chat/connection"
	"chat/globals"
	"database/sql"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func TestIncomeFromPaidOrders(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	connection.CreatePaymentOrderTable(db)

	now := time.Now()
	day := func(d time.Time) string { return d.Format("2006-01-02") + " 12:00:00" }
	lastMonth := time.Date(now.Year(), now.Month(), 15, 0, 0, 0, 0, now.Location()).AddDate(0, -1, 0)
	orders := []struct {
		amount int
		state  string
		paidAt string
	}{
		{100, "paid", day(now)},                     // today ¥1
		{3000, "paid", day(now)},                    // today ¥30
		{999, "refunded", day(now)},                 // refunded: not income
		{777, "pending", ""},                        // not paid
		{500, "paid", day(now.AddDate(0, 0, -1))},   // yesterday ¥5
		{1000, "paid", day(lastMonth)},              // last month ¥10
		{4200, "paid", day(now.AddDate(0, 0, -80))}, // too old for the summary and chart
	}
	for i, o := range orders {
		var paid interface{}
		if o.paidAt != "" {
			paid = o.paidAt
		}
		if _, err := db.Exec(`INSERT INTO payment_order (order_id, user_id, type, amount, quota, state, created_at, expired_at, paid_at)
			VALUES (?, 1, 'xunhupay-wechat', ?, 0, ?, ?, ?, ?)`, "o"+string(rune('a'+i)), o.amount, o.state, day(now), day(now), paid); err != nil {
			t.Fatal(err)
		}
	}

	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 0.001 }
	s := GetBillingSummary(db, time.Local)
	if !near(s.Today, 31) || !near(s.Yesterday, 5) || !near(s.LastMonth, monthTotal(now.AddDate(0, -1, 0), 10, now)) {
		t.Fatalf("summary: %+v", s)
	}
	// this month: today, plus yesterday when it is in the same month
	wantMonth := float32(31)
	if strings.HasPrefix(now.AddDate(0, 0, -1).Format("2006-01-02"), now.Format("2006-01")) {
		wantMonth += 5
	}
	if !near(s.Month, wantMonth) {
		t.Fatalf("this month: %v, want %v", s.Month, wantMonth)
	}

	chart := GetBillingData(db, time.Local)
	if len(chart.Value) != 30 || !near(chart.Value[29], 31) || !near(chart.Value[28], 5) {
		t.Fatalf("chart: %v", chart.Value)
	}
	var total float32
	for _, v := range chart.Value {
		total += v
	}
	want := float32(36)
	if now.Sub(lastMonth) < 30*24*time.Hour {
		want += 10 // the last-month order is inside the 30 days
	}
	if !near(total, want) {
		t.Fatalf("30-day total %v, want %v", total, want)
	}
}

// monthTotal is the last-month income: the ¥10 order, plus yesterday's ¥5
// when yesterday falls in last month (today is the 1st).
func monthTotal(lastMonth time.Time, base float32, now time.Time) float32 {
	if now.AddDate(0, 0, -1).Format("2006-01") == lastMonth.Format("2006-01") {
		return base + 5
	}
	return base
}
