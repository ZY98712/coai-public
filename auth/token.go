package auth

import (
	"chat/globals"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"time"
)

// API tokens ("sub-keys"): a user can create several keys, each with its own
// name, quota limit, expiry, IP whitelist, model whitelist and on/off switch.
// Usage is charged to the owner's balance and also counted against the key's
// own quota. Only a SHA-256 hash of the key is stored; the full key is shown
// once, when it is created.

const (
	MaxTokensPerUser      = 50
	MaxTokenNameLength    = 64
	MaxTokenModels        = 200
	MaxTokenRateLimit     = 100000
	tokenKeyRandomLength  = 48
	tokenTimeLayout       = "2006-01-02 15:04:05"
	tokenNeverExpireValue = "1970-01-01 00:00:00"
)

var (
	ErrTokenDisabled       = errors.New("这把 API Key 已被停用（this api key is disabled）")
	ErrTokenExpired        = errors.New("这把 API Key 已过期（this api key has expired）")
	ErrTokenIPNotAllowed   = errors.New("这把 API Key 不允许从你当前的 IP 地址使用（this api key is not allowed from your ip address）")
	ErrTokenQuotaExhausted = errors.New("这把 API Key 的额度已用完（this api key has used up its quota）")
	ErrTokenModelForbidden = errors.New("这把 API Key 不允许使用这个模型（this api key is not allowed to use this model）")
	ErrTokenUserBanned     = errors.New("这把 API Key 所属的账号已被暂停使用（多次发送违规内容或被管理员封禁），如有疑问请联系客服（the owner of this api key is suspended）")
	ErrTokenNotFound       = errors.New("API Key 不存在（api key not found）")
)

// ApiToken is the JSON shape used by the frontend (app/src/api/v1.ts, v1ApiKey).
type ApiToken struct {
	Id             int64   `json:"id"`
	UserId         int64   `json:"user_id,omitempty"`
	Name           string  `json:"name"`
	ExpiredAt      string  `json:"expired_at"`
	Quota          float32 `json:"quota"`
	UsedQuota      float32 `json:"used_quota"`
	InfiniteQuota  bool    `json:"infinite_quota"`
	IpWhitelist    string  `json:"ip_whitelist"`
	ModelWhitelist string  `json:"model_whitelist"`
	ApiKey         string  `json:"api_key,omitempty"`
	Disabled       bool    `json:"disabled"`
	RateLimit      int     `json:"rate_limit"`
	// MemoryMode: 0 no memory, 1 the account memory (shared with the
	// website), 2 this key's own memory.
	MemoryMode int `json:"memory_mode"`
	// BillingNote appends a line with the points held and charged to chat
	// completion replies, so chat apps show it (off by default: it would
	// break programs that parse the reply).
	BillingNote bool `json:"billing_note"`
	// Knowledge: plain chat requests made with this key bring the related
	// passages of the account's knowledge base ("我的知识库"), off by default.
	Knowledge bool `json:"knowledge"`
	// Expired is decided by the server, so the browser's clock and time
	// zone do not matter.
	Expired    bool   `json:"expired"`
	CreatedAt  string `json:"created_at,omitempty"`
	LastUsedAt string `json:"last_used_at,omitempty"`
}

// TokenContext is what the auth middleware keeps for a request made with a
// sub-key.
type TokenContext struct {
	Id     int64
	Models []string
	// RateLimit is the most requests per minute this key may make to the
	// paid model APIs (0: no limit).
	RateLimit int
	// MemoryMode is the key's memory setting (see ApiToken.MemoryMode).
	MemoryMode int
	// BillingNote: see ApiToken.BillingNote.
	BillingNote bool
	// Knowledge: see ApiToken.Knowledge.
	Knowledge bool
}

func hashTokenKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func previewTokenKey(key string) string {
	if len(key) <= 12 {
		return key
	}
	return key[:7] + "..." + key[len(key)-4:]
}

const tokenAlphabet = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// generateTokenKey returns "sk-" plus random characters from crypto/rand.
func generateTokenKey() (string, error) {
	var b strings.Builder
	b.WriteString("sk-")
	max := big.NewInt(int64(len(tokenAlphabet)))
	for i := 0; i < tokenKeyRandomLength; i++ {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		b.WriteByte(tokenAlphabet[n.Int64()])
	}
	return b.String(), nil
}

