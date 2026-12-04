package auth

import (
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type RegisterForm struct {
	Username string `form:"username" binding:"required"`
	Password string `form:"password" binding:"required"`
	Email    string `form:"email" binding:"required"`
	Code     string `form:"code"`
	Aff      string `form:"aff"` // invite code from the referral link
	// where the visitor came from (19.103): the ?from= tag of the link, the
	// site that sent them (host only) and the page they first opened
	From    string `form:"from" json:"from"`
	Ref     string `form:"ref" json:"ref"`
	Landing string `form:"landing" json:"landing"`
	// both ticks are required (19.58): the terms and privacy policy, and
	// separately the transfer of what the user writes to AI providers abroad
	AgreeTerms       bool `form:"agree_terms" json:"agree_terms"`
	AgreeCrossBorder bool `form:"agree_cross_border" json:"agree_cross_border"`
}

type VerifyForm struct {
	Email    string `form:"email" binding:"required"`
	Checkout bool   `form:"checkout"`
}

type LoginForm struct {
	Username string `form:"username" binding:"required"`
	Password string `form:"password" binding:"required"`
}

type DeepLoginForm struct {
	Token string `form:"token" binding:"required"`
}

type ResetForm struct {
	Email    string `form:"email" binding:"required"`
	Code     string `form:"code" binding:"required"`
	Password string `form:"password" binding:"required"`
}

type BuyForm struct {
	Quota int `json:"quota" binding:"required"`
}

type SubscribeForm struct {
	Level int `json:"level" binding:"required"`
	Month int `json:"month" binding:"required"`
}

func GetUser(c *gin.Context) *User {
	if c.GetBool("auth") {
		return &User{
			Username: c.GetString("user"),
		}
	}
	return nil
}

func GetUserByCtx(c *gin.Context) *User {
	user := utils.GetUserFromContext(c)
	if len(user) == 0 {
		c.JSON(200, gin.H{
			"status": false,
			"error":  "user not found",
		})
		return nil
	}

	return &User{
		Username: user,
	}
}

func RequireAuth(c *gin.Context) *User {
	user := GetUserByCtx(c)
	if user == nil {
		c.Abort()
		return nil
	}

	return user
}

func RequireAdmin(c *gin.Context) *User {
	user := RequireAuth(c)
	if user == nil {
		return nil
	}

	db := utils.GetDBFromContext(c)
	if !user.IsAdmin(db) {
		c.JSON(200, gin.H{
			"status": false,
			"error":  "admin required",
		})
		c.Abort()
		return nil
	}
	// admins need two-step verification here too, like every /admin route
	// (19.70: posting announcements did not ask for it)
	if !TwoFactorEnabled(db, user.GetID(db)) {
		c.JSON(200, gin.H{
			"status":  false,
			"error":   "2fa_required",
			"message": ErrTwoFactorRequired.Error(),
		})
		c.Abort()
		return nil
	}

	return user
}

func RequireSubscription(c *gin.Context) *User {
	user := RequireAuth(c)
	if user == nil {
		return nil
	}

	db := utils.GetDBFromContext(c)
	if !user.IsSubscribe(db) {
		c.JSON(200, gin.H{
			"status": false,
			"error":  "subscription required",
		})
		c.Abort()
		return nil
	}

	return user
}

func RequireEnterprise(c *gin.Context) *User {
	user := RequireAuth(c)
	if user == nil {
		return nil
	}

	db := utils.GetDBFromContext(c)
	if !user.IsEnterprise(db) {
		c.JSON(200, gin.H{
			"status": false,
			"error":  "enterprise required",
		})
		c.Abort()
		return nil
	}

	return user
}

func RegisterAPI(c *gin.Context) {
	if useDeeptrain() {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  "this api is not available for deeptrain mode",
		})
		return
	}

	if globals.CloseRegistration {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  "this site is not open for registration",
		})
		return
	}

	var form RegisterForm
	if err := c.ShouldBind(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  "bad request",
		})
		return
	}

	token, gift, err := SignUp(c, form)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": true,
		"token":  token,
		"gift":   gift,
	})
}

