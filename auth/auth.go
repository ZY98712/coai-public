package auth

import (
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/golang-jwt/jwt/v4"
	"github.com/spf13/viper"
)

func ParseToken(c *gin.Context, token string) *User {
	instance, err := jwt.Parse(token, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(viper.GetString("secret")), nil
	})
	if err != nil {
		return nil
	}
	if claims, ok := instance.Claims.(jwt.MapClaims); ok && instance.Valid {
		if exp, ok := claims["exp"].(float64); !ok || int64(exp) < time.Now().Unix() {
			return nil
		}
		username, _ := claims["username"].(string)
		version, _ := claims["pv"].(string)
		legacy, _ := claims["password"].(string)
		issued, _ := claims["iat"].(float64)
		user := &User{Username: username, tokenVersion: version, tokenLegacy: legacy, tokenIssued: int64(issued)}
		if !user.Validate(c) {
			return nil
		}
		return user
	}
	return nil
}

func ParseApiKey(c *gin.Context, key string) *User {
	db := utils.GetDBFromContext(c)

	if len(key) == 0 {
		return nil
	}

	var user User
	if err := globals.QueryRowDb(db, `
			SELECT auth.id, auth.username, auth.password FROM auth 
			INNER JOIN apikey ON auth.id = apikey.user_id 
			WHERE apikey.api_key = ?
			`, key).Scan(&user.ID, &user.Username, &user.Password); err != nil {
		return nil
	}

	if user.IsBanned(db) {
		return nil
	}

	return &user
}

func getCode(c *gin.Context, cache *redis.Client, email string) string {
	code, err := cache.Get(c, fmt.Sprintf("nio:otp:%s", email)).Result()
	if err != nil {
		return ""
	}
	return code
}

// codeMaxTries: after this many wrong codes for an email, its code is
// thrown away (a 6-digit code could otherwise be guessed by trying them
// all within its 5 minutes) and a new one has to be sent.
const codeMaxTries = 5

func checkCode(c *gin.Context, cache *redis.Client, email, code string) bool {
	storage := getCode(c, cache, email)
	if len(storage) == 0 {
		return false
	}

	if subtle.ConstantTimeCompare([]byte(storage), []byte(code)) != 1 {
		failKey := fmt.Sprintf("nio:otp-fail:%s", email)
		if n, err := cache.Incr(c, failKey).Result(); err == nil {
			if n == 1 {
				cache.Expire(c, failKey, 5*time.Minute)
			}
			if n >= codeMaxTries {
				cache.Del(c, fmt.Sprintf("nio:otp:%s", email), failKey)
			}
		}
		return false
	}

	cache.Del(c, fmt.Sprintf("nio:otp:%s", email), fmt.Sprintf("nio:otp-fail:%s", email))
	return true
}

func setCode(c *gin.Context, cache *redis.Client, email, code string) {
	cache.Set(c, fmt.Sprintf("nio:otp:%s", email), code, 5*time.Minute)
	// a new code starts with all its tries
	cache.Del(c, fmt.Sprintf("nio:otp-fail:%s", email))
}

func generateCode(c *gin.Context, cache *redis.Client, email string) string {
	code := utils.GenerateCode(6)
	setCode(c, cache, email, code)
	return code
}

func Verify(c *gin.Context, email string, checkout bool) error {
	cache := utils.GetCacheFromContext(c)
	code := generateCode(c, cache, email)

	if checkout {
		if err := channel.SystemInstance.IsValidMail(email); err != nil {
			return err
		}
		if IsDisposableEmail(email) {
			return ErrDisposableEmail
		}
	}

	return channel.SystemInstance.SendVerifyMail(email, code)
}

// SignUp registers an account. gift is false when the address already
// registered RiskInt("registergiftperip", 3) accounts in 24 hours: the
// account is created without the sign-up gift.
func SignUp(c *gin.Context, form RegisterForm) (token string, gift bool, err error) {
	token, gift, err = signUp(c, form)
	return
}

