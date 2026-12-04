package gift

import (
	"chat/globals"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Points given away (19.68): the sign-up gift and the other points nobody
// paid for. They are spent like bought points, so the margin report used to
// count them as revenue; it now takes their face value off the revenue
// when they are given.
const (
	Signup     = "signup"     // the new-account gift
	Invitation = "invitation" // an invitation code
	Package    = "package"    // the built-in packages (certification, teenager)
	Commission = "commission" // referral commission turned into points
	AgentCode  = "agent"      // the discount on agent codes (codes worth more points than the agent paid, 19.71)
	Manual     = "manual"     // points the site owner gave by hand (after-sales and the like), recorded on the margin page (19.83)

	// Computed by the margin report or recorded as negative points (19.71):
	PlanBonus  = "plan"        // monthly cards give more points per yuan (from the paid orders)
	PlanReturn = "plan_return" // unused card points taken back at the end of a period (negative)
)

const timeLayout = "2006-01-02 15:04:05"

// CreateTable is called at startup.
func CreateTable(db *sql.DB) {
	columns := `
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  user_id INT NOT NULL DEFAULT 0,
		  kind VARCHAR(16) NOT NULL DEFAULT '',
		  points DECIMAL(24, 6) NOT NULL DEFAULT 0,
		  created_at DATETIME NOT NULL`
	if globals.SqliteEngine {
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS quota_gift (` + columns + `)`,
			`CREATE INDEX IF NOT EXISTS idx_quota_gift_time ON quota_gift (created_at)`,
		} {
			if _, err := globals.ExecDb(db, stmt); err != nil {
				fmt.Println(err)
			}
		}
		addNoteColumn(db)
		return
	}
	if _, err := globals.ExecDb(db, `CREATE TABLE IF NOT EXISTS quota_gift (`+columns+`,
		  INDEX idx_quota_gift_time (created_at)
		)`); err != nil {
		fmt.Println(err)
	}
	addNoteColumn(db)
}

// addNoteColumn: why the owner gave the points (manual gifts, 19.83).
func addNoteColumn(db *sql.DB) {
	if _, err := globals.ExecDb(db, `ALTER TABLE quota_gift ADD COLUMN note VARCHAR(255) NOT NULL DEFAULT ''`); err != nil &&
		!strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
		fmt.Println(err)
	}
}

// Record notes points given away; it never fails what gave them.
func Record(db *sql.DB, userID int64, kind string, points float64) {
	if db == nil || points <= 0 {
		return
	}
	if _, err := globals.ExecDb(db, `INSERT INTO quota_gift (user_id, kind, points, created_at) VALUES (?, ?, ?, ?)`,
		userID, kind, points, time.Now().Format(timeLayout)); err != nil {
		globals.Warn(fmt.Sprintf("[gift] cannot record %g points (%s) for user %d: %s", points, kind, userID, err.Error()))
	}
}

// ReturnTx records points taken back that a gift had counted (unused
// monthly-card points at the end of a period): stored as negative points,
// they lower the report's deduction (19.71).
func ReturnTx(tx *sql.Tx, userID int64, kind string, points float64) error {
	if points <= 0 {
		return nil
	}
	_, err := tx.Exec(globals.PreflightSql(`INSERT INTO quota_gift (user_id, kind, points, created_at) VALUES (?, ?, ?, ?)`),
		userID, kind, -points, time.Now().Format(timeLayout))
	return err
}

// RecordTx is Record inside a transaction (the points and the record go
// together).
func RecordTx(tx *sql.Tx, userID int64, kind string, points float64) error {
	if points <= 0 {
		return nil
	}
	_, err := tx.Exec(globals.PreflightSql(`INSERT INTO quota_gift (user_id, kind, points, created_at) VALUES (?, ?, ?, ?)`),
		userID, kind, points, time.Now().Format(timeLayout))
	return err
}

// ManualGift is points the site owner gave by hand and recorded on the
// margin page (19.83): only a record for the report, the balance is not
// touched (the points were given in the user admin).
type ManualGift struct {
	ID       int64   `json:"id"`
	UserID   int64   `json:"user_id"`
	Username string  `json:"username"`
	Points   float64 `json:"points"`
	Note     string  `json:"note"`
	Date     string  `json:"date"`
}

const (
	manualMaxPoints = 10000000
	manualMaxDays   = 366 // how far back a gift can be recorded
	manualNoteRunes = 100
)

// RecordManual stores one manual gift: user is a user name or an id, day
// is "2006-01-02" ("" for now; not in the future, at most a year ago).
func RecordManual(db *sql.DB, user string, points float64, day, note string, now time.Time) (*ManualGift, error) {
	user = strings.TrimSpace(user)
	if user == "" {
		return nil, errors.New("请填写用户名或用户 ID")
	}
	if points <= 0 || points > manualMaxPoints {
		return nil, fmt.Errorf("点数要在 0 到 %d 之间", manualMaxPoints)
	}
	var g ManualGift
	err := globals.QueryRowDb(db, `SELECT id, username FROM auth WHERE username = ?`, user).Scan(&g.UserID, &g.Username)
	if err != nil {
		var id int64
		if _, scanErr := fmt.Sscanf(user, "%d", &id); scanErr != nil || fmt.Sprint(id) != user ||
			globals.QueryRowDb(db, `SELECT id, username FROM auth WHERE id = ?`, id).Scan(&g.UserID, &g.Username) != nil {
			return nil, fmt.Errorf("找不到用户“%s”", user)
		}
	}
	at := now
	if day = strings.TrimSpace(day); day != "" && day != now.Format("2006-01-02") {
		parsed, err := time.ParseInLocation("2006-01-02", day, now.Location())
		if err != nil {
			return nil, errors.New("日期格式应为 2026-11-22")
		}
		if parsed.After(now) {
			return nil, errors.New("日期不能晚于今天")
		}
		if parsed.Before(now.AddDate(0, 0, -manualMaxDays)) {
			return nil, errors.New("只能补记一年以内的赠送")
		}
		at = parsed.Add(12 * time.Hour)
	}
	note = strings.TrimSpace(note)
	if r := []rune(note); len(r) > manualNoteRunes {
		note = string(r[:manualNoteRunes])
	}
	res, err := globals.ExecDb(db, `INSERT INTO quota_gift (user_id, kind, points, created_at, note) VALUES (?, ?, ?, ?, ?)`,
		g.UserID, Manual, points, at.Format(timeLayout), note)
	if err != nil {
		return nil, err
	}
	g.ID, _ = res.LastInsertId()
	g.Points, g.Note, g.Date = points, note, at.Format("2006-01-02")
	return &g, nil
}

// ListManual lists the manual gifts given since from ("2006-01-02 15:04:05"),
// newest first.
func ListManual(db *sql.DB, from string, to ...string) ([]ManualGift, error) {
	end := "9999-12-31 23:59:59"
	if len(to) > 0 && to[0] != "" {
		end = to[0] // 19.95: a calendar month
	}
	rows, err := globals.QueryDb(db, `SELECT g.id, g.user_id, COALESCE(a.username, ''), g.points, COALESCE(g.note, ''), g.created_at
		FROM quota_gift g LEFT JOIN auth a ON a.id = g.user_id
		WHERE g.kind = ? AND g.created_at >= ? AND g.created_at < ? ORDER BY g.created_at DESC, g.id DESC`, Manual, from, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []ManualGift{}
	for rows.Next() {
		var g ManualGift
		var at string
		if rows.Scan(&g.ID, &g.UserID, &g.Username, &g.Points, &g.Note, &at) == nil {
			if len(at) >= 10 {
				g.Date = at[:10]
			}
			list = append(list, g)
		}
	}
	return list, nil
}

// DeleteManual removes a manual gift recorded by mistake (other kinds are
// written by the site and cannot be removed this way).
func DeleteManual(db *sql.DB, id int64) error {
	res, err := globals.ExecDb(db, `DELETE FROM quota_gift WHERE id = ? AND kind = ?`, id, Manual)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("找不到这条记录")
	}
	return nil
}