// splitList splits a comma/newline separated list and drops blanks.
func splitList(value string) []string {
	fields := strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == ' ' || r == '\t' || r == '，'
	})
	result := make([]string, 0, len(fields))
	seen := map[string]bool{}
	for _, f := range fields {
		if f = strings.TrimSpace(f); f != "" && !seen[f] {
			seen[f] = true
			result = append(result, f)
		}
	}
	return result
}

func normalizeIPWhitelist(value string) (string, error) {
	items := splitList(value)
	for _, item := range items {
		if strings.Contains(item, "/") {
			if _, _, err := net.ParseCIDR(item); err != nil {
				return "", fmt.Errorf("invalid ip range: %s", item)
			}
		} else if net.ParseIP(item) == nil {
			return "", fmt.Errorf("invalid ip address: %s", item)
		}
	}
	return strings.Join(items, ","), nil
}

func normalizeModelWhitelist(value string) (string, error) {
	items := splitList(value)
	if len(items) > MaxTokenModels {
		return "", fmt.Errorf("too many models in the whitelist (max %d)", MaxTokenModels)
	}
	for _, item := range items {
		if len(item) > 128 {
			return "", fmt.Errorf("model name too long: %s", item)
		}
	}
	return strings.Join(items, ","), nil
}

// ipAllowed reports whether ip matches the whitelist ("" allows everyone).
func ipAllowed(whitelist, ip string) bool {
	items := splitList(whitelist)
	if len(items) == 0 {
		return true
	}
	addr := net.ParseIP(strings.TrimSpace(ip))
	if addr == nil {
		return false
	}
	for _, item := range items {
		if strings.Contains(item, "/") {
			if _, block, err := net.ParseCIDR(item); err == nil && block.Contains(addr) {
				return true
			}
		} else if allowed := net.ParseIP(item); allowed != nil && allowed.Equal(addr) {
			return true
		}
	}
	return false
}

// ModelAllowed reports whether model is permitted for the token context
// (nil context or an empty whitelist allows every model).
func (t *TokenContext) ModelAllowed(model string) bool {
	if t == nil || len(t.Models) == 0 {
		return true
	}
	for _, m := range t.Models {
		if m == model {
			return true
		}
	}
	return false
}

// parseTokenExpiry converts the frontend value to a database value (nil means
// never expires). Accepts "", the 1970 sentinel, "2006-01-02 15:04:05" and RFC3339.
func parseTokenExpiry(value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == tokenNeverExpireValue || strings.HasPrefix(value, "1970-01-01") {
		return nil, nil
	}
	if t, err := time.ParseInLocation(tokenTimeLayout, value, time.Local); err == nil {
		return &t, nil
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		local := t.Local()
		return &local, nil
	}
	return nil, fmt.Errorf("invalid expiry time: %s", value)
}

func formatTokenTime(value sql.NullString) string {
	if !value.Valid || value.String == "" {
		return ""
	}
	if t, ok := parseDBTime(value.String); ok {
		return t.Format(tokenTimeLayout)
	}
	return value.String
}