func signUp(c *gin.Context, form RegisterForm) (string, bool, error) {
	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)

	username := strings.TrimSpace(form.Username)
	password := strings.TrimSpace(form.Password)
	email := strings.TrimSpace(form.Email)
	code := strings.TrimSpace(form.Code)

	enableVerify := channel.SystemInstance.IsMailValid()

	if !utils.All(
		validateUsername(username),
		validatePassword(password),
		validateEmail(email),
		!enableVerify || validateCode(code),
	) {
		return "", false, errors.New("invalid username/password/email format")
	}

	if err := channel.SystemInstance.IsValidMail(form.Email); err != nil {
		return "", false, err
	}

	if !form.AgreeTerms || !form.AgreeCrossBorder {
		return "", false, ErrConsentRequired
	}

	if IsDisposableEmail(email) {
		return "", false, ErrDisposableEmail
	}

	if IsUserExist(db, username) {
		return "", false, fmt.Errorf("username is already taken, please try another one username (your current username: %s)", username)
	}

	// the code is checked before telling whether the email is taken (19.71:
	// any code told whether an email had an account, as /reset did before
	// 19.54)
	if enableVerify && !checkCode(c, cache, email, code) {
		return "", false, errors.New("invalid email verification code")
	}

	hash, err := HashPassword(password)
	if err != nil {
		return "", false, err
	}

	user := &User{
		Username: username,
		Password: hash,
		Email:    email,
		Token:    utils.Sha2Encrypt(email + username),
	}
	if err := insertNewUser(db, user); err != nil {
		return "", false, err
	}

	gift := giftAllowed(cache, c.ClientIP())
	if gift {
		user.CreateInitialQuota(db)
	} else {
		// the address registered several accounts today: no sign-up gift
		_, _ = globals.ExecDb(db, `INSERT INTO quota (user_id, quota, used) VALUES (?, ?, ?)`, user.GetID(db), 0., 0.)
		globals.Info(fmt.Sprintf("[risk] %s registered without the sign-up gift (address %s registered several accounts today)", user.Username, c.ClientIP()))
	}
	if err := RecordConsent(db, user.GetID(db), c.ClientIP()); err != nil {
		globals.Warn(fmt.Sprintf("[privacy] cannot record the consent of %s: %s", user.Username, err.Error()))
	}
	if aff := strings.TrimSpace(form.Aff); aff != "" {
		// A bad or stale invite code never blocks registration.
		if err := BindInviter(db, user.GetID(db), aff); err != nil {
			globals.Debug(fmt.Sprintf("[affiliate] invite code not applied for %s: %s", user.Username, err.Error()))
		}
	}
	RecordSource(db, user.GetID(db), form.From, form.Ref, form.Landing, strings.TrimSpace(form.Aff) != "", c.Request.Host)
	token, err := user.GenerateToken()
	return token, gift, err
}

// registerMu: the checks that a username and mailbox are free and the
// insert run one registration at a time (19.71: registrations sent at the
// same moment all passed the "same mailbox written another way" check and
// got one mailbox several accounts and gifts, and took the same bind_id).
var registerMu sync.Mutex

func insertNewUser(db *sql.DB, user *User) error {
	registerMu.Lock()
	defer registerMu.Unlock()
	if IsUserExist(db, user.Username) {
		return fmt.Errorf("username is already taken, please try another one username (your current username: %s)", user.Username)
	}
	if IsEmailTaken(db, user.Email) {
		return fmt.Errorf("email is already taken, please try another one email (your current email: %s)", user.Email)
	}
	user.BindID = getMaxBindId(db) + 1
	_, err := globals.ExecDb(db, `
			INSERT INTO auth (username, password, email, bind_id, token)
			VALUES (?, ?, ?, ?, ?)
			`, user.Username, user.Password, user.Email, user.BindID, user.Token)
	return err
}

