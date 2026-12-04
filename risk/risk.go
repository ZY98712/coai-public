// Package risk watches for accounts that look abused or abusive and tells
// the site owner (19.57): a red dot and a list in the admin panel, and an
// email to the root account. It also suspends an account whose messages
// keep being stopped by the content check.
//
// The numbers are in the "risk" section of config.yaml, editable in the
// admin panel (风控):
//
//	registergiftperip  accounts per address per 24 hours that get the sign-up gift (3)
//	spendalertpoints   points spent by one account in an hour that raise an alert (300)
//	keyipalert         addresses one key is used from in an hour that raise an alert (10)
//	suspendblocks      stopped messages in 24 hours that suspend an account (5)
//	alertmail          also email the root account ("true" by default)
//	jailbreakcheck     stop API requests with a jailbreak prompt ("true", 19.97)
//	jailbreakstrikes   jailbreaks and safeguard refusals in 24 hours that
//	                   suspend an account (3, 19.97)
//	jailbreakwords     more words that stop an API request (the owner's own)
package risk

import (
	"chat/auth"
	"chat/channel"
	"chat/connection"
	"chat/globals"
	"chat/utils"
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/spf13/viper"
)

// Alert kinds.
const (
	KindSpend     = "spend"     // spent a lot in an hour
	KindKeyIPs    = "key_ips"   // one key used from many addresses
	KindSuspended = "suspended" // suspended by the content check
	KindPayFail   = "pay_fail"  // several failed orders in a row
	KindRefunds   = "refunds"   // several refunds in 30 days
	KindKeyBurst  = "key_burst" // one key sent very many requests in an hour (19.98)
)

// Config is the "risk" section of config.yaml.
type Config struct {
	RegisterGiftPerIP int     `json:"register_gift_per_ip" mapstructure:"registergiftperip"`
	SpendAlertPoints  float64 `json:"spend_alert_points" mapstructure:"spendalertpoints"`
	KeyIPAlert        int     `json:"key_ip_alert" mapstructure:"keyipalert"`
	SuspendBlocks     int     `json:"suspend_blocks" mapstructure:"suspendblocks"`
	AlertMail         *bool   `json:"alert_mail" mapstructure:"alertmail"`
	// more mailbox domains that cannot register (besides the built-in list
	// of throwaway mailbox services)
	BlockedEmailDomains []string `json:"blocked_email_domains" mapstructure:"blockedemaildomains"`
	// anti-jailbreak on API requests (19.97, "严格一点，防破甲")
	JailbreakCheck   *bool    `json:"jailbreak_check" mapstructure:"jailbreakcheck"`
	JailbreakStrikes int      `json:"jailbreak_strikes" mapstructure:"jailbreakstrikes"`
	JailbreakWords   []string `json:"jailbreak_words" mapstructure:"jailbreakwords"`
	// requests one key may send in an hour before an alert (500, 19.98):
	// bulk generation, possibly to train other models (against the
	// providers' terms)
	KeyRequestAlert int `json:"key_request_alert" mapstructure:"keyrequestalert"`
	// distillation watch (19.100): requests with a distillation marker in a
	// day (30), single-turn requests with one system prompt in an hour (200)
	DistillAlert  int `json:"distill_alert" mapstructure:"distillalert"`
	TemplateAlert int `json:"template_alert" mapstructure:"templatealert"`
}

// JailbreakOn: API requests are checked for jailbreak prompts (on by
// default).
func (c Config) JailbreakOn() bool { return c.JailbreakCheck == nil || *c.JailbreakCheck }