// parseDBTime reads DATETIME values from MySQL (parseTime off) and SQLite.
func parseDBTime(value string) (time.Time, bool) {
	for _, layout := range []string{tokenTimeLayout, time.RFC3339, "2006-01-02T15:04:05Z07:00", "2006-01-02 15:04:05.999999999-07:00"} {
		if t, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// nowTokenTime is the server's local time in the stored format. Times are
// written by the application (not the database's CURRENT_TIMESTAMP, which is
// UTC in the MySQL container) so they read the same as expiry times.
func nowTokenTime() string {
	return time.Now().Format(tokenTimeLayout)
}

func expiryArg(t *time.Time) interface{} {
	if t == nil {
		return nil
	}
	return t.Format(tokenTimeLayout)
}

// validateTokenInput normalizes the editable fields of a token.
func validateTokenInput(form *ApiToken) (*time.Time, error) {
	form.Name = strings.TrimSpace(form.Name)
	if form.Name == "" {
		return nil, errors.New("name can not be empty")
	}
	if len([]rune(form.Name)) > MaxTokenNameLength {
		return nil, fmt.Errorf("name is too long (max %d characters)", MaxTokenNameLength)
	}
	if form.Quota < 0 || form.Quota > 1e9 {
		return nil, errors.New("invalid quota")
	}
	if form.RateLimit < 0 || form.RateLimit > MaxTokenRateLimit {
		return nil, fmt.Errorf("invalid rate limit (0 to %d requests per minute)", MaxTokenRateLimit)
	}
	if form.MemoryMode < 0 || form.MemoryMode > 2 {
		return nil, errors.New("invalid memory setting")
	}

	var err error
	if form.IpWhitelist, err = normalizeIPWhitelist(form.IpWhitelist); err != nil {
		return nil, err
	}
	if form.ModelWhitelist, err = normalizeModelWhitelist(form.ModelWhitelist); err != nil {
		return nil, err
	}
	return parseTokenExpiry(form.ExpiredAt)
}

const tokenColumns = `id, user_id, name, key_preview, quota, used_quota, infinite_quota,
	expired_at, ip_whitelist, model_whitelist, disabled, rate_limit, memory_mode, billing_note, knowledge, created_at, last_used_at`

func scanToken(scanner interface{ Scan(...interface{}) error }) (*ApiToken, error) {
	var t ApiToken
	var expired, created, lastUsed, ips, models sql.NullString
	if err := scanner.Scan(&t.Id, &t.UserId, &t.Name, &t.ApiKey, &t.Quota, &t.UsedQuota, &t.InfiniteQuota,
		&expired, &ips, &models, &t.Disabled, &t.RateLimit, &t.MemoryMode, &t.BillingNote, &t.Knowledge, &created, &lastUsed); err != nil {
		return nil, err
	}
	t.ExpiredAt = formatTokenTime(expired)
	if t.ExpiredAt == "" {
		t.ExpiredAt = tokenNeverExpireValue
	} else if at, ok := parseDBTime(expired.String); ok && !at.After(time.Now()) {
		t.Expired = true
	}
	t.CreatedAt = formatTokenTime(created)
	t.LastUsedAt = formatTokenTime(lastUsed)
	t.IpWhitelist = ips.String
	t.ModelWhitelist = models.String
	return &t, nil
}

// ListTokens returns the user's tokens (keys are masked).
func (u *User) ListTokens(db *sql.DB) ([]ApiToken, error) {
	rows, err := globals.QueryDb(db, `SELECT `+tokenColumns+` FROM api_token WHERE user_id = ? ORDER BY id DESC`, u.GetID(db))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tokens := make([]ApiToken, 0)
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, *t)
	}
	return tokens, rows.Err()
}

// GetToken returns one of the user's tokens.
func (u *User) GetToken(db *sql.DB, id int64) (*ApiToken, error) {
	row := globals.QueryRowDb(db, `SELECT `+tokenColumns+` FROM api_token WHERE id = ? AND user_id = ?`, id, u.GetID(db))
	t, err := scanToken(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTokenNotFound
	}
	return t, err
}

