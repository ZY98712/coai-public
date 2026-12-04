package conversation

import (
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// Auto-delete of old conversations (19.105): a user picks a number of days;
// a conversation with no new message for that long is deleted, with its
// pictures, files, memory and share link. Pinned conversations are kept.
// Counting starts when the setting is turned on or changed, so turning it
// on never deletes anything at once.

// RetentionChoices are the day counts offered (0 = off).
var RetentionChoices = map[int]bool{0: true, 7: true, 30: true, 90: true, 180: true, 365: true}

const retentionTimeLayout = "2006-01-02 15:04:05"

// GetRetention is the user's setting: days (0 = off) and when it was set.
func GetRetention(db *sql.DB, userID int64) (days int, since string) {
	_ = globals.QueryRowDb(db, `SELECT days, since FROM conversation_retention WHERE user_id = ?`, userID).Scan(&days, &since)
	return days, since
}

// SetRetention stores the setting; counting starts now.
func SetRetention(db *sql.DB, userID int64, days int) error {
	if !RetentionChoices[days] {
		return fmt.Errorf("days must be one of 0, 7, 30, 90, 180, 365")
	}
	now := time.Now().Format(retentionTimeLayout)
	res, err := globals.ExecDb(db, `UPDATE conversation_retention SET days = ?, since = ? WHERE user_id = ?`, days, now, userID)
	if err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			return nil
		}
	}
	_, err = globals.ExecDb(db, `INSERT INTO conversation_retention (user_id, days, since) VALUES (?, ?, ?)`, userID, days, now)
	return err
}

// expiredConversations lists, for one user, the conversations to delete at
// time now (at most limit).
func expiredConversations(db *sql.DB, userID int64, days int, since string, now time.Time, limit int) []int64 {
	cutoff := now.AddDate(0, 0, -days).Format(retentionTimeLayout)
	if days <= 0 || since > cutoff {
		return nil // off, or not on for that many days yet
	}
	rows, err := globals.QueryDb(db, `
		SELECT c.conversation_id FROM conversation c
		LEFT JOIN conversation_pin p ON p.user_id = c.user_id AND p.conversation_id = c.conversation_id
		WHERE c.user_id = ? AND p.conversation_id IS NULL AND c.updated_at < ?
		ORDER BY c.updated_at LIMIT ?`, userID, cutoff, limit)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// CleanExpiredConversations deletes the old conversations of every user who
// turned the setting on, and returns how many went.
func CleanExpiredConversations(db *sql.DB, now time.Time) int {
	rows, err := globals.QueryDb(db, `SELECT user_id, days, since FROM conversation_retention WHERE days > 0`)
	if err != nil {
		return 0
	}
	type setting struct {
		user  int64
		days  int
		since string
	}
	var settings []setting
	for rows.Next() {
		var s setting
		if rows.Scan(&s.user, &s.days, &s.since) == nil {
			settings = append(settings, s)
		}
	}
	rows.Close()

	deleted := 0
	for _, s := range settings {
		for _, id := range expiredConversations(db, s.user, s.days, s.since, now, 500) {
			c := &Conversation{UserID: s.user, Id: id}
			if c.DeleteConversation(db) {
				deleted++
			}
		}
	}
	if deleted > 0 {
		globals.Info(fmt.Sprintf("[conversation] auto-delete removed %d old conversations", deleted))
	}
	return deleted
}

// RunRetention runs the auto-delete every hour.
func RunRetention(db *sql.DB) {
	time.Sleep(2 * time.Minute)
	for {
		func() {
			defer func() { _ = recover() }()
			CleanExpiredConversations(db, time.Now())
		}()
		time.Sleep(time.Hour)
	}
}

// RetentionAPI: GET shows the setting, POST {"days": 30} changes it.
func RetentionAPI(c *gin.Context) {
	user := auth.GetUserByCtx(c)
	if user == nil {
		return
	}
	db := utils.GetDBFromContext(c)
	if c.Request.Method == http.MethodPost {
		var form struct {
			Days int `json:"days"`
		}
		if err := c.ShouldBindJSON(&form); err != nil {
			c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
			return
		}
		if err := SetRetention(db, user.GetID(db), form.Days); err != nil {
			c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
			return
		}
	}
	days, since := GetRetention(db, user.GetID(db))
	c.JSON(http.StatusOK, gin.H{"status": true, "days": days, "since": since})
}