// Current returns the settings with the defaults filled in.
func Current() Config {
	var c Config
	_ = viper.UnmarshalKey("risk", &c)
	if c.RegisterGiftPerIP <= 0 {
		c.RegisterGiftPerIP = 3
	}
	if c.SpendAlertPoints <= 0 {
		c.SpendAlertPoints = 300
	}
	if c.KeyIPAlert <= 0 {
		c.KeyIPAlert = 10
	}
	if c.SuspendBlocks <= 0 {
		c.SuspendBlocks = 5
	}
	if c.AlertMail == nil {
		on := true
		c.AlertMail = &on
	}
	if c.BlockedEmailDomains == nil {
		c.BlockedEmailDomains = []string{}
	}
	if c.JailbreakCheck == nil {
		on := true
		c.JailbreakCheck = &on
	}
	if c.JailbreakStrikes <= 0 {
		c.JailbreakStrikes = 3
	}
	if c.JailbreakWords == nil {
		c.JailbreakWords = []string{}
	}
	if c.KeyRequestAlert <= 0 {
		c.KeyRequestAlert = 500
	}
	if c.DistillAlert <= 0 {
		c.DistillAlert = 30
	}
	if c.TemplateAlert <= 0 {
		c.TemplateAlert = 200
	}
	return c
}

// Save stores the settings in config.yaml.
func Save(c Config) error {
	if c.KeyRequestAlert <= 0 {
		c.KeyRequestAlert = 500
	}
	if c.DistillAlert <= 0 {
		c.DistillAlert = 30
	}
	if c.TemplateAlert <= 0 {
		c.TemplateAlert = 200
	}
	if c.RegisterGiftPerIP < 1 || c.SpendAlertPoints < 1 || c.KeyIPAlert < 2 || c.SuspendBlocks < 1 || c.JailbreakStrikes < 1 {
		return fmt.Errorf("每项都要大于 0（同一把 Key 的 IP 数至少 2）")
	}
	mail := true
	if c.AlertMail != nil {
		mail = *c.AlertMail
	}
	jailbreak := true
	if c.JailbreakCheck != nil {
		jailbreak = *c.JailbreakCheck
	}
	// stored as a map, so the values can be read back by key at once
	return utils.SaveConfig("risk", map[string]interface{}{
		"registergiftperip":   c.RegisterGiftPerIP,
		"spendalertpoints":    c.SpendAlertPoints,
		"keyipalert":          c.KeyIPAlert,
		"suspendblocks":       c.SuspendBlocks,
		"alertmail":           mail,
		"blockedemaildomains": cleanDomains(c.BlockedEmailDomains),
		"jailbreakcheck":      jailbreak,
		"jailbreakstrikes":    c.JailbreakStrikes,
		"jailbreakwords":      cleanWords(c.JailbreakWords),
		"keyrequestalert":     c.KeyRequestAlert,
		"distillalert":        c.DistillAlert,
		"templatealert":       c.TemplateAlert,
	})
}

// cleanWords trims the owner's jailbreak words, drops empty ones, repeats
// and ones of a single character (they would stop almost everything).
func cleanWords(list []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, w := range list {
		w = strings.TrimSpace(w)
		key := strings.ToLower(w)
		if len([]rune(w)) < 2 || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, w)
	}
	return out
}

