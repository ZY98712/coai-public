package auth

import (
	"chat/globals"
	"chat/utils"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/spf13/viper"
)

// Risk rules decided by the site owner (19.57):
//   - an account that never paid cannot use API keys (the website chat is
//     not affected): gift points are what sign-up farmers resell through the
//     API. Accounts that existed when the rule started keep their access;
//   - the sign-up gift is given to the first few accounts registered from
//     one address per day; later ones can still register, without the gift;
//   - throwaway mailbox domains cannot register.
// The numbers are in the "risk" section of config.yaml (admin panel → 风控).

// RiskInt reads a number of the "risk" settings, with its default when it
// is not set (0).
func RiskInt(key string, def int) int {
	if v := viper.GetInt("risk." + key); v > 0 {
		return v
	}
	return def
}

// ErrAPILocked: an account that never paid tried to use the API.
var ErrAPILocked = errors.New("新注册的账号充值一次后才能使用 API Key（网页聊天不受影响），充值任意金额后立即开通（api keys are available after the first top-up）")

var apiUnlocked sync.Map // user id → true

func ensureUnlockTable(db *sql.DB) {
	_, _ = globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS api_unlock (
		  user_id INT PRIMARY KEY,
		  reason VARCHAR(32) NOT NULL,
		  created_at DATETIME NOT NULL
		)`)
}

// InitAPIUnlock creates the table at startup and, the first time, gives API
// access to every account that exists then: the rule is only for accounts
// registered after it started. A row for user 0 marks that this was done
// (so a restart never unlocks the accounts registered in between).
func InitAPIUnlock(db *sql.DB) {
	ensureUnlockTable(db)
	var n int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM api_unlock`).Scan(&n); err != nil || n > 0 {
		return
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	if _, err := globals.ExecDb(db, `INSERT INTO api_unlock (user_id, reason, created_at) VALUES (0, 'start', ?)`, now); err != nil {
		globals.Warn(fmt.Sprintf("[risk] cannot set up the api access table: %s", err.Error()))
		return
	}
	if _, err := globals.ExecDb(db, `INSERT INTO api_unlock (user_id, reason, created_at) SELECT id, 'existing', ? FROM auth WHERE id > 0`, now); err != nil {
		globals.Warn(fmt.Sprintf("[risk] cannot give the existing accounts api access: %s", err.Error()))
		return
	}
	globals.Info("[risk] existing accounts keep api access; new accounts get it after their first top-up")
}

// UnlockAPI gives an account API access (it paid: an order, a redeem code,
// points added by the admin).
func UnlockAPI(db *sql.DB, userID int64, reason string) {
	if userID <= 0 {
		return
	}
	if _, ok := apiUnlocked.Load(userID); ok {
		return
	}
	ensureUnlockTable(db)
	var n int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM api_unlock WHERE user_id = ?`, userID).Scan(&n); err == nil && n == 0 {
		if _, err := globals.ExecDb(db, `INSERT INTO api_unlock (user_id, reason, created_at) VALUES (?, ?, ?)`,
			userID, reason, time.Now().Format("2006-01-02 15:04:05")); err != nil &&
			!strings.Contains(strings.ToLower(err.Error()), "duplicate") && !strings.Contains(strings.ToLower(err.Error()), "unique") {
			globals.Warn(fmt.Sprintf("[risk] cannot unlock the api for user %d: %s", userID, err.Error()))
			return
		}
	}
	apiUnlocked.Store(userID, true)
}

// CanUseAPI tells whether the account may use API keys.
func CanUseAPI(db *sql.DB, user *User) bool {
	if user == nil {
		return false
	}
	id := user.GetID(db)
	if _, ok := apiUnlocked.Load(id); ok {
		return true
	}
	if user.IsAdmin(db) {
		apiUnlocked.Store(id, true)
		return true
	}
	var n int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM api_unlock WHERE user_id = ?`, id).Scan(&n); err != nil {
		// no table (a database set up some other way): do not lock anyone
		return true
	}
	if n > 0 {
		apiUnlocked.Store(id, true)
		return true
	}
	return false
}

// giftAllowed counts a registration from the address and tells whether it
// still gets the sign-up gift (the first RiskInt("registergiftperip", 3)
// accounts of an address within 24 hours do).
func giftAllowed(cache *redis.Client, ip string) bool {
	if cache == nil || ip == "" {
		return true
	}
	ctx := context.Background()
	key := fmt.Sprintf("nio:register-ip:%s", utils.IPBucket(ip))
	n, err := cache.Incr(ctx, key).Result()
	if err != nil {
		return true
	}
	if n == 1 {
		cache.Expire(ctx, key, 24*time.Hour)
	}
	return n <= int64(RiskInt("registergiftperip", 3))
}

// disposableDomains: throwaway mailbox services (receive-only, no sign-up),
// used to register many accounts. More can be added with
// "risk.blockedemaildomains" in config.yaml.
var disposableDomains = []string{
	"mailinator.com", "guerrillamail.com", "guerrillamail.net", "guerrillamail.org", "sharklasers.com",
	"grr.la", "10minutemail.com", "10minutemail.net", "temp-mail.org", "tempmail.com", "tempmail.net",
	"tempmailo.com", "temp-mail.io", "tempmail.plus", "yopmail.com", "yopmail.net", "yopmail.fr",
	"getnada.com", "nada.email", "trashmail.com", "trashmail.de", "dispostable.com", "maildrop.cc",
	"mailnesia.com", "mintemail.com", "throwawaymail.com", "fakeinbox.com", "emailondeck.com",
	"mohmal.com", "tempail.com", "moakt.com", "mail.tm", "mail.gw", "emailfake.com", "fakemail.net",
	"burnermail.io", "spambox.us", "mytemp.email", "inboxkitten.com", "linshiyouxiang.net",
	"bccto.me", "chacuo.net", "027168.com", "zhuanyou.cc", "awsoo.com", "rcasd.com", "uu2.ovh",
	"snapmail.cc", "1secmail.com", "1secmail.net", "1secmail.org",
}

// IsDisposableEmail tells whether the address is at a throwaway mailbox
// service.
func IsDisposableEmail(email string) bool {
	at := strings.LastIndex(email, "@")
	if at < 0 {
		return false
	}
	domain := strings.ToLower(strings.TrimSpace(email[at+1:]))
	blocked := append(append([]string{}, disposableDomains...), viper.GetStringSlice("risk.blockedemaildomains")...)
	for _, d := range blocked {
		d = strings.ToLower(strings.TrimSpace(d))
		if d != "" && (domain == d || strings.HasSuffix(domain, "."+d)) {
			return true
		}
	}
	return false
}

// ErrDisposableEmail: sign-up with a throwaway mailbox.
var ErrDisposableEmail = errors.New("暂不支持临时邮箱注册，请换一个常用邮箱（disposable email addresses cannot register）")

// ErrAccountSuspended: the account was suspended (by the content check or
// an admin).
var ErrAccountSuspended = errors.New("这个账号已被暂停使用（多次发送违规内容或被管理员封禁），如有疑问请联系客服（this account is suspended）")

// IsSuspendedApiKey tells whether the key is the account key of a suspended
// account (so the request is told so, instead of "wrong key").
func IsSuspendedApiKey(db *sql.DB, key string) bool {
	if key == "" {
		return false
	}
	var banned sql.NullBool
	if err := globals.QueryRowDb(db, `
		SELECT auth.is_banned FROM auth INNER JOIN apikey ON auth.id = apikey.user_id WHERE apikey.api_key = ?
	`, key).Scan(&banned); err != nil {
		return false
	}
	return banned.Valid && banned.Bool
}
