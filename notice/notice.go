// Package notice sends the reminder emails (19.61, decided by the site
// owner): only to accounts that topped up at least once,
//
//   - low balance: once when the balance drops from 10 points or more to
//     under 10 (about ¥1), not again until it is back at 10 or more;
//   - monthly card: 3 days before the card ends.
//
// Each can be turned off on the account page, and every email has a link
// that turns that kind off. Emails go out between 9:00 and 21:00 Beijing
// time; what comes up at night waits until the morning.
package notice

import (
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

const (
	LowBalancePoints = 10 // the line, in points (10 points = ¥1)
	ExpiryDays       = 3  // days before a monthly card ends
	maxPerRound      = 50 // emails per round at most
)

const (
	KindLow    = "low"
	KindExpiry = "expiry"
)

var beijing = time.FixedZone("CST", 8*3600)

func now() time.Time { return time.Now() }

func stamp(t time.Time) string { return t.Format("2006-01-02 15:04:05") }

// CreateTable is called at startup.
func CreateTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS user_notice (
		  user_id INT PRIMARY KEY,
		  low_armed BOOLEAN NOT NULL DEFAULT FALSE,
		  low_off BOOLEAN NOT NULL DEFAULT FALSE,
		  expiry_off BOOLEAN NOT NULL DEFAULT FALSE,
		  expiry_sent VARCHAR(32) NOT NULL DEFAULT '',
		  updated_at DATETIME
		)`); err != nil {
		fmt.Println(err)
	}
}

// Settings is what the account page shows.
type Settings struct {
	Low    bool `json:"low"`    // low-balance emails on
	Expiry bool `json:"expiry"` // monthly-card emails on
}

func GetSettings(db *sql.DB, userID int64) Settings {
	var lowOff, expiryOff sql.NullBool
	_ = globals.QueryRowDb(db, `SELECT low_off, expiry_off FROM user_notice WHERE user_id = ?`, userID).Scan(&lowOff, &expiryOff)
	return Settings{Low: !lowOff.Bool, Expiry: !expiryOff.Bool}
}

func ensureRow(db *sql.DB, userID int64) {
	var n int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM user_notice WHERE user_id = ?`, userID).Scan(&n); err == nil && n > 0 {
		return
	}
	_, _ = globals.ExecDb(db, `INSERT INTO user_notice (user_id, low_armed, low_off, expiry_off, expiry_sent, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		userID, false, false, false, "", stamp(now()))
}

func SaveSettings(db *sql.DB, userID int64, s Settings) error {
	if userID <= 0 {
		return fmt.Errorf("user not found")
	}
	ensureRow(db, userID)
	_, err := globals.ExecDb(db, `UPDATE user_notice SET low_off = ?, expiry_off = ?, updated_at = ? WHERE user_id = ?`,
		!s.Low, !s.Expiry, stamp(now()), userID)
	return err
}

func setOff(db *sql.DB, userID int64, kind string) error {
	s := GetSettings(db, userID)
	switch kind {
	case KindLow:
		s.Low = false
	case KindExpiry:
		s.Expiry = false
	default:
		return fmt.Errorf("unknown kind")
	}
	return SaveSettings(db, userID, s)
}

// sign: the unsubscribe link carries it, so it works without logging in
// and nobody can turn off someone else's emails.
func sign(userID int64, kind string) string {
	mac := hmac.New(sha256.New, []byte("coai-notice:"+viper.GetString("secret")))
	mac.Write([]byte(fmt.Sprintf("%d:%s", userID, kind)))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

func validSign(userID int64, kind, s string) bool {
	return hmac.Equal([]byte(sign(userID, kind)), []byte(s))
}

// apiBase: the address of the site's API for the link in the emails.
func apiBase() string {
	if channel.SystemInstance != nil {
		if b := channel.SystemInstance.GetBackend(); strings.HasPrefix(b, "http") {
			return b
		}
	}
	if b := strings.TrimSuffix(strings.TrimSpace(viper.GetString("payment.notifybase")), "/"); strings.HasPrefix(b, "http") {
		if viper.GetBool("serve_static") {
			return b + "/api"
		}
		return b
	}
	return ""
}

func unsubscribeLink(userID int64, kind string) string {
	base := apiBase()
	if base == "" {
		return ""
	}
	q := url.Values{"u": {strconv.FormatInt(userID, 10)}, "k": {kind}, "s": {sign(userID, kind)}}
	return base + "/notice/unsubscribe?" + q.Encode()
}

func siteBase() string {
	b := apiBase()
	return strings.TrimSuffix(b, "/api")
}

// mailable: a real address (not a placeholder or a deleted account).
func mailable(email string) bool {
	email = strings.TrimSpace(email)
	return strings.Contains(email, "@") && !strings.HasSuffix(email, "@example.com") && !strings.HasSuffix(email, "@deleted.invalid")
}

type mailer func(to, subject, html, text string) error

func systemMailer() mailer {
	sys := channel.SystemInstance
	if sys == nil || !sys.IsMailValid() {
		return nil
	}
	return func(to, subject, htmlBody, text string) error {
		return sys.GetMail().SendMailWithText(to, subject, htmlBody, text, sys.GetAppName())
	}
}

func appName() string {
	if channel.SystemInstance != nil {
		return channel.SystemInstance.GetAppName()
	}
	return "CoAI"
}

func render(lines []string, link string) (string, string) {
	text := strings.Join(lines, "\n")
	var b strings.Builder
	b.WriteString(`<div style="font-family:sans-serif;font-size:14px;line-height:1.7;color:#222">`)
	for _, line := range lines {
		if line == "" {
			b.WriteString("<br>")
			continue
		}
		b.WriteString("<p style=\"margin:0\">" + html.EscapeString(line) + "</p>")
	}
	if link != "" {
		text += "\n\n不想再收到这类提醒：" + link + "\n（也可以在网站“账户”页里关掉）"
		b.WriteString(`<p style="margin-top:20px;font-size:12px;color:#888">不想再收到这类提醒？<a href="` + html.EscapeString(link) + `" style="color:#888">点这里退订</a>，也可以在网站“账户”页里关掉。</p>`)
	} else {
		text += "\n\n不想再收到这类提醒，可以在网站“账户”页里关掉。"
		b.WriteString(`<p style="margin-top:20px;font-size:12px;color:#888">不想再收到这类提醒，可以在网站“账户”页里关掉。</p>`)
	}
	b.WriteString("</div>")
	return b.String(), text
}

func daytime(t time.Time) bool {
	h := t.In(beijing).Hour()
	return h >= 9 && h < 21
}

// Run checks every 10 minutes.
func Run(db *sql.DB) {
	if db == nil {
		return
	}
	time.Sleep(2 * time.Minute)
	for {
		round(db, now(), systemMailer())
		time.Sleep(10 * time.Minute)
	}
}

func round(db *sql.DB, at time.Time, send mailer) {
	sent := 0
	sent += checkLowBalance(db, at, send, maxPerRound)
	checkExpiry(db, at, send, maxPerRound-sent)
}

type lowRow struct {
	userID  int64
	email   string
	balance float64
	armed   bool
	off     bool
	hasRow  bool
}

// checkLowBalance arms accounts at 10 points or more and emails armed ones
// that fell under 10. The first time an account is seen it is only armed
// (when at 10 or more), so turning this on emails nobody.
func checkLowBalance(db *sql.DB, at time.Time, send mailer, limit int) int {
	rows, err := globals.QueryDb(db, `
		SELECT a.id, COALESCE(a.email, ''), COALESCE(q.quota, 0), n.user_id, COALESCE(n.low_armed, FALSE), COALESCE(n.low_off, FALSE)
		FROM auth a
		JOIN quota q ON q.user_id = a.id
		LEFT JOIN user_notice n ON n.user_id = a.id
		WHERE a.is_banned = FALSE AND a.id IN (SELECT user_id FROM payment_order WHERE state = 'paid')`)
	if err != nil {
		return 0
	}
	var list []lowRow
	for rows.Next() {
		var r lowRow
		var noticeID sql.NullInt64
		if err := rows.Scan(&r.userID, &r.email, &r.balance, &noticeID, &r.armed, &r.off); err != nil {
			continue
		}
		r.hasRow = noticeID.Valid
		// points held by a running answer are still the user's (19.71: an
		// answer holding most of the balance set off a false reminder, and
		// the next one re-armed it)
		r.balance += float64(auth.FrozenQuota(r.userID))
		list = append(list, r)
	}
	rows.Close()

	sent := 0
	for _, r := range list {
		switch {
		case r.balance >= LowBalancePoints:
			if !r.hasRow || !r.armed {
				ensureRow(db, r.userID)
				_, _ = globals.ExecDb(db, `UPDATE user_notice SET low_armed = ?, updated_at = ? WHERE user_id = ?`, true, stamp(at), r.userID)
			}
		case r.armed:
			if r.off || !mailable(r.email) {
				_, _ = globals.ExecDb(db, `UPDATE user_notice SET low_armed = ?, updated_at = ? WHERE user_id = ?`, false, stamp(at), r.userID)
				continue
			}
			if send == nil || !daytime(at) || sent >= limit {
				continue // later
			}
			lines := []string{
				"你好，",
				"",
				fmt.Sprintf("你在 %s 的余额只剩 %.2f 点（约 ¥%.2f），快用完了。", appName(), r.balance, r.balance/10),
				"余额不够时，新的提问会提示充值，API Key 的请求会被拒绝。",
				"",
			}
			if base := siteBase(); base != "" {
				lines = append(lines, "充值："+base+"/wallet")
			}
			lines = append(lines, "", "这封邮件只发一次，下次充值后余额再降到 10 点以下才会再提醒。")
			htmlBody, text := render(lines, unsubscribeLink(r.userID, KindLow))
			if err := send(r.email, fmt.Sprintf("【%s】余额快用完了（剩 %.2f 点）", appName(), r.balance), htmlBody, text); err != nil {
				globals.Warn(fmt.Sprintf("[notice] cannot email user %d: %s", r.userID, err.Error()))
				continue
			}
			sent++
			_, _ = globals.ExecDb(db, `UPDATE user_notice SET low_armed = ?, updated_at = ? WHERE user_id = ?`, false, stamp(at), r.userID)
			globals.Info(fmt.Sprintf("[notice] low balance email to user %d (%.2f points)", r.userID, r.balance))
		}
	}
	return sent
}

// checkExpiry emails accounts whose monthly card ends within 3 days, once
// per end date (an extended card is reminded again before its new end).
func checkExpiry(db *sql.DB, at time.Time, send mailer, limit int) int {
	if send == nil || limit <= 0 || !daytime(at) {
		return 0
	}
	rows, err := globals.QueryDb(db, `
		SELECT p.user_id, COALESCE(a.email, ''), p.plan_name, p.points, p.used_start, p.expires_at, COALESCE(q.used, 0),
			COALESCE(n.expiry_off, FALSE), COALESCE(n.expiry_sent, '')
		FROM user_plan p
		JOIN auth a ON a.id = p.user_id
		LEFT JOIN quota q ON q.user_id = p.user_id
		LEFT JOIN user_notice n ON n.user_id = p.user_id
		WHERE p.settled = ? AND a.is_banned = FALSE AND p.expires_at > ? AND p.expires_at <= ?`,
		false, stamp(at), stamp(at.Add(ExpiryDays*24*time.Hour)))
	if err != nil {
		return 0
	}
	type expiryRow struct {
		userID              int64
		email, name         string
		points, start, used float64
		expires             string
		off                 bool
		sentFor             string
	}
	var list []expiryRow
	for rows.Next() {
		var r expiryRow
		var expires sql.NullString
		if err := rows.Scan(&r.userID, &r.email, &r.name, &r.points, &r.start, &expires, &r.used, &r.off, &r.sentFor); err != nil {
			continue
		}
		r.expires = normalTime(expires.String)
		list = append(list, r)
	}
	rows.Close()

	sent := 0
	for _, r := range list {
		if r.off || r.sentFor == r.expires || !mailable(r.email) || sent >= limit {
			continue
		}
		remaining := r.points - (r.used - r.start)
		if remaining < 0 {
			remaining = 0
		}
		ends := r.expires
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", r.expires, time.Local); err == nil {
			ends = t.In(beijing).Format("1 月 2 日 15:04")
		}
		lines := []string{
			"你好，",
			"",
			fmt.Sprintf("你在 %s 的点卡「%s」将在 %s（北京时间）到期。", appName(), r.name, ends),
		}
		if remaining > 0.005 {
			lines = append(lines, fmt.Sprintf("这张点卡还有 %.2f 点没用完，到期后会收回（充值买的点数不受影响）。", remaining))
		}
		lines = append(lines, "到期前续费，新的点数会加上，到期时间往后延。")
		if base := siteBase(); base != "" {
			lines = append(lines, "", "续费："+base+"/wallet")
		}
		htmlBody, text := render(lines, unsubscribeLink(r.userID, KindExpiry))
		if err := send(r.email, fmt.Sprintf("【%s】点卡「%s」3 天内到期", appName(), r.name), htmlBody, text); err != nil {
			globals.Warn(fmt.Sprintf("[notice] cannot email user %d: %s", r.userID, err.Error()))
			continue
		}
		sent++
		ensureRow(db, r.userID)
		_, _ = globals.ExecDb(db, `UPDATE user_notice SET expiry_sent = ?, updated_at = ? WHERE user_id = ?`, r.expires, stamp(at), r.userID)
		globals.Info(fmt.Sprintf("[notice] card expiry email to user %d (ends %s)", r.userID, r.expires))
	}
	return sent
}

// normalTime: DATETIME values read from MySQL or SQLite as "2006-01-02 15:04:05".
func normalTime(s string) string {
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006-01-02T15:04:05Z"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.Format("2006-01-02 15:04:05")
		}
	}
	return s
}