func cleanDomains(list []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, d := range list {
		d = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(d), "@")))
		if d == "" || seen[d] || !strings.Contains(d, ".") {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

// CreateTables creates the alert table (called at startup).
func CreateTables(db *sql.DB) {
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS risk_alert (
		  id INT PRIMARY KEY AUTO_INCREMENT,
		  kind VARCHAR(16) NOT NULL,
		  user_id INT NOT NULL,
		  detail VARCHAR(500) NOT NULL,
		  seen BOOLEAN NOT NULL DEFAULT FALSE,
		  created_at DATETIME NOT NULL
		)`); err != nil {
		fmt.Println(err)
	}
	_, _ = globals.ExecDb(db, `CREATE INDEX idx_risk_alert_user ON risk_alert (user_id, kind, created_at)`)
}

func now() string { return time.Now().Format("2006-01-02 15:04:05") }

// Alert records an alert (at most one of a kind per account in 6 hours) and
// emails the root account when that is on.
func Alert(db *sql.DB, kind string, userID int64, detail string) {
	if db == nil {
		return
	}
	// a suspension is always recorded (it happens once per lift, and the
	// next count starts from it)
	if kind != KindSuspended {
		since := time.Now().Add(-6 * time.Hour).Format("2006-01-02 15:04:05")
		var recent int
		if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM risk_alert WHERE user_id = ? AND kind = ? AND created_at > ?`,
			userID, kind, since).Scan(&recent); err == nil && recent > 0 {
			return
		}
	}
	if _, err := globals.ExecDb(db, `INSERT INTO risk_alert (kind, user_id, detail, seen, created_at) VALUES (?, ?, ?, ?, ?)`,
		kind, userID, utils.Extract(detail, 480, "..."), false, now()); err != nil {
		globals.Warn(fmt.Sprintf("[risk] cannot record an alert: %s", err.Error()))
		return
	}
	username := usernameOf(db, userID)
	globals.Warn(fmt.Sprintf("[risk] %s: user %d (%s): %s", kind, userID, username, detail))
	if *Current().AlertMail {
		go mailRoot(db, kind, username, detail)
	}
}

func usernameOf(db *sql.DB, userID int64) string {
	var name string
	_ = globals.QueryRowDb(db, `SELECT username FROM auth WHERE id = ?`, userID).Scan(&name)
	return name
}

var kindNames = map[string]string{
	KindSpend:     "短时间消耗异常",
	KindKeyIPs:    "API Key 在很多地方同时使用",
	KindSuspended: "账号已被自动暂停",
	KindPayFail:   "多次下单失败",
	KindRefunds:   "频繁退款",
	KindKeyBurst:  "API Key 请求量异常",
}

// KindName is the Chinese name of an alert kind.
func KindName(kind string) string {
	if n, ok := kindNames[kind]; ok {
		return n
	}
	return kind
}

func mailRoot(db *sql.DB, kind, username, detail string) {
	sys := channel.SystemInstance
	if sys == nil || !sys.IsMailValid() {
		return
	}
	var email sql.NullString
	if err := globals.QueryRowDb(db, `SELECT email FROM auth WHERE username = 'root'`).Scan(&email); err != nil ||
		!strings.Contains(email.String, "@") || strings.HasSuffix(email.String, "@example.com") {
		return
	}
	name := sys.GetAppName()
	label := "风控"
	if username == "系统" {
		label = "提醒"
	}
	subject := fmt.Sprintf("【%s %s】%s：%s", name, label, KindName(kind), username)
	text := fmt.Sprintf("账号：%s\n类型：%s\n详情：%s\n时间：%s\n\n请到后台“风控”页查看和处理。", username, KindName(kind), detail, now())
	html := "<pre style=\"font-family:sans-serif;white-space:pre-wrap\">" + strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text) + "</pre>"
	if err := sys.GetMail().SendMailWithText(email.String, subject, html, text, name); err != nil {
		globals.Warn(fmt.Sprintf("[risk] cannot email the alert: %s", err.Error()))
	}
}

// TrackKeyIP counts the addresses a key is used from in the current hour
// and raises an alert once it passes the setting. key names the key
// ("main" for the account key, or the sub-key id).
func TrackKeyIP(db *sql.DB, cache *redis.Client, userID int64, key, ip string) {
	if cache == nil || ip == "" {
		return
	}
	ctx := context.Background()
	set := fmt.Sprintf("nio:key-ips:%d:%s:%s", userID, key, time.Now().Format("2006010215"))
	if added, err := cache.SAdd(ctx, set, ip).Result(); err != nil || added == 0 {
		return
	}
	cache.Expire(ctx, set, 2*time.Hour)
	count, err := cache.SCard(ctx, set).Result()
	if err != nil || count <= int64(Current().KeyIPAlert) {
		return
	}
	if ok, _ := cache.SetNX(ctx, fmt.Sprintf("nio:key-ips-alerted:%d:%s", userID, key), 1, 6*time.Hour).Result(); !ok {
		return
	}
	name := "主 API Key"
	if key != "main" {
		name = "子 Key #" + key
	}
	Alert(db, KindKeyIPs, userID, fmt.Sprintf("%s 一小时内在 %d 个不同的 IP 上使用，可能泄露或被转卖", name, count))
}

