package auth

import (
	"chat/channel"
	"chat/gift"
	"chat/globals"
	"database/sql"
	"fmt"
	"sync"
	"time"
)

func (u *User) CreateInitialQuota(db *sql.DB) bool {
	initial := channel.SystemInstance.GetInitialQuota()
	_, err := globals.ExecDb(db, `
		INSERT INTO quota (user_id, quota, used) VALUES (?, ?, ?)
	`, u.GetID(db), initial, 0.)
	if err == nil {
		// the sign-up gift: points nobody paid for (margin report, 19.68)
		gift.Record(db, u.GetID(db), gift.Signup, initial)
	}
	return err == nil
}

func (u *User) GetQuota(db *sql.DB) float32 {
	var quota float32
	if err := globals.QueryRowDb(db, "SELECT quota FROM quota WHERE user_id = ?", u.GetID(db)).Scan(&quota); err != nil {
		return 0.
	}
	return quota
}

func (u *User) GetUsedQuota(db *sql.DB) float32 {
	var quota float32
	if err := globals.QueryRowDb(db, "SELECT used FROM quota WHERE user_id = ?", u.GetID(db)).Scan(&quota); err != nil {
		return 0.
	}
	return quota
}

func (u *User) SetQuota(db *sql.DB, quota float32) bool {
	_, err := globals.ExecDb(db, `
		INSERT INTO quota (user_id, quota, used) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE quota = ?
	`, u.GetID(db), quota, 0., quota)
	return err == nil
}

func (u *User) SetUsedQuota(db *sql.DB, used float32) bool {
	_, err := globals.ExecDb(db, `
		INSERT INTO quota (user_id, quota, used) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE used = ?
	`, u.GetID(db), 0., used, used)
	return err == nil
}

func (u *User) IncreaseQuota(db *sql.DB, quota float32) bool {
	_, err := globals.ExecDb(db, `
		INSERT INTO quota (user_id, quota, used) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE quota = quota + ?
	`, u.GetID(db), quota, 0., quota)
	return err == nil
}

func (u *User) IncreaseUsedQuota(db *sql.DB, used float32) bool {
	_, err := globals.ExecDb(db, `
		INSERT INTO quota (user_id, quota, used) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE used = used + ?
	`, u.GetID(db), 0., used, used)
	return err == nil
}

func (u *User) DecreaseQuota(db *sql.DB, quota float32) bool {
	_, err := globals.ExecDb(db, `
		INSERT INTO quota (user_id, quota, used) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE quota = quota - ?
	`, u.GetID(db), quota, 0., quota)
	return err == nil
}

func (u *User) UseQuota(db *sql.DB, quota float32) bool {
	if quota == 0 {
		return true
	}
	if !u.DecreaseQuota(db, quota) {
		return false
	}
	return u.IncreaseUsedQuota(db, quota)
}

// UseQuotaUpTo charges quota, but never more than the balance (19.70: a
// balance does not go below 0). It returns what was taken.
func (u *User) UseQuotaUpTo(db *sql.DB, quota float32) float32 {
	if quota <= 0 {
		return 0
	}
	userID := u.GetID(db) // before the transaction: it may hold the only connection
	tx, err := db.Begin()
	if err != nil {
		return 0
	}
	defer func() { _ = tx.Rollback() }()
	var balance float64
	if err := tx.QueryRow(globals.PreflightSql(`SELECT quota FROM quota WHERE user_id = ?`+lockRows()), userID).Scan(&balance); err != nil {
		return 0
	}
	charge := quota
	if float32(balance) < charge {
		charge = float32(balance)
	}
	if charge <= 0 {
		return 0
	}
	if _, err := execTx(tx, `UPDATE quota SET quota = quota - ?, used = used + ? WHERE user_id = ?`, charge, charge, userID); err != nil {
		return 0
	}
	if tx.Commit() != nil {
		return 0
	}
	return charge
}

// PayedQuota charges quota only when the balance covers it. The check and
// the deduction are one conditional UPDATE, so two concurrent purchases
// cannot both pass the check and overdraw the balance.
func (u *User) PayedQuota(db *sql.DB, quota float32) bool {
	if quota == 0 {
		return true
	}

	res, err := globals.ExecDb(db, `
		UPDATE quota SET quota = quota - ?, used = used + ?
		WHERE user_id = ? AND quota >= ?
	`, quota, quota, u.GetID(db), quota)
	if err != nil {
		return false
	}
	affected, err := res.RowsAffected()
	return err == nil && affected == 1
}

func (u *User) PayedQuotaAsAmount(db *sql.DB, amount float32) bool {
	return u.PayedQuota(db, amount*10)
}

// QuotaReservation is quota held from a user's balance (and, for requests
// made with a sub-key, from that key's own quota) while a request runs.
// Reserve before calling the upstream model, then Settle with the real cost,
// or Release to give everything back. Only the first Settle or Release takes
// effect, so `defer reservation.Release(db)` is a safe catch-all after a
// successful reservation. A nil reservation is valid and does nothing.
type QuotaReservation struct {
	userID  int64
	tokenID int64
	amount  float32
	holdID  int64 // its row in quota_hold (0: not recorded there)
	once    sync.Once
	charged float32 // what Settle actually took (at most the balance, 19.70)
}

