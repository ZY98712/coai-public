package auth

import (
	"chat/globals"
	"chat/utils"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
	"github.com/spf13/viper"
)

// Two-step verification (19.61, decided by the site owner): admin accounts
// must turn it on before they can use the admin panel; other accounts may
// turn it on in the account page. It is the usual authenticator-app code
// (TOTP, RFC 6238: 6 digits, 30 seconds), plus 10 one-time backup codes for
// a lost phone. The secret is stored encrypted with the site secret; the
// backup codes only as hashes.
//
// Lost phone and no backup code: the site owner removes the row from
// user_totp (see BILLING-REVIEW.md, 19.61).

var (
	ErrTwoFactorCode     = errors.New("验证码不对，请输入验证器 App 里现在显示的 6 位数字（或一个备用码）")
	ErrTwoFactorTicket   = errors.New("登录已过期，请重新输入用户名和密码")
	ErrTwoFactorAdmin    = errors.New("管理员账号必须保持两步验证，不能关闭")
	ErrTwoFactorRequired = errors.New("请先在“我的账户”页绑定两步验证，再进入后台（admin accounts need two-step verification）")
)

// TwoFactorNeeded is returned by Login when the password was right and the
// account uses two-step verification: the code is asked for with the ticket.
type TwoFactorNeeded struct{ Ticket string }

func (t *TwoFactorNeeded) Error() string { return "two-step verification required" }