// TrackKeyRequests counts the requests of a key in the current hour and
// raises an alert (once in 6 hours) when they pass KeyRequestAlert (19.98):
// someone generating in bulk, possibly to train other models, which the
// providers' terms forbid. Only an alert; nothing is stopped.
func TrackKeyRequests(db *sql.DB, cache *redis.Client, userID int64, key string) {
	if cache == nil || userID <= 0 {
		return
	}
	ctx := context.Background()
	counter := fmt.Sprintf("nio:key-requests:%d:%s:%s", userID, key, time.Now().Format("2006010215"))
	count, err := cache.Incr(ctx, counter).Result()
	if err != nil {
		return
	}
	if count == 1 {
		cache.Expire(ctx, counter, 2*time.Hour)
	}
	limit := int64(Current().KeyRequestAlert)
	if count != limit+1 {
		return
	}
	if ok, _ := cache.SetNX(ctx, fmt.Sprintf("nio:key-requests-alerted:%d:%s", userID, key), 1, 6*time.Hour).Result(); !ok {
		return
	}
	name := "主 API Key"
	if key != "main" {
		name = "子 Key #" + key
	}
	Alert(db, KindKeyBurst, userID, fmt.Sprintf("%s 一小时内发了超过 %d 次请求，可能在批量生成数据（例如拿去训练别的模型，违反服务商条款）。只提醒，没有限制；可在“用户管理 → 用量”里看看在做什么", name, limit))
}

// PaymentFailed counts failed orders of an account (10 minutes) and raises
// an alert at the third.
func PaymentFailed(db *sql.DB, cache *redis.Client, userID int64, reason string) {
	if cache == nil || userID <= 0 {
		return
	}
	ctx := context.Background()
	key := fmt.Sprintf("nio:pay-fail:%d", userID)
	n, err := cache.Incr(ctx, key).Result()
	if err != nil {
		return
	}
	if n == 1 {
		cache.Expire(ctx, key, 10*time.Minute)
	}
	if n == 3 {
		Alert(db, KindPayFail, userID, fmt.Sprintf("10 分钟内 3 次下单失败，最近一次：%s", reason))
	}
}