var (
	errInsufficientQuota      = fmt.Errorf("insufficient quota")
	errInsufficientTokenQuota = fmt.Errorf("insufficient api key quota")
)

// Quota held by requests that are still running, per user, so the website
// can show it next to the balance ("冻结中"). The holds themselves are in the
// database; this is only a running total kept in memory. Background video
// jobs re-register their holds through RestoreReservation after a restart.
var (
	frozenMu sync.Mutex
	frozen   = map[int64]float64{}
)

func addFrozen(userID int64, amount float32) {
	if userID <= 0 || amount == 0 {
		return
	}
	frozenMu.Lock()
	defer frozenMu.Unlock()
	total := frozen[userID] + float64(amount)
	if total < 1e-6 {
		delete(frozen, userID)
		return
	}
	frozen[userID] = total
}

// FrozenQuota returns the quota currently held by the user's running
// requests (0 when none).
func FrozenQuota(userID int64) float32 {
	frozenMu.Lock()
	defer frozenMu.Unlock()
	return float32(frozen[userID])
}

func execTx(tx *sql.Tx, query string, args ...interface{}) (sql.Result, error) {
	return tx.Exec(globals.PreflightSql(query), args...)
}

// ReserveQuota atomically holds amount from the balance. It fails when the
// balance is lower than amount. The check and the hold are one conditional
// UPDATE, so concurrent requests cannot together spend more than the balance.
func (u *User) ReserveQuota(db *sql.DB, amount float32) (*QuotaReservation, error) {
	return u.ReserveQuotaWithToken(db, amount, 0)
}

// ReserveQuotaWithToken holds amount from the user's balance and, when
// tokenID > 0, also from that sub-key's quota (unless the key is unlimited).
// Both holds happen in one transaction with conditional UPDATEs, so neither
// the balance nor the key's quota can be overdrawn by concurrent requests.
func (u *User) ReserveQuotaWithToken(db *sql.DB, amount float32, tokenID int64) (*QuotaReservation, error) {
	return u.reserve(db, amount, tokenID, true)
}

// reserve holds the amount; record writes the hold to quota_hold (in the
// same transaction), so it is given back after a crash or restart. Video
// jobs keep their holds in their own table and do not record them.
func (u *User) reserve(db *sql.DB, amount float32, tokenID int64, record bool) (*QuotaReservation, error) {
	if amount <= 0 {
		return nil, nil
	}
	if record {
		ensureHoldTable(db)
	}
	r, err := u.reserveOnce(db, amount, tokenID, record)
	if err != nil && record && isMissingHoldTable(err) {
		// the table was not there after all (a database set up some other
		// way): create it and try again
		holdTables.Delete(db)
		ensureHoldTable(db)
		r, err = u.reserveOnce(db, amount, tokenID, record)
	}
	return r, err
}

