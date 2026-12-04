package cli

import (
	"chat/connection"
	"chat/globals"
	"database/sql"
	"fmt"
	"math"
	"time"
)

// Version 19.18 raised model prices by 20% (12.72 instead of 10.6 CNY per
// official dollar). Balances bought before keep their value: every positive
// balance gets 20% more points, once.
//
//	/chat balance-bonus           preview: who gets how much
//	/chat balance-bonus --apply   add the points (refused if already done)
//	/chat balance-bonus --undo    take exactly those points back
//
// Each user's bonus is recorded in balance_bonus under bonusTag; the record
// both blocks a second --apply and tells --undo what to take back. Run it
// while the site is stopped, so no request holds part of a balance.
const (
	bonusTag   = "price-12.72"
	bonusRatio = 0.2
)

func BalanceBonusCommand(args []string) {
	apply, undo := false, false
	for _, arg := range args {
		switch arg {
		case "--apply":
			apply = true
		case "--undo":
			undo = true
		default:
			fmt.Printf("unknown argument %q (use --apply or --undo)\n", arg)
			return
		}
	}

	db := connection.ConnectDatabase()
	if err := runBalanceBonus(db, apply, undo, time.Now()); err != nil {
		fmt.Println("error:", err.Error())
	}
}

func createBonusTable(db *sql.DB) error {
	_, err := globals.ExecDb(db, `CREATE TABLE IF NOT EXISTS balance_bonus (
		  tag VARCHAR(64) NOT NULL,
		  user_id INT NOT NULL,
		  quota_before DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  bonus DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  created_at DATETIME NULL,
		  PRIMARY KEY (tag, user_id)
		)`)
	return err
}

func bonusApplied(q interface {
	QueryRow(string, ...interface{}) *sql.Row
}, tag string) (int, float64, error) {
	var count int
	var total sql.NullFloat64
	err := q.QueryRow(globals.PreflightSql(`SELECT COUNT(*), SUM(bonus) FROM balance_bonus WHERE tag = ?`), tag).Scan(&count, &total)
	return count, total.Float64, err
}

func lockSuffix() string {
	if globals.SqliteEngine {
		return ""
	}
	return " FOR UPDATE"
}

func txExec(tx *sql.Tx, query string, args ...interface{}) error {
	_, err := tx.Exec(globals.PreflightSql(query), args...)
	return err
}

func bonusFor(quota float64) float64 {
	return math.Floor(quota*bonusRatio*1e6) / 1e6
}

func runBalanceBonus(db *sql.DB, apply, undo bool, now time.Time) error {
	if db == nil {
		return fmt.Errorf("no database connection")
	}
	if err := createBonusTable(db); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	done, given, err := bonusApplied(tx, bonusTag)
	if err != nil {
		return err
	}

	if undo {
		if done == 0 {
			fmt.Println("nothing to undo: the bonus was not applied")
			return nil
		}
		rows, err := tx.Query(globals.PreflightSql(`SELECT user_id, bonus FROM balance_bonus WHERE tag = ?`+lockSuffix()), bonusTag)
		if err != nil {
			return err
		}
		type item struct {
			user  int64
			bonus float64
		}
		var items []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.user, &it.bonus); err != nil {
				_ = rows.Close()
				return err
			}
			items = append(items, it)
		}
		_ = rows.Close()
		for _, it := range items {
			if it.bonus > 0 {
				if err := txExec(tx, `UPDATE quota SET quota = quota - ? WHERE user_id = ?`, it.bonus, it.user); err != nil {
					return err
				}
			}
		}
		if err := txExec(tx, `DELETE FROM balance_bonus WHERE tag = ?`, bonusTag); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		fmt.Printf("undone: %.2f points taken back from the users who got the bonus\n", given)
		return nil
	}

	if done > 0 {
		fmt.Printf("already applied (%.2f points added). Nothing changed.\n", given)
		return nil
	}

	rows, err := tx.Query(globals.PreflightSql(`SELECT user_id, quota FROM quota WHERE quota > 0 ORDER BY quota DESC` + lockSuffix()))
	if err != nil {
		return err
	}
	type balance struct {
		user  int64
		quota float64
	}
	var list []balance
	for rows.Next() {
		var b balance
		if err := rows.Scan(&b.user, &b.quota); err != nil {
			_ = rows.Close()
			return err
		}
		list = append(list, b)
	}
	_ = rows.Close()

	total := 0.0
	fmt.Printf("bonus %.0f%% for %d users with a positive balance:\n", bonusRatio*100, len(list))
	for i, b := range list {
		bonus := bonusFor(b.quota)
		total += bonus
		if i < 30 {
			fmt.Printf("  user %d: %.2f -> %.2f (+%.2f)\n", b.user, b.quota, b.quota+bonus, bonus)
		}
	}
	if len(list) > 30 {
		fmt.Printf("  ... and %d more\n", len(list)-30)
	}
	fmt.Printf("total: +%.2f points (about %.2f yuan at 10 points per yuan)\n", total, total/10)

	if !apply {
		fmt.Println("preview only: nothing changed. Run again with --apply to add the points.")
		return nil
	}

	stamp := now.Format("2006-01-02 15:04:05")
	for _, b := range list {
		bonus := bonusFor(b.quota)
		if err := txExec(tx, `UPDATE quota SET quota = quota + ? WHERE user_id = ?`, bonus, b.user); err != nil {
			return err
		}
		if err := txExec(tx, `INSERT INTO balance_bonus (tag, user_id, quota_before, bonus, created_at) VALUES (?, ?, ?, ?, ?)`,
			bonusTag, b.user, b.quota, bonus, stamp); err != nil {
			return err
		}
	}
	// A marker row, so an empty run still counts as done.
	if err := txExec(tx, `INSERT INTO balance_bonus (tag, user_id, quota_before, bonus, created_at) VALUES (?, 0, 0, 0, ?)`,
		bonusTag, stamp); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	fmt.Printf("done: %d users got +%.2f points in total\n", len(list), total)
	return nil
}
