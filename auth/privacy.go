package auth

import (
	"chat/globals"
	"chat/utils"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
)

// Privacy (19.58, decided by the site owner):
//   - sign-up needs two ticks: the user agreement and privacy policy, and a
//     separate one for sending what the user writes to AI providers outside
//     China (the personal information protection law asks for a separate
//     consent for that);
//   - accounts that registered before are asked once on the website (a
//     dialog that must be accepted to keep chatting); API keys keep working;
//   - users can delete their account themselves.

// PrivacyVersion is the date of the privacy policy (app/public/privacy.html).
// Raising it asks every account to agree again.
const PrivacyVersion = "2026-11-21" // 19.64: Amazon (AWS) added as a backup line for Claude

var (
	ErrConsentRequired = errors.New("请先勾选同意《用户协议》《隐私政策》，并单独勾选同意把内容传给境外 AI 服务商处理（please agree to the terms, the privacy policy and the cross-border transfer）")
	ErrDeleteConfirm   = errors.New("请在确认框里输入“注销”两个字")
	ErrDeletePassword  = errors.New("密码不对")
	ErrDeleteAdmin     = errors.New("管理员账号不能自助注销")
	ErrDeleteRunning   = errors.New("还有回答正在进行，请等它结束后再注销")
)

// CreatePrivacyTable is called at startup.
func CreatePrivacyTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS privacy_consent (
		  user_id INT PRIMARY KEY,
		  version VARCHAR(16) NOT NULL,
		  cross_border BOOLEAN NOT NULL DEFAULT FALSE,
		  ip VARCHAR(64) NOT NULL DEFAULT '',
		  agreed_at DATETIME NOT NULL
		)`); err != nil {
		fmt.Println(err)
	}
}

// RecordConsent stores that the account agreed to the current policy and to
// the cross-border transfer.
func RecordConsent(db *sql.DB, userID int64, ip string) error {
	if userID <= 0 {
		return errors.New("user not found")
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	res, err := globals.ExecDb(db, `UPDATE privacy_consent SET version = ?, cross_border = TRUE, ip = ?, agreed_at = ? WHERE user_id = ?`,
		PrivacyVersion, utils.Extract(ip, 60, ""), now, userID)
	if err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
	}
	_, err = globals.ExecDb(db, `INSERT INTO privacy_consent (user_id, version, cross_border, ip, agreed_at) VALUES (?, ?, TRUE, ?, ?)`,
		userID, PrivacyVersion, utils.Extract(ip, 60, ""), now)
	return err
}

// HasConsent tells whether the account agreed to the current policy.
func HasConsent(db *sql.DB, userID int64) bool {
	var version string
	var crossBorder sql.NullBool
	if err := globals.QueryRowDb(db, `SELECT version, cross_border FROM privacy_consent WHERE user_id = ?`, userID).
		Scan(&version, &crossBorder); err != nil {
		return false
	}
	return version == PrivacyVersion && crossBorder.Valid && crossBorder.Bool
}

// userTables: the account's own data, deleted with the account. Payment
// orders, referral records (money), usage records (90 days) and stopped
// messages (180 days) are kept until they expire or as accounting requires.
var userTables = []string{
	"conversation", "conversation_summary", "conversation_chunk",
	"user_memory", "user_memory_setting", "user_saving",
	"knowledge_doc", "knowledge_chunk",
	"mask", "sharing", "video_job",
	"apikey", "api_token", "api_unlock",
	"package", "subscription", "user_plan", "balance_bonus",
	"privacy_consent", "user_totp", "user_notice", "user_route",
	"user_source", "conversation_retention", "test_account",
}

// DeleteAccount deletes the account of the user (self-service): its data,
// keys and points; the account itself is renamed and locked so it can never
// log in again, and the username and email can be registered again.
func DeleteAccount(db *sql.DB, cache *redis.Client, user *User, password, confirm string) error {
	if strings.TrimSpace(confirm) != "注销" {
		return ErrDeleteConfirm
	}
	id := user.GetID(db)
	if id <= 0 {
		return errors.New("user not found")
	}
	var stored, username string
	var admin sql.NullBool
	if err := globals.QueryRowDb(db, `SELECT username, password, is_admin FROM auth WHERE id = ?`, id).Scan(&username, &stored, &admin); err != nil {
		return errors.New("user not found")
	}
	if admin.Valid && admin.Bool {
		return ErrDeleteAdmin
	}
	if ok, _ := CheckPassword(stored, password); !ok {
		return ErrDeletePassword
	}
	if FrozenQuota(id) > 0 {
		return ErrDeleteRunning
	}

	var points float64
	_ = globals.QueryRowDb(db, `SELECT quota FROM quota WHERE user_id = ?`, id).Scan(&points)

	// the account is renamed and locked first, and nothing is deleted when
	// that fails (19.71: a username "deleted-<id>" registered in advance made
	// the rename fail after the data was already gone, and the account still
	// logged in)
	hash, err := HashPassword(utils.GenerateChar(48))
	if err != nil {
		return err
	}
	placeholder := fmt.Sprintf("deleted-%d", id)
	if err := renameDeleted(db, id, placeholder, hash); err != nil {
		placeholder = fmt.Sprintf("deleted-%d-%s", id, strings.ToLower(utils.GenerateChar(6)))
		if err := renameDeleted(db, id, placeholder, hash); err != nil {
			return err
		}
	}

	for _, table := range userTables {
		if _, err := globals.ExecDb(db, `DELETE FROM `+table+` WHERE user_id = ?`, id); err != nil {
			msg := strings.ToLower(err.Error())
			if !strings.Contains(msg, "no such table") && !strings.Contains(msg, "doesn't exist") {
				globals.Warn(fmt.Sprintf("[account] cannot delete %s of user %d: %s", table, id, err.Error()))
			}
		}
	}
	// points are given up (the page says so; refunds go through support
	// before deleting)
	_, _ = globals.ExecDb(db, `UPDATE quota SET quota = 0 WHERE user_id = ?`, id)
	_ = os.RemoveAll(filepath.Join("storage", "videos", strconv.FormatInt(id, 10)))
	_ = os.RemoveAll(filepath.Join("storage", "files", strconv.FormatInt(id, 10))) // stored PDFs
	_ = os.RemoveAll(filepath.Join("storage", "media", strconv.FormatInt(id, 10))) // pictures (19.79)

	ForgetUser(cache, username)
	apiUnlocked.Delete(id)
	globals.Info(fmt.Sprintf("[account] user %d deleted their account (%.2f points given up)", id, points))
	for _, after := range AfterAccountDeleted {
		after(id)
	}
	return nil
}

func renameDeleted(db *sql.DB, id int64, placeholder, hash string) error {
	_, err := globals.ExecDb(db, `
		UPDATE auth SET username = ?, email = ?, password = ?, token = '', is_banned = TRUE WHERE id = ?
	`, placeholder, placeholder+"@deleted.invalid", hash, id)
	return err
}

// AfterAccountDeleted runs after an account deleted itself: packages this
// one cannot import add their own clean-up (the cached picture links of its
// conversations, 19.71).
var AfterAccountDeleted []func(userID int64)
