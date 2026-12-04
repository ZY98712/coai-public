package notice

import (
	"chat/auth"
	"chat/utils"
	"html"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

func Register(app *gin.RouterGroup) {
	app.GET("/notice/settings", SettingsAPI)
	app.POST("/notice/settings", SaveSettingsAPI)
	app.GET("/notice/unsubscribe", UnsubscribeAPI)
}

func SettingsAPI(c *gin.Context) {
	user := auth.RequireAuth(c)
	if user == nil {
		return
	}
	db := utils.GetDBFromContext(c)
	c.JSON(http.StatusOK, gin.H{"status": true, "data": GetSettings(db, user.GetID(db))})
}

func SaveSettingsAPI(c *gin.Context) {
	user := auth.RequireAuth(c)
	if user == nil {
		return
	}
	var form Settings
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "invalid request"})
		return
	}
	db := utils.GetDBFromContext(c)
	if err := SaveSettings(db, user.GetID(db), form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}

// UnsubscribeAPI is the link in the emails: it turns that kind of email off
// without logging in (the link is signed for the account and the kind).
func UnsubscribeAPI(c *gin.Context) {
	userID, _ := strconv.ParseInt(c.Query("u"), 10, 64)
	kind := c.Query("k")
	page := func(status int, title, body string) {
		c.Header("Cache-Control", "no-store")
		c.Data(status, "text/html; charset=utf-8", []byte(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">`+
			`<meta name="viewport" content="width=device-width,initial-scale=1"><title>`+html.EscapeString(title)+`</title></head>`+
			`<body style="font-family:sans-serif;max-width:520px;margin:15vh auto;padding:0 16px;line-height:1.7;color:#222">`+
			`<h2>`+html.EscapeString(title)+`</h2><p>`+html.EscapeString(body)+`</p>`+
			`<p><a href="/account">到“账户”页查看或重新打开提醒</a></p></body></html>`))
	}
	if userID <= 0 || (kind != KindLow && kind != KindExpiry) || !validSign(userID, kind, c.Query("s")) {
		page(http.StatusBadRequest, "链接无效", "这个退订链接不完整或已经失效。可以登录网站，在“账户”页里关掉提醒邮件。")
		return
	}
	if err := setOff(utils.GetDBFromContext(c), userID, kind); err != nil {
		page(http.StatusInternalServerError, "没有退订成功", "请稍后再试，或登录网站在“账户”页里关掉。")
		return
	}
	name := "余额不足提醒"
	if kind == KindExpiry {
		name = "点卡到期提醒"
	}
	page(http.StatusOK, "已退订", "以后不会再收到“"+name+"”邮件。验证码、找回密码这类邮件不受影响。")
}
