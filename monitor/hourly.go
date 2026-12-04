package monitor

import (
	"chat/globals"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Hourly outcomes kept in the database (19.80) for the admin "线路状态"
// page: the "故障中" mark and the alerts only look at the last 10 minutes in
// memory, so a model failing one request in five all day, or a line that
// broke at night, was hard to see. Each recorded outcome is also counted
// per hour (model / channel / probe), with the error messages; the counts
// are written every minute and kept 30 days.

const (
	KindModel   = "model"
	KindChannel = "channel"
	KindProbe   = "probe" // the line check (probe.go)
)

type hourKey struct {
	hour, kind, name string
}

type hourCount struct {
	ok, fail int
	errors   map[string]int
}

var (
	hourMu  sync.Mutex
	pending = map[hourKey]*hourCount{}
)

func hourOf(t time.Time) string {
	return t.Format("2006-01-02 15") + ":00:00"
}

// countHour adds one outcome to the pending hourly counts.
func countHour(kind, name string, err error) {
	if name == "" {
		return
	}
	key := hourKey{hour: hourOf(now()), kind: kind, name: name}
	hourMu.Lock()
	defer hourMu.Unlock()
	c := pending[key]
	if c == nil {
		c = &hourCount{errors: map[string]int{}}
		pending[key] = c
	}
	if err == nil {
		c.ok++
		return
	}
	c.fail++
	msg := short(err.Error())
	if len(c.errors) < 20 || c.errors[msg] > 0 {
		c.errors[msg]++
	}
}

// RecordProbe records one line check (counted for the page only, not for
// the alerts or the "故障中" mark).
func RecordProbe(channel string, err error) {
	countHour(KindProbe, channel, err)
}

const hourlyTables = `CREATE TABLE IF NOT EXISTS monitor_hourly (
	hour VARCHAR(19) NOT NULL,
	kind VARCHAR(16) NOT NULL,
	name VARCHAR(128) NOT NULL,
	ok INT NOT NULL DEFAULT 0,
	fail INT NOT NULL DEFAULT 0,
	PRIMARY KEY (hour, kind, name)
)`

const errorTable = `CREATE TABLE IF NOT EXISTS monitor_error (
	hour VARCHAR(19) NOT NULL,
	kind VARCHAR(16) NOT NULL,
	name VARCHAR(128) NOT NULL,
	message VARCHAR(255) NOT NULL,
	count INT NOT NULL DEFAULT 0,
	PRIMARY KEY (hour, kind, name, message)
)`

// CreateTables makes the hourly tables.
func CreateTables(db *sql.DB) {
	for _, stmt := range []string{hourlyTables, errorTable} {
		if _, err := globals.ExecDb(db, stmt); err != nil {
			globals.Warn(fmt.Sprintf("[monitor] cannot create table: %s", err.Error()))
		}
	}
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// Flush writes the pending counts (called every minute, and before the
// page reads them).
func Flush(db *sql.DB) {
	if db == nil {
		return
	}
	hourMu.Lock()
	batch := pending
	pending = map[hourKey]*hourCount{}
	hourMu.Unlock()
	for key, c := range batch {
		name := cut(key.name, 128)
		res, err := globals.ExecDb(db, `UPDATE monitor_hourly SET ok = ok + ?, fail = fail + ? WHERE hour = ? AND kind = ? AND name = ?`,
			c.ok, c.fail, key.hour, key.kind, name)
		if n, _ := rowsAffected(res, err); n == 0 {
			_, _ = globals.ExecDb(db, `INSERT INTO monitor_hourly (hour, kind, name, ok, fail) VALUES (?, ?, ?, ?, ?)`,
				key.hour, key.kind, name, c.ok, c.fail)
		}
		for msg, count := range c.errors {
			msg = cut(msg, 255)
			res, err := globals.ExecDb(db, `UPDATE monitor_error SET count = count + ? WHERE hour = ? AND kind = ? AND name = ? AND message = ?`,
				count, key.hour, key.kind, name, msg)
			if n, _ := rowsAffected(res, err); n == 0 {
				_, _ = globals.ExecDb(db, `INSERT INTO monitor_error (hour, kind, name, message, count) VALUES (?, ?, ?, ?, ?)`,
					key.hour, key.kind, name, msg, count)
			}
		}
	}
}

func rowsAffected(res sql.Result, err error) (int64, error) {
	if err != nil || res == nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Cleanup removes counts older than 30 days.
func Cleanup(db *sql.DB) {
	limit := hourOf(now().AddDate(0, 0, -30))
	_, _ = globals.ExecDb(db, `DELETE FROM monitor_hourly WHERE hour < ?`, limit)
	_, _ = globals.ExecDb(db, `DELETE FROM monitor_error WHERE hour < ?`, limit)
}

// HealthRow is one model, channel or probed line over the period.
type HealthRow struct {
	Kind      string       `json:"kind"`
	Name      string       `json:"name"`
	Ok        int          `json:"ok"`
	Fail      int          `json:"fail"`
	LastFail  string       `json:"last_fail"` // the hour of the last failure
	TopErrors []ErrorCount `json:"top_errors"`
}

// ErrorCount is one error message and how often it came.
type ErrorCount struct {
	Message string `json:"message"`
	Count   int    `json:"count"`
}

// HourPoint is the requests of one hour (all models).
type HourPoint struct {
	Hour string `json:"hour"`
	Ok   int    `json:"ok"`
	Fail int    `json:"fail"`
}

// Health reads the last `hours` hours (the pending counts are written
// first). Rows with failures come first, by failure rate.
func Health(db *sql.DB, hours int) ([]HealthRow, []HourPoint, error) {
	Flush(db)
	from := hourOf(now().Add(-time.Duration(hours-1) * time.Hour))
	rows, err := globals.QueryDb(db, `SELECT kind, name, SUM(ok), SUM(fail), MAX(CASE WHEN fail > 0 THEN hour ELSE '' END)
		FROM monitor_hourly WHERE hour >= ? GROUP BY kind, name`, from)
	if err != nil {
		return nil, nil, err
	}
	var list []HealthRow
	index := map[string]int{}
	for rows.Next() {
		var r HealthRow
		if rows.Scan(&r.Kind, &r.Name, &r.Ok, &r.Fail, &r.LastFail) == nil {
			r.TopErrors = []ErrorCount{}
			index[r.Kind+"\x00"+r.Name] = len(list)
			list = append(list, r)
		}
	}
	rows.Close()

	errs, err := globals.QueryDb(db, `SELECT kind, name, message, SUM(count) AS n FROM monitor_error
		WHERE hour >= ? GROUP BY kind, name, message ORDER BY n DESC`, from)
	if err == nil {
		for errs.Next() {
			var kind, name, msg string
			var n int
			if errs.Scan(&kind, &name, &msg, &n) != nil {
				continue
			}
			if i, ok := index[kind+"\x00"+name]; ok && len(list[i].TopErrors) < 3 {
				list[i].TopErrors = append(list[i].TopErrors, ErrorCount{Message: msg, Count: n})
			}
		}
		errs.Close()
	}
	sort.SliceStable(list, func(i, j int) bool {
		ri, rj := rate(list[i]), rate(list[j])
		if ri != rj {
			return ri > rj
		}
		return strings.Compare(list[i].Name, list[j].Name) < 0
	})

	series := []HourPoint{}
	points, err := globals.QueryDb(db, `SELECT hour, SUM(ok), SUM(fail) FROM monitor_hourly WHERE hour >= ? AND kind = ? GROUP BY hour ORDER BY hour`,
		from, KindModel)
	if err == nil {
		for points.Next() {
			var p HourPoint
			if points.Scan(&p.Hour, &p.Ok, &p.Fail) == nil {
				series = append(series, p)
			}
		}
		points.Close()
	}
	if list == nil {
		list = []HealthRow{}
	}
	return list, series, nil
}

func rate(r HealthRow) float64 {
	if r.Ok+r.Fail == 0 {
		return 0
	}
	return float64(r.Fail) / float64(r.Ok+r.Fail)
}
