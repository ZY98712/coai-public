package auth

import (
	"chat/globals"
	"chat/utils"
	"database/sql"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// Backup lines for Claude (19.64, decided by the site owner): when the
// Claude API fails, a Claude request can be answered by the same model on
// Amazon Bedrock or Google Vertex AI, at the same price. Each account can
// turn this off (on by default); it applies to the website and API keys.

// CreateRouteTable is called at startup.
func CreateRouteTable(db *sql.DB) {
	if _, err := globals.ExecDb(db, `
		CREATE TABLE IF NOT EXISTS user_route (
		  user_id INT PRIMARY KEY,
		  no_backup BOOLEAN NOT NULL DEFAULT FALSE,
		  updated_at DATETIME
		)`); err != nil {
		fmt.Println(err)
	}
}

type routeEntry struct {
	allowed bool
	at      time.Time
}

var routeCache sync.Map // user id -> routeEntry (a minute)

// BackupAllowed tells whether the account lets Claude requests go to the
// backup lines (true unless turned off).
func BackupAllowed(db *sql.DB, userID int64) bool {
	if db == nil || userID <= 0 {
		return true
	}
	if v, ok := routeCache.Load(userID); ok {
		if e := v.(routeEntry); time.Since(e.at) < time.Minute {
			return e.allowed
		}
	}
	var off sql.NullBool
	_ = globals.QueryRowDb(db, `SELECT no_backup FROM user_route WHERE user_id = ?`, userID).Scan(&off)
	allowed := !(off.Valid && off.Bool)
	routeCache.Store(userID, routeEntry{allowed: allowed, at: time.Now()})
	return allowed
}

// SetBackupAllowed saves the account's choice.
func SetBackupAllowed(db *sql.DB, userID int64, allowed bool) error {
	if userID <= 0 {
		return fmt.Errorf("user not found")
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	res, err := globals.ExecDb(db, `UPDATE user_route SET no_backup = ?, updated_at = ? WHERE user_id = ?`, !allowed, now, userID)
	if err == nil {
		if n, _ := res.RowsAffected(); n == 0 {
			_, err = globals.ExecDb(db, `INSERT INTO user_route (user_id, no_backup, updated_at) VALUES (?, ?, ?)`, userID, !allowed, now)
		}
	}
	if err == nil {
		routeCache.Store(userID, routeEntry{allowed: allowed, at: time.Now()})
	}
	return err
}

// RouteSettingsAPI: GET /route/settings
func RouteSettingsAPI(c *gin.Context) {
	user := RequireAuth(c)
	if user == nil {
		return
	}
	db := utils.GetDBFromContext(c)
	c.JSON(http.StatusOK, gin.H{"status": true, "backup": BackupAllowed(db, user.GetID(db))})
}

// SaveRouteSettingsAPI: POST /route/settings {"backup": bool}
func SaveRouteSettingsAPI(c *gin.Context) {
	user := RequireAuth(c)
	if user == nil {
		return
	}
	var form struct {
		Backup *bool `json:"backup"`
	}
	if err := c.ShouldBindJSON(&form); err != nil || form.Backup == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "invalid request"})
		return
	}
	db := utils.GetDBFromContext(c)
	if err := SetBackupAllowed(db, user.GetID(db), *form.Backup); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}

// NoBackup: the account turned the backup lines off. Visitors without an
// account follow the default (on). One nil-safe place instead of a copy in
// every handler (19.67).
func NoBackup(db *sql.DB, user *User) bool {
	return user != nil && !BackupAllowed(db, user.GetID(db))
}
