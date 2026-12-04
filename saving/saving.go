// Package saving keeps a user's account-level saving switches (the chat
// page's own saving settings travel with each message instead).
package saving

import (
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"net/http"

	"github.com/gin-gonic/gin"
)

// Settings: LongCache lets a conversation or agent that comes back after a
// pause of 5-60 minutes be cached for an hour (Claude models; website and
// API). On unless the user turns it off.
type Settings struct {
	LongCache bool `json:"long_cache"`
}

func Get(db *sql.DB, userID int64) Settings {
	s := Settings{LongCache: true}
	var off bool
	if db != nil && userID > 0 && globals.QueryRowDb(db, `SELECT long_cache_off FROM user_saving WHERE user_id = ?`, userID).Scan(&off) == nil {
		s.LongCache = !off
	}
	return s
}

// LongCache reports the user's long cache switch.
func LongCache(db *sql.DB, userID int64) bool { return Get(db, userID).LongCache }

func Save(db *sql.DB, userID int64, s Settings) error {
	res, err := globals.ExecDb(db, `UPDATE user_saving SET long_cache_off = ? WHERE user_id = ?`, !s.LongCache, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = globals.ExecDb(db, `INSERT INTO user_saving (user_id, long_cache_off) VALUES (?, ?)`, userID, !s.LongCache)
	if err != nil && Get(db, userID) == s {
		return nil
	}
	return err
}

func Register(app *gin.RouterGroup) {
	app.GET("/saving/settings", SettingsAPI)
	app.POST("/saving/settings", UpdateSettingsAPI)
}

// sessionUserID is the logged-in website user (0 after writing an error).
func sessionUserID(c *gin.Context) int64 {
	user := auth.GetUserByCtx(c)
	if user == nil || c.GetString("agent") != "token" {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "please use the website"})
		return 0
	}
	id := user.GetID(utils.GetDBFromContext(c))
	if id <= 0 {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "user not found"})
	}
	return id
}

func SettingsAPI(c *gin.Context) {
	if id := sessionUserID(c); id > 0 {
		c.JSON(http.StatusOK, gin.H{"status": true, "data": Get(utils.GetDBFromContext(c), id)})
	}
}

func UpdateSettingsAPI(c *gin.Context) {
	id := sessionUserID(c)
	if id == 0 {
		return
	}
	var form struct {
		LongCache *bool `json:"long_cache"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "invalid request"})
		return
	}
	db := utils.GetDBFromContext(c)
	s := Get(db, id)
	if form.LongCache != nil {
		s.LongCache = *form.LongCache
	}
	if err := Save(db, id, s); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": s})
}
