package auth

import (
	"chat/globals"
	"database/sql"
	"errors"
	"fmt"
)

var ErrRedeemOwnCode = errors.New("agents cannot redeem the codes they generated")

// redeemCode marks a code used and credits its quota in one transaction.
// The conditional UPDATE succeeds for exactly one request, so a code
// submitted many times at once is credited once.
func redeemCode(db *sql.DB, user *User, code string) (float32, error) {
	userID := user.GetID(db)
	if userID <= 0 {
		return 0, errors.New("user not found")
	}

	var agentID int64
	switch err := globals.QueryRowDb(db, `SELECT agent_id FROM agent_code WHERE code = ?`, code).Scan(&agentID); {
	case err == nil && agentID == userID:
		return 0, ErrRedeemOwnCode
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		// agent_code may not exist on very old databases; only an actual
		// match blocks the redemption.
	}

	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var quota float32
	if err := tx.QueryRow(globals.PreflightSql(`SELECT quota FROM redeem WHERE code = ?`), code).Scan(&quota); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, fmt.Errorf("redeem code not found")
		}
		return 0, err
	}
	res, err := tx.Exec(globals.PreflightSql(`
		UPDATE redeem SET used = TRUE, updated_at = CURRENT_TIMESTAMP WHERE code = ? AND used = FALSE
	`), code)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return 0, err
	} else if n != 1 {
		return 0, fmt.Errorf("this redeem code has been used")
	}

	res, err = tx.Exec(globals.PreflightSql(`UPDATE quota SET quota = quota + ? WHERE user_id = ?`), quota, userID)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return 0, err
	} else if n == 0 {
		if _, err := tx.Exec(globals.PreflightSql(`INSERT INTO quota (user_id, quota, used) VALUES (?, ?, 0)`), userID, quota); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return quota, nil
}