func Login(c *gin.Context, form LoginForm) (string, error) {
	db := utils.GetDBFromContext(c)
	username := strings.TrimSpace(form.Username)
	password := strings.TrimSpace(form.Password)

	if !utils.All(
		validateUsernameOrEmail(username),
		validatePassword(password),
	) {
		return "", errors.New("invalid username or password format")
	}

	// find the account by username (or email), then check the password
	// (a username may look like another account's email: try each)
	rows, err := globals.QueryDb(db, `
			SELECT auth.id, auth.username, auth.password FROM auth
			WHERE auth.username = ? OR auth.email = ?
			`, username, username)
	if err != nil {
		return "", errors.New("invalid username or password")
	}
	var candidates []User
	for rows.Next() {
		var u User
		var stored sql.NullString
		if err := rows.Scan(&u.ID, &u.Username, &stored); err == nil {
			u.Password = stored.String
			candidates = append(candidates, u)
		}
	}
	_ = rows.Close()

	for i := range candidates {
		user := &candidates[i]
		ok, upgrade := CheckPassword(user.Password, password)
		if !ok {
			continue
		}
		if user.IsBanned(db) {
			return "", ErrAccountSuspended
		}
		if upgrade {
			// an old (unsalted) value: store it with bcrypt now
			if hash, err := HashPassword(password); err == nil {
				if _, err := globals.ExecDb(db, "UPDATE auth SET password = ? WHERE id = ? AND password = ?", hash, user.ID, user.Password); err == nil {
					user.Password = hash
					utils.GetCacheFromContext(c).Del(c, fmt.Sprintf("nio:user:%s", user.Username))
				} else {
					globals.Warn(fmt.Sprintf("[auth] cannot upgrade the password of %s: %s", user.Username, err.Error()))
				}
			}
		}
		// two-step verification: the code is asked for next (19.61)
		if TwoFactorEnabled(db, user.ID) {
			ticket, err := newTwoFactorTicket(utils.GetCacheFromContext(c), user.ID)
			if err != nil {
				return "", err
			}
			return "", &TwoFactorNeeded{Ticket: ticket}
		}
		return user.GenerateToken()
	}
	if len(candidates) == 0 {
		// as slow as a wrong password, so the answer time does not tell
		// whether the account exists
		CheckPassword(dummyPasswordHash(), password)
	}
	return "", errors.New("invalid username or password")
}

func DeepLogin(c *gin.Context, token string) (string, error) {
	if !useDeeptrain() {
		return "", errors.New("deeptrain mode is disabled")
	}

	user := Validate(token)
	if user == nil {
		return "", errors.New("cannot validate access token")
	}

	db := utils.GetDBFromContext(c)
	if !IsUserExist(db, user.Username) {
		if globals.CloseRegistration {
			return "", errors.New("this site is not open for registration")
		}

		// register
		hash, err := HashPassword(utils.GenerateChar(64))
		if err != nil {
			return "", err
		}

		if _, err := globals.ExecDb(db, "INSERT INTO auth (bind_id, username, token, password) VALUES (?, ?, ?, ?)",
			user.ID, user.Username, utils.Extract(token, 255, ""), hash); err != nil {
			return "", err
		}

		u := &User{
			Username: user.Username,
			Password: hash,
		}

		u.CreateInitialQuota(db)
		return u.GenerateToken()
	}

	// login
	_ = globals.QueryRowDb(db, "UPDATE auth SET token = ? WHERE username = ?", utils.Extract(token, 255, ""), user.Username)
	var password string
	err := globals.QueryRowDb(db, "SELECT password FROM auth WHERE username = ?", user.Username).Scan(&password)
	if err != nil {
		return "", err
	}
	u := &User{
		Username: user.Username,
		Password: password,
	}

	if u.IsBanned(db) {
		return "", ErrAccountSuspended
	}

	return u.GenerateToken()
}

func Reset(c *gin.Context, form ResetForm) error {
	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)

	email := strings.TrimSpace(form.Email)
	code := strings.TrimSpace(form.Code)
	password := strings.TrimSpace(form.Password)

	if !utils.All(
		validateEmail(email),
		validateCode(code),
		validatePassword(password),
	) {
		return errors.New("invalid email/code/password format")
	}

	// the code first: only the owner of the mailbox learns whether it has
	// an account (anyone could otherwise test addresses here)
	if !checkCode(c, cache, email, code) {
		return errors.New("invalid email verification code")
	}

	if !IsEmailExist(db, email) {
		return errors.New("email is not registered")
	}

	user := GetUserByEmail(db, email)
	if user == nil {
		return errors.New("cannot find user by email")
	}

	if err := user.UpdatePassword(db, cache, password); err != nil {
		return err
	}

	cache.Del(c, fmt.Sprintf("nio:otp:%s", email))

	return nil
}

