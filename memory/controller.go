package memory

import (
	"chat/auth"
	"chat/utils"
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

func Register(app *gin.RouterGroup) {
	app.GET("/memory/info", InfoAPI)
	app.POST("/memory/add", AddAPI)
	app.POST("/memory/update", UpdateAPI)
	app.POST("/memory/delete", DeleteAPI)
	app.POST("/memory/clear", ClearAPI)
	app.POST("/memory/settings", SettingsAPI)

	app.GET("/admin/memory/config", AdminConfigAPI)
	app.POST("/admin/memory/config", AdminUpdateConfigAPI)
}

func fail(c *gin.Context, err error) {
	c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
}

// sessionUserID returns the logged-in website user; API keys cannot read or
// change memory.
func sessionUserID(c *gin.Context) int64 {
	user := auth.GetUserByCtx(c)
	if user == nil {
		return 0
	}
	if c.GetString("agent") != "token" {
		fail(c, errors.New("please use the website"))
		return 0
	}
	id := user.GetID(utils.GetDBFromContext(c))
	if id <= 0 {
		fail(c, errors.New("user not found"))
	}
	return id
}

// KeyMemory is a sub-key that keeps its own memory (or still has notes).
type KeyMemory struct {
	Id   int64  `json:"id"`
	Name string `json:"name"`
	Mode int    `json:"mode"`
}

func keysWithMemory(db *sql.DB, userID int64) ([]KeyMemory, error) {
	rows, err := db.Query(pre(`SELECT id, name, memory_mode FROM api_token WHERE user_id = ?
		AND (memory_mode = ? OR id IN (SELECT token_id FROM user_memory WHERE user_id = ?)) ORDER BY id`),
		userID, KeyMemoryOwn, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []KeyMemory{}
	for rows.Next() {
		var k KeyMemory
		if err := rows.Scan(&k.Id, &k.Name, &k.Mode); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

// validScope accepts the account memory (0) and the user's own keys.
func validScope(db *sql.DB, userID, scope int64) bool {
	if scope == 0 {
		return true
	}
	var owner int64
	err := db.QueryRow(pre(`SELECT user_id FROM api_token WHERE id = ?`), scope).Scan(&owner)
	return err == nil && owner == userID
}

func InfoAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	db := utils.GetDBFromContext(c)
	scope, _ := strconv.ParseInt(c.DefaultQuery("scope", "0"), 10, 64)
	if !validScope(db, userID, scope) {
		fail(c, errors.New("invalid memory"))
		return
	}
	notes, err := List(db, userID, scope)
	if err != nil {
		fail(c, err)
		return
	}
	keys, err := keysWithMemory(db, userID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": gin.H{
		"settings":     GetSettings(db, userID),
		"site_enabled": !GetConfig().Disabled,
		"site_auto":    !GetConfig().Disabled && !GetConfig().AutoOff,
		"site_recall":  !GetConfig().Disabled && !GetConfig().RecallOff,
		"scope":        scope,
		"notes":        notes,
		"keys":         keys,
		"max_notes":    MaxNotes,
		"max_length":   MaxNoteRunes,
	}})
}

func AddAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	var form struct {
		Scope   int64  `json:"scope"`
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	db := utils.GetDBFromContext(c)
	if !validScope(db, userID, form.Scope) {
		fail(c, errors.New("invalid memory"))
		return
	}
	note, err := Add(db, userID, form.Scope, form.Content)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": note})
}

func UpdateAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	var form struct {
		Id      int64  `json:"id"`
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	if err := Update(utils.GetDBFromContext(c), userID, form.Id, form.Content); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}

func DeleteAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	var form struct {
		Id int64 `json:"id"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	if err := Delete(utils.GetDBFromContext(c), userID, form.Id); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}

func ClearAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	var form struct {
		Scope int64 `json:"scope"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	db := utils.GetDBFromContext(c)
	if !validScope(db, userID, form.Scope) {
		fail(c, errors.New("invalid memory"))
		return
	}
	if err := Clear(db, userID, form.Scope); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}

// SettingsAPI changes the switches that are sent; others stay as they are.
func SettingsAPI(c *gin.Context) {
	userID := sessionUserID(c)
	if userID == 0 {
		return
	}
	var form struct {
		Enabled    *bool `json:"enabled"`
		MainKey    *bool `json:"main_key"`
		NoticeSeen *bool `json:"notice_seen"`
		Auto       *bool `json:"auto"`
		Recall     *bool `json:"recall"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		fail(c, errors.New("invalid request"))
		return
	}
	db := utils.GetDBFromContext(c)
	s := GetSettings(db, userID)
	if form.Enabled != nil {
		s.Enabled = *form.Enabled
	}
	if form.MainKey != nil {
		s.MainKey = *form.MainKey
	}
	if form.NoticeSeen != nil {
		s.NoticeSeen = *form.NoticeSeen
	}
	if form.Auto != nil {
		s.Auto = *form.Auto
	}
	if form.Recall != nil {
		if s.Recall && !*form.Recall {
			// turning it off deletes the index of past conversations
			_, _ = db.Exec(pre(`DELETE FROM conversation_chunk WHERE user_id = ?`), userID)
		}
		s.Recall = *form.Recall
	}
	if err := SaveSettings(db, userID, s); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": s})
}

func AdminConfigAPI(c *gin.Context) {
	conf := GetConfig()
	if conf.ExcludedModels == nil {
		conf.ExcludedModels = []string{}
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": conf})
}

func AdminUpdateConfigAPI(c *gin.Context) {
	var conf Config
	if err := c.ShouldBindJSON(&conf); err != nil {
		fail(c, errors.New("invalid settings"))
		return
	}
	if err := SaveConfig(conf); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}