func LoginAPI(c *gin.Context) {
	var token string
	var err error

	if useDeeptrain() {
		var form DeepLoginForm
		if err := c.ShouldBind(&form); err != nil {
			c.JSON(http.StatusOK, gin.H{
				"status": false,
				"error":  "bad request",
			})
			return
		}

		token, err = DeepLogin(c, form.Token)
	} else {
		var form LoginForm
		if err := c.ShouldBind(&form); err != nil {
			c.JSON(http.StatusOK, gin.H{
				"status": false,
				"error":  "bad request",
			})
			return
		}

		token, err = Login(c, form)
	}

	var need *TwoFactorNeeded
	if errors.As(err, &need) {
		c.JSON(http.StatusOK, gin.H{
			"status":   false,
			"need_2fa": true,
			"ticket":   need.Ticket,
		})
		return
	}

	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": true,
		"token":  token,
	})
}

func VerifyAPI(c *gin.Context) {
	var form VerifyForm
	if err := c.ShouldBind(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  "bad request",
		})
		return
	}

	if err := Verify(c, form.Email, form.Checkout); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": true,
	})
}

func ResetAPI(c *gin.Context) {
	var form ResetForm
	if err := c.ShouldBind(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  "bad request",
		})
		return
	}

	if err := Reset(c, form); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"status": true,
	})
}

func StateAPI(c *gin.Context) {
	username := utils.GetUserFromContext(c)
	c.JSON(http.StatusOK, gin.H{
		"status": len(username) != 0,
		"user":   username,
		"admin":  utils.GetAdminFromContext(c),
	})
}

func UserInfoAPI(c *gin.Context) {
	user := GetUserByCtx(c)
	if user == nil {
		return
	}

	db := utils.GetDBFromContext(c)
	if info, err := user.GetUserInfo(db); err == nil {
		c.JSON(200, gin.H{
			"status": true,
			"data":   info,
		})
	} else {
		c.JSON(200, gin.H{
			"status": false,
			"error":  err.Error(),
		})
	}
}

func IndexAPI(c *gin.Context) {
	username := utils.GetUserFromContext(c)

	c.JSON(http.StatusOK, gin.H{
		"status": true,
		"auth":   len(username) != 0,
		"method": c.Request.Method,
	})
}

func KeyAPI(c *gin.Context) {
	user := GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  "user not found",
		})
		return
	}

	db := utils.GetDBFromContext(c)
	c.JSON(http.StatusOK, gin.H{
		"status": true,
		"key":    user.GetApiKey(db),
		// false: the account has not topped up yet, so its keys cannot
		// spend points (risk control, 19.57)
		"api_ready": CanUseAPI(db, user),
	})
}

func ResetKeyAPI(c *gin.Context) {
	user := GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  "user not found",
		})
		return
	}

	if key, err := user.ResetApiKey(utils.GetDBFromContext(c)); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"status": false,
			"error":  err.Error(),
		})
	} else {
		c.JSON(http.StatusOK, gin.H{
			"status": true,
			"key":    key,
		})
	}
}

func PackageAPI(c *gin.Context) {
	user := GetUserByCtx(c)
	if user == nil {
		return
	}

	db := utils.GetDBFromContext(c)
	c.JSON(200, gin.H{
		"status": true,
		"data":   RefreshPackage(db, user),
	})
}

func QuotaAPI(c *gin.Context) {
	user := GetUserByCtx(c)
	if user == nil {
		return
	}

	db := utils.GetDBFromContext(c)
	c.JSON(200, gin.H{
		"status": true,
		"quota":  user.GetQuota(db),
		// held by requests that are still running; returned after they end
		"frozen": FrozenQuota(user.GetID(db)),
	})
}

