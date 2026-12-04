package conversation

import (
	"chat/globals"
	"chat/utils"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gin-gonic/gin"
)

// Admin side of the picture files (19.79): the switch, how much is stored
// where, and moving the pictures of old conversations out of the database.
// Before a conversation is changed its original text is copied to
// conversation_media_backup, so nothing is lost if a file goes missing; the
// admin deletes that copy once the pictures show fine (the database only
// gets smaller then).

const mediaBackupTable = `CREATE TABLE IF NOT EXISTS conversation_media_backup (
	row_id INT PRIMARY KEY,
	user_id INT NOT NULL,
	conversation_id INT NOT NULL,
	data LONGTEXT,
	created_at VARCHAR(32) NOT NULL
)`

func ensureMediaBackupTable(db *sql.DB) error {
	_, err := globals.ExecDb(db, mediaBackupTable)
	return err
}

// MediaStats is what the admin card shows.
type MediaStats struct {
	Enabled             bool  `json:"enabled"`
	Conversations       int   `json:"conversations"`
	ConversationBytes   int64 `json:"conversation_bytes"`
	InlineConversations int   `json:"inline_conversations"` // still holding pictures in the text
	InlineBytes         int64 `json:"inline_bytes"`
	Files               int   `json:"files"`
	FileBytes           int64 `json:"file_bytes"`
	BackupRows          int   `json:"backup_rows"`
	BackupBytes         int64 `json:"backup_bytes"`
}

func mediaStats(db *sql.DB) MediaStats {
	s := MediaStats{Enabled: MediaFilesEnabled()}
	_ = globals.QueryRowDb(db, `SELECT COUNT(*), COALESCE(SUM(LENGTH(data)), 0) FROM conversation`).
		Scan(&s.Conversations, &s.ConversationBytes)
	_ = globals.QueryRowDb(db, `SELECT COUNT(*), COALESCE(SUM(LENGTH(data)), 0) FROM conversation WHERE data LIKE ?`, "%data:image/%").
		Scan(&s.InlineConversations, &s.InlineBytes)
	if ensureMediaBackupTable(db) == nil {
		_ = globals.QueryRowDb(db, `SELECT COUNT(*), COALESCE(SUM(LENGTH(data)), 0) FROM conversation_media_backup`).
			Scan(&s.BackupRows, &s.BackupBytes)
	}
	_ = filepath.WalkDir(filepath.Join("storage", "media"), func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if info, err := d.Info(); err == nil {
				s.Files++
				s.FileBytes += info.Size()
			}
		}
		return nil
	})
	return s
}

// MediaAdminAPI: GET /admin/media
func MediaAdminAPI(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": true, "data": mediaStats(utils.GetDBFromContext(c))})
}

// MediaConfigAPI: POST /admin/media/config {"enabled": bool}
func MediaConfigAPI(c *gin.Context) {
	var form struct {
		Enabled bool `json:"enabled"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	if err := utils.SaveConfig("storage", map[string]interface{}{"mediafiles": form.Enabled}); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	globals.Info(fmt.Sprintf("[media] pictures as files: %v", form.Enabled))
	c.JSON(http.StatusOK, gin.H{"status": true, "data": mediaStats(utils.GetDBFromContext(c))})
}

// MigrateResult reports one round of moving old pictures.
type MigrateResult struct {
	After     int64 `json:"after"` // the last conversation row looked at
	Done      bool  `json:"done"`
	Migrated  int   `json:"migrated"` // conversations changed
	Pictures  int   `json:"pictures"` // pictures moved to files
	Failed    int   `json:"failed"`   // conversations that could not be changed
	BytesFrom int64 `json:"bytes_from"`
	BytesTo   int64 `json:"bytes_to"`
}

// migrateMedia moves the pictures of the conversations after row `after`
// to files, for at most `budget` of time.
func migrateMedia(db *sql.DB, after int64, budget time.Duration) (MigrateResult, error) {
	result := MigrateResult{After: after}
	if err := ensureMediaBackupTable(db); err != nil {
		return result, err
	}
	deadline := time.Now().Add(budget)
	for time.Now().Before(deadline) {
		var id, userID, conversationID int64
		var data string
		err := globals.QueryRowDb(db, `SELECT id, user_id, conversation_id, data FROM conversation
			WHERE id > ? AND data LIKE ? ORDER BY id LIMIT 1`, result.After, "%data:image/%").
			Scan(&id, &userID, &conversationID, &data)
		if err == sql.ErrNoRows {
			result.Done = true
			return result, nil
		} else if err != nil {
			return result, err
		}
		result.After = id

		messages, err := utils.Unmarshal[[]globals.Message]([]byte(data))
		if err != nil {
			result.Failed++
			continue
		}
		budgetBytes := maxStoredMediaBytes - mediaDirBytes(userID)
		moved := 0
		for i := range messages {
			content, n := storeMediaText(userID, messages[i].Content, &budgetBytes)
			messages[i].Content = content
			moved += n
		}
		if moved == 0 {
			continue // only small or unusual pictures: they stay inline
		}
		updated := utils.ToJson(messages)

		var one int
		if globals.QueryRowDb(db, `SELECT 1 FROM conversation_media_backup WHERE row_id = ?`, id).Scan(&one) != nil {
			if _, err := globals.ExecDb(db, `INSERT INTO conversation_media_backup (row_id, user_id, conversation_id, data, created_at) VALUES (?, ?, ?, ?, ?)`,
				id, userID, conversationID, data, time.Now().Format("2006-01-02 15:04:05")); err != nil {
				globals.Warn(fmt.Sprintf("[media] cannot back up conversation row %d: %s", id, err.Error()))
				result.Failed++
				continue
			}
		}
		// only if nobody changed it meanwhile (an answer being saved)
		res, err := globals.ExecDb(db, `UPDATE conversation SET data = ? WHERE id = ? AND data = ?`, updated, id, data)
		if err != nil {
			result.Failed++
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			result.Failed++
			continue
		}
		media.forget(userID, conversationID)
		result.Migrated++
		result.Pictures += moved
		result.BytesFrom += int64(len(data))
		result.BytesTo += int64(len(updated))
	}
	return result, nil
}

// MediaMigrateAPI: POST /admin/media/migrate {"after": row id}. Called
// again with the returned "after" until "done".
func MediaMigrateAPI(c *gin.Context) {
	var form struct {
		After int64 `json:"after"`
	}
	_ = c.ShouldBindJSON(&form)
	if !MediaFilesEnabled() {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "pictures as files is turned off"})
		return
	}
	result, err := migrateMedia(utils.GetDBFromContext(c), form.After, 20*time.Second)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error(), "data": result})
		return
	}
	globals.Info(fmt.Sprintf("[media] moved %d pictures of %d conversations to files (%d KB -> %d KB, %d failed)",
		result.Pictures, result.Migrated, result.BytesFrom>>10, result.BytesTo>>10, result.Failed))
	c.JSON(http.StatusOK, gin.H{"status": true, "data": result})
}

// MediaBackupDeleteAPI: POST /admin/media/backup/delete — removes the copies
// kept by the migration.
func MediaBackupDeleteAPI(c *gin.Context) {
	db := utils.GetDBFromContext(c)
	if err := ensureMediaBackupTable(db); err == nil {
		if _, err := globals.ExecDb(db, `DELETE FROM conversation_media_backup`); err != nil {
			c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": mediaStats(db)})
}
