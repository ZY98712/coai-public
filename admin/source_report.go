package admin

import (
	"chat/globals"
	"chat/utils"
	"database/sql"
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"
)

// Registration sources (19.103): for the accounts registered in a period,
// grouped by where they came from — how many there are, how many used the
// site, how many topped up and how much.

type SourceRow struct {
	Source     string  `json:"source"`
	Registered int     `json:"registered"`
	Active     int     `json:"active"`     // used any points (gift included)
	Paid       int     `json:"paid"`       // topped up at least once
	Amount     float64 `json:"amount"`     // yuan, paid orders not refunded
	Used       float64 `json:"used"`       // points used
	Conversion float64 `json:"conversion"` // paid / registered, percent
}

type SourceReport struct {
	From  string      `json:"from"`
	To    string      `json:"to"`
	Rows  []SourceRow `json:"rows"`
	Total SourceRow   `json:"total"`
	Since string      `json:"since"` // the first recorded source (counting started)
}

const sourceDay = "2006-01-02"

// sourcePeriod reads from/to (YYYY-MM-DD, both included) into a half-open
// range of local times; empty means everything.
func sourcePeriod(fromDay, toDay string) (from, to string) {
	from, to = "0000-01-01 00:00:00", "9999-12-31 23:59:59"
	if d, err := time.ParseInLocation(sourceDay, fromDay, time.Local); err == nil {
		from = d.Format("2006-01-02 15:04:05")
	}
	if d, err := time.ParseInLocation(sourceDay, toDay, time.Local); err == nil {
		to = d.AddDate(0, 0, 1).Format("2006-01-02 15:04:05")
	}
	return from, to
}

func GetSourceReport(db *sql.DB, fromDay, toDay string) (SourceReport, error) {
	report := SourceReport{From: fromDay, To: toDay, Rows: []SourceRow{}}
	from, to := sourcePeriod(fromDay, toDay)
	const notAdmin = ` AND COALESCE(a.is_admin, FALSE) = FALSE` + notTestAccount // test accounts too (19.107)

	rows, err := globals.QueryDb(db, `SELECT s.user_id, s.source, COALESCE(q.used, 0) FROM user_source s
		LEFT JOIN auth a ON a.id = s.user_id LEFT JOIN quota q ON q.user_id = s.user_id
		WHERE s.created_at >= ? AND s.created_at < ?`+notAdmin, from, to)
	if err != nil {
		return report, err
	}
	sourceOf := map[int64]string{}
	bySource := map[string]*SourceRow{}
	for rows.Next() {
		var id int64
		var source string
		var used float64
		if err := rows.Scan(&id, &source, &used); err != nil {
			rows.Close()
			return report, err
		}
		sourceOf[id] = source
		r := bySource[source]
		if r == nil {
			r = &SourceRow{Source: source}
			bySource[source] = r
		}
		r.Registered++
		if used > 0 {
			r.Active++
		}
		r.Used += used
	}
	rows.Close()

	paid, err := globals.QueryDb(db, `SELECT o.user_id, SUM(o.amount) FROM payment_order o
		JOIN user_source s ON s.user_id = o.user_id LEFT JOIN auth a ON a.id = o.user_id
		WHERE s.created_at >= ? AND s.created_at < ? AND o.state = 'paid'`+notAdmin+`
		GROUP BY o.user_id`, from, to)
	if err != nil {
		return report, err
	}
	for paid.Next() {
		var id int64
		var amount sql.NullInt64
		if err := paid.Scan(&id, &amount); err != nil {
			paid.Close()
			return report, err
		}
		if r := bySource[sourceOf[id]]; r != nil && amount.Int64 > 0 {
			r.Paid++
			r.Amount += float64(amount.Int64) / 100
		}
	}
	paid.Close()

	for _, r := range bySource {
		r.Used = round2(r.Used)
		r.Amount = round2(r.Amount)
		if r.Registered > 0 {
			r.Conversion = round2(float64(r.Paid) * 100 / float64(r.Registered))
		}
		report.Rows = append(report.Rows, *r)
		report.Total.Registered += r.Registered
		report.Total.Active += r.Active
		report.Total.Paid += r.Paid
		report.Total.Amount += r.Amount
		report.Total.Used += r.Used
	}
	sort.Slice(report.Rows, func(i, j int) bool {
		a, b := report.Rows[i], report.Rows[j]
		if a.Amount != b.Amount {
			return a.Amount > b.Amount
		}
		if a.Registered != b.Registered {
			return a.Registered > b.Registered
		}
		return a.Source < b.Source
	})
	report.Total.Source = "total"
	report.Total.Amount = round2(report.Total.Amount)
	report.Total.Used = round2(report.Total.Used)
	if report.Total.Registered > 0 {
		report.Total.Conversion = round2(float64(report.Total.Paid) * 100 / float64(report.Total.Registered))
	}
	var since sql.NullString
	_ = globals.QueryRowDb(db, `SELECT MIN(created_at) FROM user_source`).Scan(&since)
	if since.Valid && len(since.String) >= 10 {
		report.Since = since.String[:10]
	}
	return report, nil
}

// SourceReportAPI: GET /admin/report/sources?from=2026-11-01&to=2026-11-30
func SourceReportAPI(c *gin.Context) {
	report, err := GetSourceReport(utils.GetDBFromContext(c), c.Query("from"), c.Query("to"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": report})
}
