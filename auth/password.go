package auth

import (
	"chat/globals"
	"chat/utils"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"strings"
	"sync"

	"github.com/spf13/viper"
	"golang.org/x/crypto/bcrypt"
)

// Passwords used to be stored as a plain SHA-256 of the password (no salt):
// anyone who saw a stored value (a database copy, or the login token, which
// carried it) could look common passwords up in a table. They are now
// stored with bcrypt (salted and slow). bcrypt reads at most 72 bytes, and a
// 36-character password in Chinese is 108, so bcrypt is given the SHA-256 of
// the password (64 characters). An old value is replaced when its owner logs
// in next (only then is the password known).

func isBcryptHash(stored string) bool {
	return strings.HasPrefix(stored, "$2a$") || strings.HasPrefix(stored, "$2b$") || strings.HasPrefix(stored, "$2y$")
}

// isLegacyHash: a value stored before bcrypt (64 hex characters).
func isLegacyHash(stored string) bool {
	if len(stored) != 64 {
		return false
	}
	_, err := hex.DecodeString(stored)
	return err == nil
}

// HashPassword returns the value to store for a password.
func HashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(utils.Sha2Encrypt(password)), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

// CheckPassword tells whether the password matches the stored value, and
// whether the stored value is an old one to be replaced.
func CheckPassword(stored, password string) (ok bool, upgrade bool) {
	digest := utils.Sha2Encrypt(password)
	switch {
	case isBcryptHash(stored):
		return bcrypt.CompareHashAndPassword([]byte(stored), []byte(digest)) == nil, false
	case isLegacyHash(stored):
		ok = subtle.ConstantTimeCompare([]byte(stored), []byte(digest)) == 1
		return ok, ok
	}
	return false, false
}

// passwordVersion is what a login token carries in place of the password
// value: it changes when the password changes (so the old tokens stop
// working) and tells nothing about the password.
func passwordVersion(stored string) string {
	mac := hmac.New(sha256.New, []byte("coai-password-version:"+viper.GetString("secret")))
	mac.Write([]byte(stored))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

// tokenMatches checks the password part of a login token against the
// stored value: a new token carries the version; a token made before this
// change carries the old stored value itself, and keeps working until its
// owner logs in again (the value is then replaced) or it expires.
func tokenMatches(version, legacy, stored string) bool {
	if stored == "" {
		return false
	}
	if version != "" {
		return hmac.Equal([]byte(version), []byte(passwordVersion(stored)))
	}
	if legacy != "" && isLegacyHash(stored) {
		return subtle.ConstantTimeCompare([]byte(legacy), []byte(stored)) == 1
	}
	return false
}

var dummyHash struct {
	once  sync.Once
	value string
}

// dummyPasswordHash is checked when no account matches, so a login takes
// as long either way.
func dummyPasswordHash() string {
	dummyHash.once.Do(func() {
		dummyHash.value, _ = HashPassword(utils.GenerateChar(32))
	})
	return dummyHash.value
}

// WarnWeakSetup writes a warning to the log at startup when the root
// account still has the password every copy of this program starts with,
// or the secret that signs login tokens is short.
func WarnWeakSetup(db *sql.DB) {
	var stored sql.NullString
	if err := globals.QueryRowDb(db, "SELECT password FROM auth WHERE username = 'root'").Scan(&stored); err == nil {
		if ok, _ := CheckPassword(stored.String, "chatnio123456"); ok {
			globals.Warn("[security] 管理员账号 root 还在用默认密码 chatnio123456，任何人都能登录后台：请立刻在后台“系统设置”里修改 root 密码（root still has the default password）")
		}
	}
	if secret := viper.GetString("secret"); len(secret) < 32 {
		globals.Warn("[security] config.yaml 里的 secret 太短（少于 32 个字符），登录凭证可能被伪造：请换成一串足够长的随机字符（the secret is short）")
	}
}