// Refunded raises an alert when an account was refunded twice or more in
// 30 days.
func Refunded(db *sql.DB, userID int64) {
	since := time.Now().AddDate(0, 0, -30).Format("2006-01-02 15:04:05")
	var n int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM payment_order WHERE user_id = ? AND state = 'refunded' AND refunded_at > ?`,
		userID, since).Scan(&n); err == nil && n >= 2 {
		Alert(db, KindRefunds, userID, fmt.Sprintf("30 天内退款 %d 次", n))
	}
}

// StoppedMessage is called after the content check stopped a message:
// SuspendBlocks stopped messages in 24 hours suspend the account (it can
// no longer log in or use its keys; its points stay; the admin can lift
// it, and the count then starts again).
func StoppedMessage(db *sql.DB, userID int64) {
	if db == nil || userID <= 0 {
		return
	}
	// the last 24 hours, or since the last suspension when the admin lifted
	// it within them (the account starts again from 0)
	since := time.Now().Add(-24 * time.Hour).Format("2006-01-02 15:04:05")
	var last sql.NullString
	if err := globals.QueryRowDb(db, `SELECT MAX(created_at) FROM risk_alert WHERE user_id = ? AND kind = ?`, userID, KindSuspended).Scan(&last); err == nil &&
		last.Valid && last.String > since {
		since = last.String
	}
	var n, strikes int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*), COALESCE(SUM(CASE WHEN categories LIKE 'jailbreak%' OR categories LIKE 'refusal:%' THEN 1 ELSE 0 END), 0)
		FROM moderation_log WHERE user_id = ? AND created_at > ?`, userID, since).Scan(&n, &strikes); err != nil {
		return
	}
	conf := Current()
	// jailbreak prompts and safeguard refusals are counted on their own, with
	// a stricter limit (19.97)
	jailbreak := strikes >= conf.JailbreakStrikes
	if n < conf.SuspendBlocks && !jailbreak {
		return
	}
	var admin, banned sql.NullBool
	var username string
	if err := globals.QueryRowDb(db, `SELECT username, is_admin, is_banned FROM auth WHERE id = ?`, userID).Scan(&username, &admin, &banned); err != nil ||
		(admin.Valid && admin.Bool) || (banned.Valid && banned.Bool) {
		return
	}
	if _, err := globals.ExecDb(db, `UPDATE auth SET is_banned = TRUE WHERE id = ?`, userID); err != nil {
		return
	}
	auth.ForgetUser(connection.Cache, username)
	if jailbreak {
		Alert(db, KindSuspended, userID, fmt.Sprintf("24 小时内 %d 次 API 请求是破甲 / 越狱提示词或被模型安全检查拒绝，已自动暂停（点数保留）。可在“用户管理 → 用量”里看被拦的内容，核实后解封或继续封禁", strikes))
		return
	}
	Alert(db, KindSuspended, userID, fmt.Sprintf("24 小时内 %d 条消息被内容检查拦下，已自动暂停（点数保留）。核实后可在“用户管理”里解封或继续封禁", n))
}

// RunSpendWatch looks every 10 minutes for accounts that spent more than
// SpendAlertPoints in the last hour.
func RunSpendWatch(db *sql.DB) {
	if db == nil {
		return
	}
	time.Sleep(time.Minute)
	for i := 0; ; i++ {
		checkSpend(db, time.Now())
		if i%36 == 0 { // every 6 hours
			cleanOld(db, time.Now())
		}
		time.Sleep(10 * time.Minute)
	}
}

// keepDays: stopped messages and alerts are kept 180 days (privacy policy).
const keepDays = 180

func cleanOld(db *sql.DB, at time.Time) {
	cutoff := at.AddDate(0, 0, -keepDays).Format("2006-01-02 15:04:05")
	for _, table := range []string{"moderation_log", "risk_alert"} {
		if _, err := globals.ExecDb(db, `DELETE FROM `+table+` WHERE created_at < ?`, cutoff); err != nil {
			globals.Warn(fmt.Sprintf("[risk] cannot remove old rows of %s: %s", table, err.Error()))
		}
	}
}

func checkSpend(db *sql.DB, at time.Time) {
	limit := Current().SpendAlertPoints
	since := at.Add(-time.Hour).Format("2006-01-02 15:04:05")
	rows, err := globals.QueryDb(db, `
		SELECT l.user_id, SUM(l.quota), COUNT(*) FROM usage_log l
		WHERE l.created_at > ? GROUP BY l.user_id HAVING SUM(l.quota) > ?`, since, limit)
	if err != nil {
		return
	}
	type spend struct {
		user  int64
		total float64
		count int
	}
	var found []spend
	for rows.Next() {
		var s spend
		if rows.Scan(&s.user, &s.total, &s.count) == nil {
			found = append(found, s)
		}
	}
	_ = rows.Close()
	for _, s := range found {
		var admin sql.NullBool
		_ = globals.QueryRowDb(db, `SELECT is_admin FROM auth WHERE id = ?`, s.user).Scan(&admin)
		if admin.Valid && admin.Bool {
			continue
		}
		Alert(db, KindSpend, s.user, fmt.Sprintf("最近 1 小时用了 %.1f 点（%d 次请求），超过提醒线 %.0f 点", s.total, s.count, limit))
	}
}