func SubscriptionAPI(c *gin.Context) {
	user := GetUserByCtx(c)
	if user == nil {
		return
	}

	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)

	if disableSubscription() {
		c.JSON(200, gin.H{
			"status":        true,
			"level":         0,
			"is_subscribed": false,
			"enterprise":    false,
			"expired":       0,
			"expired_at":    "1970-01-01 00:00:00",
			"refresh":       0,
			"refresh_at":    "1970-01-01 00:00:00",
			"usage":         channel.UsageMap{},
		})
		return
	}

	c.JSON(200, gin.H{
		"status":        true,
		"level":         user.GetSubscriptionLevel(db),
		"is_subscribed": user.IsSubscribe(db),
		"enterprise":    user.IsEnterprise(db),
		"expired":       user.GetSubscriptionExpiredDay(db),
		"expired_at":    user.GetSubscriptionExpiredAt(db).Format("2006-01-02 15:04:05"),
		"refresh":       user.GetSubscriptionRefreshDay(db, cache),
		"refresh_at":    user.GetSubscriptionRefreshAt(db, cache).Format("2006-01-02 15:04:05"),
		"usage":         user.GetSubscriptionUsage(db, cache),
	})
}

func SubscribeAPI(c *gin.Context) {
	user := GetUserByCtx(c)
	if user == nil {
		return
	}

	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)
	var form SubscribeForm
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(200, gin.H{
			"status": false,
			"error":  err.Error(),
		})
		return
	}

	if form.Month <= 0 || form.Month > 999 {
		c.JSON(200, gin.H{
			"status": false,
			"error":  "invalid month range (1 ~ 999)",
		})
		return
	}

	if err := BuySubscription(db, cache, user, form.Level, form.Month); err == nil {
		c.JSON(200, gin.H{
			"status": true,
			"error":  "success",
		})
	} else {
		c.JSON(200, gin.H{
			"status": false,
			"error":  err.Error(),
		})
	}
}

func BuyAPI(c *gin.Context) {
	user := GetUserByCtx(c)
	if user == nil {
		return
	}

	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)
	var form BuyForm
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(200, gin.H{
			"status": false,
			"error":  err.Error(),
		})
		return
	}

	if form.Quota <= 0 || form.Quota > 99999 {
		c.JSON(200, gin.H{
			"status": false,
			"error":  "invalid quota range (1 ~ 99999)",
		})
		return
	}

	if err := BuyQuota(db, cache, user, form.Quota); err == nil {
		c.JSON(200, gin.H{
			"status": true,
			"error":  "success",
		})
	} else {
		c.JSON(200, gin.H{
			"status": false,
			"error":  err.Error(),
		})
	}
}

func InviteAPI(c *gin.Context) {
	user := GetUserByCtx(c)
	if user == nil {
		return
	}

	db := utils.GetDBFromContext(c)
	code := strings.TrimSpace(c.Query("code"))
	if len(code) == 0 {
		c.JSON(200, gin.H{
			"status": false,
			"error":  "invalid code",
			"quota":  0.,
		})
		return
	}

	if quota, err := user.UseInvitation(db, code); err != nil {
		c.JSON(200, gin.H{
			"status": false,
			"error":  err.Error(),
			"quota":  0.,
		})
		return
	} else {
		c.JSON(200, gin.H{
			"status": true,
			"error":  "success",
			"quota":  quota,
		})
	}
}

func RedeemAPI(c *gin.Context) {
	user := GetUserByCtx(c)
	if user == nil {
		return
	}

	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)
	code := strings.TrimSpace(c.Query("code"))
	if len(code) == 0 {
		c.JSON(200, gin.H{
			"status": false,
			"error":  "invalid code",
			"quota":  0.,
		})
		return
	}

	if quota, err := user.UseRedeem(db, cache, code); err != nil {
		c.JSON(200, gin.H{
			"status": false,
			"error":  err.Error(),
			"quota":  0.,
		})
		return
	} else {
		c.JSON(200, gin.H{
			"status": true,
			"error":  "success",
			"quota":  quota,
		})
	}
}