// CreateTwoFactorTable is called at startup.
func CreateTwoFactorTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS user_totp (
		  user_id INT PRIMARY KEY,
		  secret VARCHAR(255) NOT NULL,
		  enabled BOOLEAN NOT NULL DEFAULT FALSE,
		  backup_codes TEXT,
		  last_step BIGINT NOT NULL DEFAULT 0,
		  created_at DATETIME NOT NULL
		)`); err != nil {
		fmt.Println(err)
	}
	// enabled_unix: when two-step was turned on; login tokens made before
	// it no longer work (19.71). Accounts that turned it on earlier count
	// from the first start of 19.71, so their old tokens end once.
	if _, err := globals.ExecDb(db, `ALTER TABLE user_totp ADD COLUMN enabled_unix BIGINT NOT NULL DEFAULT 0`); err != nil &&
		!strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
		fmt.Println(err)
	}
	if _, err := globals.ExecDb(db, `UPDATE user_totp SET enabled_unix = ? WHERE enabled = TRUE AND enabled_unix = 0`, time.Now().Unix()); err != nil {
		fmt.Println(err)
	}
}

// twoFactorSince is when the account turned two-step on (0: not on).
func twoFactorSince(db *sql.DB, userID int64) int64 {
	var since sql.NullInt64
	var enabled sql.NullBool
	if err := globals.QueryRowDb(db, `SELECT enabled, enabled_unix FROM user_totp WHERE user_id = ?`, userID).Scan(&enabled, &since); err != nil {
		return 0
	}
	if !enabled.Valid || !enabled.Bool {
		return 0
	}
	return since.Int64
}

// --- the secret, encrypted with the site secret ---

func totpKey() []byte {
	sum := sha256.Sum256([]byte("coai-totp:" + viper.GetString("secret")))
	return sum[:]
}

func sealSecret(plain string) (string, error) {
	block, err := aes.NewCipher(totpKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), nil)), nil
}

func openSecret(sealed string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(totpKey())
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", errors.New("bad secret")
	}
	plain, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
	return string(plain), err
}

// --- TOTP ---

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func newTOTPSecret() string {
	raw := make([]byte, 20)
	_, _ = rand.Read(raw)
	return b32.EncodeToString(raw)
}

// totpCode is the 6-digit code of a time step.
func totpCode(secret string, step int64) string {
	key, err := b32.DecodeString(strings.ToUpper(strings.ReplaceAll(secret, " ", "")))
	if err != nil {
		return ""
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff
	return fmt.Sprintf("%06d", value%1000000)
}

// matchTOTP returns the time step the code belongs to (now, or one step
// before or after for clock drift), or 0 when it does not match.
func matchTOTP(secret, code string, now time.Time) int64 {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return 0
	}
	step := now.Unix() / 30
	for _, s := range []int64{step, step - 1, step + 1} {
		if hmac.Equal([]byte(totpCode(secret, s)), []byte(code)) {
			return s
		}
	}
	return 0
}

// --- backup codes ---

func hashBackupCode(code string) string {
	code = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(code), "-", ""))
	sum := sha256.Sum256([]byte("coai-backup:" + code))
	return hex.EncodeToString(sum[:])
}

func newBackupCodes() (plain []string, hashed []string) {
	for i := 0; i < 10; i++ {
		raw := make([]byte, 5)
		_, _ = rand.Read(raw)
		code := strings.ToLower(b32.EncodeToString(raw)) // 8 characters
		plain = append(plain, code[:4]+"-"+code[4:])
		hashed = append(hashed, hashBackupCode(code))
	}
	return plain, hashed
}

// --- the account's state ---

type totpRow struct {
	secret   string // plain
	enabled  bool
	backups  []string
	lastStep int64
}

func readTOTP(db *sql.DB, userID int64) (*totpRow, error) {
	var sealed string
	var enabled sql.NullBool
	var backups sql.NullString
	var last int64
	if err := globals.QueryRowDb(db, `SELECT secret, enabled, backup_codes, last_step FROM user_totp WHERE user_id = ?`, userID).
		Scan(&sealed, &enabled, &backups, &last); err != nil {
		return nil, err
	}
	secret, err := openSecret(sealed)
	if err != nil {
		return nil, err
	}
	row := &totpRow{secret: secret, enabled: enabled.Valid && enabled.Bool, lastStep: last}
	if backups.Valid && backups.String != "" {
		_ = json.Unmarshal([]byte(backups.String), &row.backups)
	}
	return row, nil
}

// TwoFactorEnabled tells whether the account uses two-step verification.
func TwoFactorEnabled(db *sql.DB, userID int64) bool {
	var enabled sql.NullBool
	if err := globals.QueryRowDb(db, `SELECT enabled FROM user_totp WHERE user_id = ?`, userID).Scan(&enabled); err != nil {
		return false
	}
	return enabled.Valid && enabled.Bool
}

// TwoFactorSetup creates a new (not yet enabled) secret and returns it with
// the otpauth link for the authenticator app's QR code.
func TwoFactorSetup(db *sql.DB, userID int64, username string) (secret, uri string, err error) {
	if TwoFactorEnabled(db, userID) {
		return "", "", errors.New("已经开启了两步验证")
	}
	secret = newTOTPSecret()
	sealed, err := sealSecret(secret)
	if err != nil {
		return "", "", err
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	if _, err := globals.ExecDb(db, `DELETE FROM user_totp WHERE user_id = ?`, userID); err != nil {
		return "", "", err
	}
	if _, err := globals.ExecDb(db, `INSERT INTO user_totp (user_id, secret, enabled, backup_codes, last_step, created_at) VALUES (?, ?, FALSE, '', 0, ?)`,
		userID, sealed, now); err != nil {
		return "", "", err
	}
	issuer := strings.TrimSpace(viper.GetString("system.general.title"))
	if issuer == "" {
		issuer = "CoAI"
	}
	uri = fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&digits=6&period=30",
		url.PathEscape(issuer), url.PathEscape(username), secret, url.QueryEscape(issuer))
	return secret, uri, nil
}

// TwoFactorEnable checks a code against the new secret, turns it on and
// returns the backup codes (shown once).
func TwoFactorEnable(db *sql.DB, userID int64, code string) ([]string, error) {
	row, err := readTOTP(db, userID)
	if err != nil {
		return nil, errors.New("请先生成二维码")
	}
	if row.enabled {
		return nil, errors.New("已经开启了两步验证")
	}
	step := matchTOTP(row.secret, code, time.Now())
	if step == 0 {
		return nil, ErrTwoFactorCode
	}
	plain, hashed := newBackupCodes()
	data, _ := json.Marshal(hashed)
	if _, err := globals.ExecDb(db, `UPDATE user_totp SET enabled = TRUE, backup_codes = ?, last_step = ?, enabled_unix = ? WHERE user_id = ?`,
		string(data), step, time.Now().Unix(), userID); err != nil {
		return nil, err
	}
	return plain, nil
}

// TwoFactorVerify checks a code (or a backup code, which is then used up)
// for an account that uses two-step verification. A code is accepted once
// (a step already used is refused).
func TwoFactorVerify(db *sql.DB, userID int64, code string) error {
	row, err := readTOTP(db, userID)
	if err != nil || !row.enabled {
		return ErrTwoFactorCode
	}
	code = strings.TrimSpace(code)
	if step := matchTOTP(row.secret, code, time.Now()); step != 0 {
		if step <= row.lastStep {
			return ErrTwoFactorCode
		}
		res, err := globals.ExecDb(db, `UPDATE user_totp SET last_step = ? WHERE user_id = ? AND last_step < ?`, step, userID, step)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrTwoFactorCode
		}
		return nil
	}
	hash := hashBackupCode(code)
	for i, h := range row.backups {
		if hmac.Equal([]byte(h), []byte(hash)) {
			rest := append(append([]string{}, row.backups[:i]...), row.backups[i+1:]...)
			data, _ := json.Marshal(rest)
			if _, err := globals.ExecDb(db, `UPDATE user_totp SET backup_codes = ? WHERE user_id = ?`, string(data), userID); err != nil {
				return err
			}
			globals.Info(fmt.Sprintf("[2fa] user %d used a backup code (%d left)", userID, len(rest)))
			return nil
		}
	}
	return ErrTwoFactorCode
}

// TwoFactorBackupsLeft is how many backup codes are unused.
func TwoFactorBackupsLeft(db *sql.DB, userID int64) int {
	row, err := readTOTP(db, userID)
	if err != nil {
		return 0
	}
	return len(row.backups)
}

// TwoFactorDisable turns it off (password and a code are asked for; admins
// cannot turn it off). A wrong password and a wrong code get the same
// answer, and wrong tries count towards the account's lock (19.71: the
// answers told which one was wrong, without any limit).
func TwoFactorDisable(db *sql.DB, cache *redis.Client, user *User, password, code string) error {
	id := user.GetID(db)
	if user.IsAdmin(db) {
		return ErrTwoFactorAdmin
	}
	if twoFactorLocked(cache, id) {
		return ErrTwoFactorLocked
	}
	var stored string
	if err := globals.QueryRowDb(db, `SELECT password FROM auth WHERE id = ?`, id).Scan(&stored); err != nil {
		return errors.New("user not found")
	}
	ok, _ := CheckPassword(stored, password)
	if !ok || TwoFactorVerify(db, id, code) != nil {
		twoFactorFailed(cache, id)
		return ErrTwoFactorDisableWrong
	}
	_, err := globals.ExecDb(db, `DELETE FROM user_totp WHERE user_id = ?`, id)
	return err
}

// --- the login ticket (between the password and the code) ---

func newTwoFactorTicket(cache *redis.Client, userID int64) (string, error) {
	if cache == nil {
		return "", errors.New("cache unavailable")
	}
	ticket := utils.GenerateChar(32)
	if err := cache.Set(context.Background(), "nio:2fa-ticket:"+ticket, userID, 5*time.Minute).Err(); err != nil {
		return "", err
	}
	return ticket, nil
}

// LoginTwoFactor finishes a login: the ticket from the password step and a
// code. Five wrong codes end the ticket.
func LoginTwoFactor(db *sql.DB, cache *redis.Client, ticket, code string) (string, error) {
	ctx := context.Background()
	key := "nio:2fa-ticket:" + strings.TrimSpace(ticket)
	if cache == nil || len(strings.TrimSpace(ticket)) != 32 {
		return "", ErrTwoFactorTicket
	}
	value, err := cache.Get(ctx, key).Result()
	if err != nil {
		return "", ErrTwoFactorTicket
	}
	userID, _ := strconv.ParseInt(value, 10, 64)
	if userID <= 0 {
		return "", ErrTwoFactorTicket
	}
	if twoFactorLocked(cache, userID) {
		return "", ErrTwoFactorLocked
	}
	if err := TwoFactorVerify(db, userID, code); err != nil {
		twoFactorFailed(cache, userID)
		tries, _ := cache.Incr(ctx, key+":tries").Result()
		cache.Expire(ctx, key+":tries", 5*time.Minute)
		if tries >= 5 {
			cache.Del(ctx, key, key+":tries")
			return "", ErrTwoFactorTicket
		}
		return "", err
	}
	cache.Del(ctx, key, key+":tries", twoFactorFailKey(userID))

	var user User
	var banned sql.NullBool
	if err := globals.QueryRowDb(db, `SELECT id, username, password, is_banned FROM auth WHERE id = ?`, userID).
		Scan(&user.ID, &user.Username, &user.Password, &banned); err != nil {
		return "", ErrTwoFactorTicket
	}
	if banned.Valid && banned.Bool {
		return "", ErrAccountSuspended
	}
	return user.GenerateToken()
}

// Wrong codes are counted per account too (19.71): five wrong codes ended
// only the ticket, and logging in again with the password gave a new one,
// so codes could be guessed without end. After twoFactorMaxFails wrong
// codes in twoFactorLockFor, two-step login waits.
const (
	twoFactorMaxFails = 10
	twoFactorLockFor  = 15 * time.Minute
)

var ErrTwoFactorDisableWrong = errors.New("密码或验证码不对（wrong password or code）")

var ErrTwoFactorLocked = errors.New("两步验证码错误次数太多，请 15 分钟后再试（too many wrong codes, try again in 15 minutes）")

func twoFactorFailKey(userID int64) string { return "nio:2fa-fails:" + strconv.FormatInt(userID, 10) }

func twoFactorLocked(cache *redis.Client, userID int64) bool {
	if cache == nil {
		return false
	}
	n, err := cache.Get(context.Background(), twoFactorFailKey(userID)).Int()
	return err == nil && n >= twoFactorMaxFails
}

func twoFactorFailed(cache *redis.Client, userID int64) {
	if cache == nil {
		return
	}
	ctx := context.Background()
	if n, err := cache.Incr(ctx, twoFactorFailKey(userID)).Result(); err == nil && n == 1 {
		cache.Expire(ctx, twoFactorFailKey(userID), twoFactorLockFor)
	}
}
