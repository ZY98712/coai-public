package risk

import (
	"chat/globals"
	"database/sql"
)

// AlertView is one alert as the admin panel shows it.
type AlertView struct {
	Id        int64  `json:"id"`
	Kind      string `json:"kind"`
	KindName  string `json:"kind_name"`
	UserId    int64  `json:"user_id"`
	Username  string `json:"username"`
	Banned    bool   `json:"banned"`
	Detail    string `json:"detail"`
	Seen      bool   `json:"seen"`
	CreatedAt string `json:"created_at"`
}

// ListAlerts returns a page of alerts, newest first (unseen only when
// asked), and how many there are.
func ListAlerts(db *sql.DB, page, size int, unseenOnly bool) ([]AlertView, int, error) {
	where := ""
	if unseenOnly {
		where = "WHERE r.seen = FALSE"
	}
	var total int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM risk_alert r `+where).Scan(&total); err != nil {
		return []AlertView{}, 0, err
	}
	rows, err := globals.QueryDb(db, `
		SELECT r.id, r.kind, r.user_id, COALESCE(a.username, ''), COALESCE(a.is_banned, FALSE), r.detail, r.seen, r.created_at
		FROM risk_alert r LEFT JOIN auth a ON a.id = r.user_id `+where+`
		ORDER BY r.id DESC LIMIT ? OFFSET ?`, size, page*size)
	if err != nil {
		return []AlertView{}, total, err
	}
	defer rows.Close()
	list := make([]AlertView, 0)
	for rows.Next() {
		var v AlertView
		var banned, seen sql.NullBool
		var created sql.NullString
		if err := rows.Scan(&v.Id, &v.Kind, &v.UserId, &v.Username, &banned, &v.Detail, &seen, &created); err != nil {
			continue
		}
		v.KindName = KindName(v.Kind)
		v.Banned = banned.Valid && banned.Bool
		v.Seen = seen.Valid && seen.Bool
		v.CreatedAt = created.String
		list = append(list, v)
	}
	return list, total, nil
}

// UnseenCount is the number on the admin panel's red dot.
func UnseenCount(db *sql.DB) int {
	var n int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM risk_alert WHERE seen = FALSE`).Scan(&n); err != nil {
		return 0
	}
	return n
}

// MarkSeen marks one alert (id > 0) or all of them as seen.
func MarkSeen(db *sql.DB, id int64) error {
	if id > 0 {
		_, err := globals.ExecDb(db, `UPDATE risk_alert SET seen = TRUE WHERE id = ?`, id)
		return err
	}
	_, err := globals.ExecDb(db, `UPDATE risk_alert SET seen = TRUE WHERE seen = FALSE`)
	return err
}