// PrivacyStatusAPI tells the website whether the account agreed to the
// current privacy policy (accounts from before it are asked once).
func PrivacyStatusAPI(c *gin.Context) {
	user := GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "user not found"})
		return
	}
	db := utils.GetDBFromContext(c)
	c.JSON(http.StatusOK, gin.H{
		"status":  true,
		"version": PrivacyVersion,
		"agreed":  HasConsent(db, user.GetID(db)),
	})
}

// PrivacyAgreeAPI records the agreement of an account (both ticks).
func PrivacyAgreeAPI(c *gin.Context) {
	user := GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "user not found"})
		return
	}
	var form struct {
		Terms       bool `json:"terms"`
		CrossBorder bool `json:"cross_border"`
	}
	if err := c.ShouldBindJSON(&form); err != nil || !form.Terms || !form.CrossBorder {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": ErrConsentRequired.Error()})
		return
	}
	db := utils.GetDBFromContext(c)
	if err := RecordConsent(db, user.GetID(db), c.ClientIP()); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "version": PrivacyVersion})
}

// DeleteAccountAPI deletes the account (self-service, website login only:
// API keys cannot reach this path).
func DeleteAccountAPI(c *gin.Context) {
	user := GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "user not found"})
		return
	}
	var form struct {
		Password string `json:"password"`
		Confirm  string `json:"confirm"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "bad request"})
		return
	}
	if err := DeleteAccount(utils.GetDBFromContext(c), utils.GetCacheFromContext(c), user, form.Password, form.Confirm); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}

// LoginTwoFactorAPI finishes a login with the code (19.61).
func LoginTwoFactorAPI(c *gin.Context) {
	var form struct {
		Ticket string `json:"ticket"`
		Code   string `json:"code"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "bad request"})
		return
	}
	token, err := LoginTwoFactor(utils.GetDBFromContext(c), utils.GetCacheFromContext(c), form.Ticket, form.Code)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "token": token})
}

// TwoFactorStatusAPI: whether the account uses it, and whether it must (admins).
func TwoFactorStatusAPI(c *gin.Context) {
	user := GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "user not found"})
		return
	}
	db := utils.GetDBFromContext(c)
	id := user.GetID(db)
	c.JSON(http.StatusOK, gin.H{
		"status":       true,
		"enabled":      TwoFactorEnabled(db, id),
		"required":     user.IsAdmin(db),
		"backups_left": TwoFactorBackupsLeft(db, id),
	})
}

// TwoFactorSetupAPI makes a new secret and its QR code link.
func TwoFactorSetupAPI(c *gin.Context) {
	user := GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "user not found"})
		return
	}
	db := utils.GetDBFromContext(c)
	secret, uri, err := TwoFactorSetup(db, user.GetID(db), user.Username)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "secret": secret, "uri": uri})
}

// TwoFactorEnableAPI turns it on with the first code and returns the
// backup codes (shown once).
func TwoFactorEnableAPI(c *gin.Context) {
	user := GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "user not found"})
		return
	}
	var form struct {
		Code string `json:"code"`
	}
	_ = c.ShouldBindJSON(&form)
	db := utils.GetDBFromContext(c)
	codes, err := TwoFactorEnable(db, user.GetID(db), form.Code)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	// logins made before no longer work (19.71); this one gets a new token
	ForgetUser(utils.GetCacheFromContext(c), user.Username)
	token, _ := user.GenerateTokenSafe(db)
	c.JSON(http.StatusOK, gin.H{"status": true, "backup_codes": codes, "token": token})
}

// TwoFactorDisableAPI turns it off (password and a code; not for admins).
func TwoFactorDisableAPI(c *gin.Context) {
	user := GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "user not found"})
		return
	}
	var form struct {
		Password string `json:"password"`
		Code     string `json:"code"`
	}
	_ = c.ShouldBindJSON(&form)
	if err := TwoFactorDisable(utils.GetDBFromContext(c), utils.GetCacheFromContext(c), user, form.Password, form.Code); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	ForgetUser(utils.GetCacheFromContext(c), user.Username)
	c.JSON(http.StatusOK, gin.H{"status": true})
}
