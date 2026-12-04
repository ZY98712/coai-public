package auth

import (
	"chat/globals"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Points held by running requests are recorded in quota_hold (one row per
// hold, written in the same transaction as the hold). A hold is deleted when
// its request is billed or released. Rows still there when the program
// starts belong to requests a crash or restart cut off: their points are
// given back (they were lost before: the hold only lived in memory).

const holdTableSQL = `
	CREATE TABLE IF NOT EXISTS quota_hold (
	  id INT PRIMARY KEY AUTO_INCREMENT,
	  user_id INT NOT NULL,
	  token_id INT NOT NULL DEFAULT 0,
	  amount DECIMAL(24, 6) NOT NULL,
	  created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	)`

var holdTables sync.Map // *sql.DB → struct{}

func isMissingHoldTable(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "quota_hold") && (strings.Contains(msg, "no such table") || strings.Contains(msg, "doesn't exist"))
}

// ensureHoldTable creates quota_hold once per database (the program creates
// it at startup too; this covers databases set up some other way).
func ensureHoldTable(db *sql.DB) {
	if _, ok := holdTables.Load(db); ok {
		return
	}
	if _, err := globals.ExecDb(db, holdTableSQL); err != nil {
		// a SQLite database opened without the SQLite setting (tests)
		if _, err2 := db.Exec(`CREATE TABLE IF NOT EXISTS quota_hold (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER NOT NULL, token_id INTEGER NOT NULL DEFAULT 0, amount REAL NOT NULL, created_at TEXT DEFAULT CURRENT_TIMESTAMP)`); err2 != nil {
			globals.Warn(fmt.Sprintf("[billing] cannot create quota_hold: %s", err.Error()))
			return
		}
	}
	holdTables.Store(db, struct{}{})
}

// CreateQuotaHoldTable is called with the other tables at startup.
func CreateQuotaHoldTable(db *sql.DB) {
	ensureHoldTable(db)
}

var activeHolds int64

func trackHold(delta int64) {
	atomic.AddInt64(&activeHolds, delta)
}

// ActiveHolds is the number of requests holding points right now.
func ActiveHolds() int64 {
	return atomic.LoadInt64(&activeHolds)
}

// WaitForHolds waits (at most timeout) until no request holds points: on
// shutdown, so the requests running can finish and be billed.
func WaitForHolds(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for ActiveHolds() > 0 {
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true
}

// RefundLeftoverHolds gives back the holds recorded before this start
// (older than a minute, so a request of another copy of the program that
// just started is not touched). Each row is deleted in the transaction that
// gives its points back; a request that is somehow still running then
// finds its row gone and is billed without the hold being given back twice.
//
// Holds made in the last minute before the start are given back in a
// second pass a little later (19.71: they were skipped until the next
// restart, and a deploy always leaves some): the newest row id is read now,
// before this copy serves anything, and rows up to it are given back after
// leftoverSecondPass.
func RefundLeftoverHolds(db *sql.DB) {
	ensureHoldTable(db)
	var last sql.NullInt64
	_ = globals.QueryRowDb(db, `SELECT MAX(id) FROM quota_hold`).Scan(&last)

	// the database's own clock (it wrote created_at; the program may run in
	// another time zone)
	older := `created_at < NOW() - INTERVAL 1 MINUTE`
	if globals.SqliteEngine {
		older = `created_at < datetime('now', '-1 minute')`
	}
	refundHoldsWhere(db, older)
	if last.Valid && last.Int64 > 0 {
		time.AfterFunc(leftoverSecondPass, func() {
			refundHoldsWhere(db, `id <= ?`, last.Int64)
		})
	}
}

var leftoverSecondPass = 70 * time.Second

func refundHoldsWhere(db *sql.DB, where string, args ...interface{}) {
	rows, err := globals.QueryDb(db, `SELECT id, user_id, token_id, amount FROM quota_hold WHERE `+where, args...)
	if err != nil {
		globals.Warn(fmt.Sprintf("[billing] cannot read leftover holds: %s", err.Error()))
		return
	}
	type hold struct {
		id, userID, tokenID int64
		amount              float64
	}
	var holds []hold
	for rows.Next() {
		var h hold
		if rows.Scan(&h.id, &h.userID, &h.tokenID, &h.amount) == nil {
			holds = append(holds, h)
		}
	}
	_ = rows.Close()

	refunded, total := 0, 0.0
	for _, h := range holds {
		if err := refundHold(db, h.id, h.userID, h.tokenID, h.amount); err != nil {
			globals.Warn(fmt.Sprintf("[billing] cannot give back hold %d (user %d, %g points): %s", h.id, h.userID, h.amount, err.Error()))
			continue
		}
		refunded++
		total += h.amount
	}
	if refunded > 0 {
		globals.Info(fmt.Sprintf("[billing] gave back %d holds left by the last run (%g points in all)", refunded, total))
	}
}

func refundHold(db *sql.DB, id, userID, tokenID int64, amount float64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := execTx(tx, `DELETE FROM quota_hold WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil // settled meanwhile
	}
	// the sub-key first, then the balance: the order a hold takes them in
	if tokenID > 0 {
		if _, err := execTx(tx, `UPDATE api_token SET used_quota = used_quota - ? WHERE id = ?`, amount, tokenID); err != nil {
			return err
		}
	}
	if _, err := execTx(tx, `UPDATE quota SET quota = quota + ? WHERE user_id = ?`, amount, userID); err != nil {
		return err
	}
	return tx.Commit()
}