func (u *User) reserveOnce(db *sql.DB, amount float32, tokenID int64, record bool) (*QuotaReservation, error) {
	userID := u.GetID(db)
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	if tokenID > 0 {
		res, err := execTx(tx, `
			UPDATE api_token SET used_quota = used_quota + ?
			WHERE id = ? AND user_id = ? AND (infinite_quota OR quota - used_quota >= ?)
		`, amount, tokenID, userID, amount)
		if err != nil {
			return nil, err
		}
		if n, err := res.RowsAffected(); err != nil {
			return nil, err
		} else if n != 1 {
			return nil, errInsufficientTokenQuota
		}
	}

	res, err := execTx(tx, `
		UPDATE quota SET quota = quota - ?
		WHERE user_id = ? AND quota >= ?
	`, amount, userID, amount)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n != 1 {
		return nil, errInsufficientQuota
	}

	var holdID int64
	if record {
		res, err := execTx(tx, `INSERT INTO quota_hold (user_id, token_id, amount) VALUES (?, ?, ?)`, userID, tokenID, amount)
		if err != nil {
			return nil, err
		}
		if holdID, err = res.LastInsertId(); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	addFrozen(userID, amount)
	trackHold(1)
	return &QuotaReservation{userID: userID, tokenID: tokenID, amount: amount, holdID: holdID}, nil
}

// Amount returns the reserved quota (0 for a nil reservation).
// RestoreReservation rebuilds a hold saved by a background job (for example
// after a restart) so it can still be settled or released.
func RestoreReservation(userID, tokenID int64, amount float32) *QuotaReservation {
	if amount <= 0 {
		return nil
	}
	addFrozen(userID, amount)
	trackHold(1)
	return &QuotaReservation{userID: userID, tokenID: tokenID, amount: amount}
}

func (r *QuotaReservation) Amount() float32 {
	if r == nil {
		return 0
	}
	return r.amount
}

// finish returns the reservation and charges actual (0 for a release) to the
// balance and the sub-key in one transaction. A recorded hold is deleted in
// the same transaction; when its row is already gone (given back at startup
// while this request was still running elsewhere), the amount is not given
// back twice: only actual is charged.
func (r *QuotaReservation) finish(db *sql.DB, actual float32, settle bool) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	held := r.amount
	if r.holdID > 0 {
		res, err := execTx(tx, `DELETE FROM quota_hold WHERE id = ?`, r.holdID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			held = 0
		}
	}

	// Rows are locked in the order the hold took them (the sub-key, then
	// the balance), so a hold and a settlement on one sub-key cannot
	// deadlock on MySQL (19.70).
	keyLimited := false
	var keyLeft float64
	if r.tokenID > 0 {
		var quota, used float64
		var infinite bool
		err := tx.QueryRow(globals.PreflightSql(`SELECT quota, used_quota, infinite_quota FROM api_token WHERE id = ?`+lockRows()), r.tokenID).Scan(&quota, &used, &infinite)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if err == nil && !infinite {
			keyLimited, keyLeft = true, quota-used // this hold is counted in used
		}
	}

	charge := actual
	if settle {
		// The balance never goes below 0 (19.70, the owner's choice): what
		// is left of the balance plus this hold is the most a request can
		// take; the rest is a loss for the site (recorded by the caller).
		var balance float64
		if err := tx.QueryRow(globals.PreflightSql(`SELECT quota FROM quota WHERE user_id = ?`+lockRows()), r.userID).Scan(&balance); err != nil {
			return err
		}
		available := float32(balance) + held
		if keyLimited && float32(keyLeft)+held < available {
			// nor past a sub-key's own quota (19.71, the owner's choice)
			available = float32(keyLeft) + held
		}
		if charge > available {
			charge = available
		}
		if charge < 0 {
			charge = 0
		}
	}

	if r.tokenID > 0 {
		var err error
		if settle {
			_, err = execTx(tx, `UPDATE api_token SET used_quota = used_quota - ? + ?, last_used_at = ? WHERE id = ?`,
				held, charge, nowTokenTime(), r.tokenID)
		} else if held > 0 {
			_, err = execTx(tx, `UPDATE api_token SET used_quota = used_quota - ? WHERE id = ?`,
				held, r.tokenID)
		}
		if err != nil {
			return err
		}
	}

	if settle {
		if _, err := execTx(tx, `
			UPDATE quota SET quota = quota + ? - ?, used = used + ?
			WHERE user_id = ?
		`, held, charge, charge, r.userID); err != nil {
			return err
		}
	} else if held > 0 {
		if _, err := execTx(tx, `
			UPDATE quota SET quota = quota + ? WHERE user_id = ?
		`, held, r.userID); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	r.charged = charge
	return nil
}

// lockRows locks the rows read in a transaction until it ends (MySQL; a
// SQLite write transaction already has the database to itself).
func lockRows() string {
	if globals.SqliteEngine {
		return ""
	}
	return " FOR UPDATE"
}

// Charged is what Settle took from the balance: the actual cost, or less
// when the balance could not cover it (0 before Settle).
func (r *QuotaReservation) Charged() float32 {
	if r == nil {
		return 0
	}
	return r.charged
}

// finishRetrying tries finish a few times (a busy or briefly unreachable
// database).
func (r *QuotaReservation) finishRetrying(db *sql.DB, actual float32, settle bool) error {
	var err error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 200 * time.Millisecond)
		}
		if err = r.finish(db, actual, settle); err == nil {
			return nil
		}
	}
	return err
}

// Settle returns the reservation and charges the actual cost. If actual is
// higher than the reservation (for example when the local token estimate was
// low), the extra is still charged, but never more than the balance (19.70):
// Charged tells what was taken. If the charge cannot be written, the
// hold is given back (it used to stay held for good); if even that fails,
// the recorded hold is given back at the next start.
func (r *QuotaReservation) Settle(db *sql.DB, actual float32) bool {
	if r == nil {
		return false
	}
	if actual < 0 {
		actual = 0
	}

	ok := false
	r.once.Do(func() {
		defer trackHold(-1)
		defer addFrozen(r.userID, -r.amount)
		if err := r.finishRetrying(db, actual, true); err != nil {
			globals.Warn(fmt.Sprintf("[billing] failed to settle quota (user: %d, token: %d, reserved: %g, actual: %g): %s; giving the hold back",
				r.userID, r.tokenID, r.amount, actual, err.Error()))
			if err := r.finishRetrying(db, 0, false); err != nil {
				globals.Warn(fmt.Sprintf("[billing] failed to give the hold back (user: %d, hold: %d): %s; it is given back at the next start",
					r.userID, r.holdID, err.Error()))
			}
			return
		}
		ok = true
	})
	return ok
}

// Release gives the whole reservation back.
func (r *QuotaReservation) Release(db *sql.DB) {
	if r == nil {
		return
	}

	r.once.Do(func() {
		defer trackHold(-1)
		defer addFrozen(r.userID, -r.amount)
		if err := r.finishRetrying(db, 0, false); err != nil {
			globals.Warn(fmt.Sprintf("[billing] failed to release reserved quota (user: %d, token: %d, reserved: %g): %s",
				r.userID, r.tokenID, r.amount, err.Error()))
		}
	})
}
