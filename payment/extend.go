package payment

import (
	"chat/globals"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Compensation for a long outage (19.59, decided by the site owner): when
// all models of one provider are unavailable for more than 6 hours in a row,
// every running monthly card is extended by 1 day (1 more for each further
// full 24 hours). The admin does it with one button; the points do not
// change, only the end date moves. Top-up points never expire, so they are
// not affected.

// CreatePlanExtensionTable records each extension (who was compensated for
// what), shown in the admin panel.
func CreatePlanExtensionTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS plan_extension (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  days INT NOT NULL,
		  reason VARCHAR(255) NOT NULL DEFAULT '',
		  plans INT NOT NULL DEFAULT 0,
		  created_at DATETIME NOT NULL
		)`); err != nil {
		fmt.Println(err)
	}
}

// RunningPlanCount is how many monthly cards are running now.
func RunningPlanCount(db *sql.DB, now time.Time) int {
	var n int
	_ = globals.QueryRowDb(db, `SELECT COUNT(*) FROM user_plan WHERE settled = ? AND expires_at > ?`, false, now.Format(timeLayout)).Scan(&n)
	return n
}

// ExtendRunningPlans moves the end of every running monthly card by days
// and records it. A card renewed or settled at the same moment is left as
// it is (the update matches the old end date).
func ExtendRunningPlans(db *sql.DB, days int, reason string, now time.Time) (int, error) {
	if days < 1 || days > 30 {
		return 0, errors.New("顺延天数要在 1～30 天之间")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return 0, errors.New("请写明原因（会记录下来，例如“11 月 21 日 Claude 全部模型不可用约 8 小时”）")
	}
	if r := []rune(reason); len(r) > 200 {
		reason = string(r[:200])
	}

	rows, err := globals.QueryDb(db, `SELECT user_id, expires_at FROM user_plan WHERE settled = ? AND expires_at > ?`, false, now.Format(timeLayout))
	if err != nil {
		return 0, err
	}
	type card struct {
		user    int64
		expires sql.NullString
	}
	var cards []card
	for rows.Next() {
		var c card
		if rows.Scan(&c.user, &c.expires) == nil {
			cards = append(cards, c)
		}
	}
	_ = rows.Close()

	extended := 0
	for _, c := range cards {
		end, ok := parseTime(c.expires)
		if !ok {
			continue
		}
		res, err := globals.ExecDb(db, `UPDATE user_plan SET expires_at = ?, updated_at = ? WHERE user_id = ? AND settled = ? AND expires_at = ?`,
			end.AddDate(0, 0, days).Format(timeLayout), now.Format(timeLayout), c.user, false, end.Format(timeLayout))
		if err != nil {
			globals.Warn(fmt.Sprintf("[plan] cannot extend the card of user %d: %s", c.user, err.Error()))
			continue
		}
		if n, _ := res.RowsAffected(); n > 0 {
			extended++
		}
	}
	if _, err := globals.ExecDb(db, `INSERT INTO plan_extension (days, reason, plans, created_at) VALUES (?, ?, ?, ?)`,
		days, reason, extended, now.Format(timeLayout)); err != nil {
		globals.Warn(fmt.Sprintf("[plan] cannot record the extension: %s", err.Error()))
	}
	globals.Info(fmt.Sprintf("[plan] %d running monthly cards extended by %d day(s): %s", extended, days, reason))
	return extended, nil
}

// PlanExtension is one recorded extension.
type PlanExtension struct {
	Id        int64  `json:"id"`
	Days      int    `json:"days"`
	Reason    string `json:"reason"`
	Plans     int    `json:"plans"`
	CreatedAt string `json:"created_at"`
}

// ListPlanExtensions returns the latest extensions, newest first.
func ListPlanExtensions(db *sql.DB, limit int) []PlanExtension {
	list := make([]PlanExtension, 0)
	rows, err := globals.QueryDb(db, `SELECT id, days, reason, plans, created_at FROM plan_extension ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return list
	}
	defer rows.Close()
	for rows.Next() {
		var e PlanExtension
		var created sql.NullString
		if rows.Scan(&e.Id, &e.Days, &e.Reason, &e.Plans, &created) == nil {
			e.CreatedAt = formatTime(created)
			list = append(list, e)
		}
	}
	return list
}