// CreateToken creates a token and returns it with the full key (the only time
// the full key is available).
func (u *User) CreateToken(db *sql.DB, form ApiToken) (*ApiToken, error) {
	expiry, err := validateTokenInput(&form)
	if err != nil {
		return nil, err
	}

	userID := u.GetID(db)
	if userID == 0 {
		return nil, errors.New("user not found")
	}

	var count int
	if err := globals.QueryRowDb(db, `SELECT COUNT(*) FROM api_token WHERE user_id = ?`, userID).Scan(&count); err != nil {
		return nil, err
	}
	if count >= MaxTokensPerUser {
		return nil, fmt.Errorf("you can create at most %d api keys", MaxTokensPerUser)
	}

	key, err := generateTokenKey()
	if err != nil {
		return nil, err
	}

	res, err := globals.ExecDb(db, `
		INSERT INTO api_token (user_id, name, key_hash, key_preview, quota, used_quota, infinite_quota,
			expired_at, ip_whitelist, model_whitelist, disabled, rate_limit, memory_mode, billing_note, knowledge, created_at)
		VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, userID, form.Name, hashTokenKey(key), previewTokenKey(key), form.Quota, form.InfiniteQuota,
		expiryArg(expiry), form.IpWhitelist, form.ModelWhitelist, form.Disabled, form.RateLimit, form.MemoryMode, form.BillingNote, form.Knowledge, nowTokenTime())
	if err != nil {
		return nil, err
	}

	id, err := res.LastInsertId()
	if err != nil {
		return nil, err
	}

	token, err := u.GetToken(db, id)
	if err != nil {
		return nil, err
	}
	token.ApiKey = key
	return token, nil
}

// UpdateToken updates the editable fields of one of the user's tokens. The key
// itself and the used quota cannot be changed.
func (u *User) UpdateToken(db *sql.DB, form ApiToken) (*ApiToken, error) {
	expiry, err := validateTokenInput(&form)
	if err != nil {
		return nil, err
	}

	if _, err := u.GetToken(db, form.Id); err != nil {
		return nil, err
	}

	if _, err := globals.ExecDb(db, `
		UPDATE api_token SET name = ?, quota = ?, infinite_quota = ?, expired_at = ?,
			ip_whitelist = ?, model_whitelist = ?, disabled = ?, rate_limit = ?, memory_mode = ?, billing_note = ?, knowledge = ?
		WHERE id = ? AND user_id = ?
	`, form.Name, form.Quota, form.InfiniteQuota, expiryArg(expiry),
		form.IpWhitelist, form.ModelWhitelist, form.Disabled, form.RateLimit, form.MemoryMode, form.BillingNote, form.Knowledge, form.Id, u.GetID(db)); err != nil {
		return nil, err
	}
	return u.GetToken(db, form.Id)
}

// DeleteToken deletes one of the user's tokens.
func (u *User) DeleteToken(db *sql.DB, id int64) error {
	res, err := globals.ExecDb(db, `DELETE FROM api_token WHERE id = ? AND user_id = ?`, id, u.GetID(db))
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrTokenNotFound
	}
	// the key's own memory notes go with it
	_, _ = globals.ExecDb(db, `DELETE FROM user_memory WHERE user_id = ? AND token_id = ?`, u.GetID(db), id)
	return nil
}

// ParseTokenKey looks up a sub-key. It returns (nil, nil, nil) when the key
// is not a sub-key, and an error when the key exists but cannot be used.
func ParseTokenKey(db *sql.DB, key, clientIP string) (*User, *TokenContext, error) {
	var user User
	var t ApiToken
	var expired, ips, models sql.NullString
	err := globals.QueryRowDb(db, `
		SELECT t.id, t.quota, t.used_quota, t.infinite_quota, t.expired_at, t.ip_whitelist,
			t.model_whitelist, t.disabled, t.rate_limit, t.memory_mode, t.billing_note, t.knowledge, a.id, a.username, a.password
		FROM api_token t INNER JOIN auth a ON a.id = t.user_id
		WHERE t.key_hash = ?
	`, hashTokenKey(key)).Scan(&t.Id, &t.Quota, &t.UsedQuota, &t.InfiniteQuota, &expired, &ips,
		&models, &t.Disabled, &t.RateLimit, &t.MemoryMode, &t.BillingNote, &t.Knowledge, &user.ID, &user.Username, &user.Password)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}

	if t.Disabled {
		return nil, nil, ErrTokenDisabled
	}
	if expired.Valid && expired.String != "" {
		if at, ok := parseDBTime(expired.String); ok && !at.After(time.Now()) {
			return nil, nil, ErrTokenExpired
		}
	}
	if !ipAllowed(ips.String, clientIP) {
		return nil, nil, ErrTokenIPNotAllowed
	}
	if !t.InfiniteQuota && t.UsedQuota >= t.Quota {
		return nil, nil, ErrTokenQuotaExhausted
	}
	if user.IsBanned(db) {
		return nil, nil, ErrTokenUserBanned
	}

	return &user, &TokenContext{Id: t.Id, Models: splitList(models.String), RateLimit: t.RateLimit,
		MemoryMode: t.MemoryMode, BillingNote: t.BillingNote, Knowledge: t.Knowledge}, nil
}

// TokenContextKey is the gin context key for the current sub-key.
const TokenContextKey = "api_token"

// GetTokenContext returns the sub-key used for this request, if any.
func GetTokenContext(c interface{ Get(string) (any, bool) }) *TokenContext {
	if value, ok := c.Get(TokenContextKey); ok {
		if t, ok := value.(*TokenContext); ok {
			return t
		}
	}
	return nil
}

// GetTokenID returns the sub-key id for this request (0 when none).
func GetTokenID(c interface{ Get(string) (any, bool) }) int64 {
	if t := GetTokenContext(c); t != nil {
		return t.Id
	}
	return 0
}

// CheckTokenModel returns ErrTokenModelForbidden when the request's sub-key
// does not allow model.
func CheckTokenModel(c interface{ Get(string) (any, bool) }, model string) error {
	if !GetTokenContext(c).ModelAllowed(model) {
		return ErrTokenModelForbidden
	}
	return nil
}
