package analysis

import (
	"chat/globals"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Income ("入账") on the admin dashboard is the money received through
// online top-ups: paid orders in payment_order (amounts are in fen).
// Refunded orders are not counted. Top-ups done by hand or with redeem codes
// leave no payment record and are not included.
//
// The dashboard used to read Redis counters that nothing increments any
// more, so it always showed 0.

const dayLayout = "2006-01-02"

// incomeByDay returns the income in yuan per day ("2006-01-02") of the
// zone loc from the instant from on. paid_at is stored in server time
// (Beijing); each order is moved to its day in loc (19.90).
func incomeByDay(db *sql.DB, from time.Time, loc *time.Location) map[string]float32 {
	result := map[string]float32{}
	if db == nil {
		return result
	}
	rows, err := globals.QueryDb(db, `SELECT amount, paid_at FROM payment_order
		WHERE state = 'paid' AND paid_at IS NOT NULL AND paid_at >= ?`, from.In(time.Local).Format("2006-01-02 15:04:05"))
	if err != nil {
		globals.Warn(fmt.Sprintf("[analysis] cannot read paid orders: %s", err.Error()))
		return result
	}
	defer rows.Close()
	for rows.Next() {
		var amount int64
		var paidAt sql.NullString
		if err := rows.Scan(&amount, &paidAt); err != nil {
			continue
		}
		day := paidDay(paidAt.String, loc)
		if day == "" {
			continue
		}
		result[day] += float32(amount) / 100
	}
	return result
}

// paidDay is the day of a stored time in loc. "2026-11-17 14:17:51" is
// server time; a driver that parses times gives "2026-11-17T14:17:51Z",
// whose clock is the stored one too.
func paidDay(stored string, loc *time.Location) string {
	text := strings.TrimSpace(stored)
	if len(text) < len(dayLayout) {
		return ""
	}
	if len(text) >= 19 {
		clock := strings.Replace(text[:19], "T", " ", 1)
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", clock, time.Local); err == nil {
			return t.In(loc).Format(dayLayout)
		}
	}
	return text[:len(dayLayout)]
}

func sumMonth(income map[string]float32, month string) float32 {
	var total float32
	for day, value := range income {
		if strings.HasPrefix(day, month+"-") {
			total += value
		}
	}
	return total
}

// BillingSummary is today's, yesterday's, this month's and last month's
// income in yuan, by the days of the viewer's zone.
type BillingSummary struct {
	Today, Yesterday, Month, LastMonth float32
}

func GetBillingSummary(db *sql.DB, loc *time.Location) BillingSummary {
	now := time.Now().In(loc)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	lastMonthStart := monthStart.AddDate(0, -1, 0)
	income := incomeByDay(db, lastMonthStart, loc)
	return BillingSummary{
		Today:     income[now.Format(dayLayout)],
		Yesterday: income[now.AddDate(0, 0, -1).Format(dayLayout)],
		Month:     sumMonth(income, now.Format("2006-01")),
		LastMonth: sumMonth(income, lastMonthStart.Format("2006-01")),
	}
}

// GetBillingData is the income per day for the last 30 days of the zone.
func GetBillingData(db *sql.DB, loc *time.Location) BillingChartForm {
	days := viewDays(loc, 30, time.Now())
	income := incomeByDay(db, days[0].start, loc)
	values := make([]float32, len(days))
	for i, d := range days {
		values[i] = income[d.date]
	}
	return BillingChartForm{Date: dayLabels(days), Value: values}
}