func (u *User) UpdatePassword(db *sql.DB, cache *redis.Client, password string) error {
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}

	if _, err := globals.ExecDb(db, `
			UPDATE auth SET password = ? WHERE id = ?
			`, hash, u.ID); err != nil {
		return err
	}

	cache.Del(context.Background(), fmt.Sprintf("nio:user:%s", u.Username))

	return nil
}

func (u *User) Validate(c *gin.Context) bool {
	if u.Username == "" || (u.tokenVersion == "" && u.tokenLegacy == "") {
		return false
	}
	cache := utils.GetCacheFromContext(c)
	key := fmt.Sprintf("nio:user:%s", u.Username)

	// the cache holds the stored value of an account that is not banned and
	// when it turned two-step on (banning, changing the password or turning
	// two-step on or off removes it)
	if value, err := cache.Get(c, key).Result(); err == nil {
		if stored, since, ok := splitLoginCache(value); ok {
			if !tokenMatches(u.tokenVersion, u.tokenLegacy, stored) || u.tokenIssued < since {
				return false
			}
			u.Password = stored
			return true
		}
	}

	db := utils.GetDBFromContext(c)
	var stored sql.NullString
	var banned sql.NullBool
	if err := globals.QueryRowDb(db, "SELECT id, password, is_banned FROM auth WHERE username = ?", u.Username).Scan(&u.ID, &stored, &banned); err != nil {
		if err != sql.ErrNoRows {
			globals.Warn(fmt.Sprintf("validate user error: %s", err.Error()))
		}
		return false
	}
	if !tokenMatches(u.tokenVersion, u.tokenLegacy, stored.String) {
		return false
	}
	if banned.Valid && banned.Bool {
		u.Banned = true
		return false
	}
	// tokens made before two-step was turned on no longer work (19.71: a
	// token stolen before stayed valid for its 30 days)
	since := twoFactorSince(db, u.ID)
	if u.tokenIssued < since {
		return false
	}
	u.Password = stored.String

	cache.Set(c, key, stored.String+"\n"+strconv.FormatInt(since, 10), 30*time.Minute)
	return true
}

// splitLoginCache reads the cached login: the stored value and the time
// two-step was turned on (a value cached before 19.71 is not used).
func splitLoginCache(value string) (string, int64, bool) {
	i := strings.LastIndex(value, "\n")
	if i <= 0 {
		return "", 0, false
	}
	since, err := strconv.ParseInt(value[i+1:], 10, 64)
	if err != nil {
		return "", 0, false
	}
	return value[:i], since, true
}

// ForgetUser removes the cached login of an account (after it is banned or
// its password changes), so its tokens are checked against the database.
func ForgetUser(cache *redis.Client, username string) {
	if cache != nil && username != "" {
		cache.Del(context.Background(), fmt.Sprintf("nio:user:%s", username))
	}
}

func (u *User) GenerateToken() (string, error) {
	if u.Password == "" {
		return "", errors.New("unable to generate token")
	}
	// the token carries a version of the password, not the stored value
	instance := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"username": u.Username,
		"pv":       passwordVersion(u.Password),
		"iat":      time.Now().Unix(),
		"exp":      time.Now().Add(time.Hour * 24 * 30).Unix(),
	})
	token, err := instance.SignedString([]byte(viper.GetString("secret")))
	if err != nil {
		return "", err
	} else if token == "" {
		return "", errors.New("unable to generate token")
	}
	return token, nil
}

func (u *User) GenerateTokenSafe(db *sql.DB) (string, error) {
	if len(u.Username) == 0 {
		if err := globals.QueryRowDb(db, "SELECT username FROM auth WHERE id = ?", u.ID).Scan(&u.Username); err != nil {
			return "", err
		}
	}

	if len(u.Password) == 0 {
		if err := globals.QueryRowDb(db, "SELECT password FROM auth WHERE id = ?", u.ID).Scan(&u.Password); err != nil {
			return "", err
		}
	}

	return u.GenerateToken()
}
