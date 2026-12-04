package conversation

import (
	"chat/globals"
	"crypto/md5"
	"database/sql"
	"encoding/hex"
	"time"
)

// Summary of a website conversation's older messages: Text covers the first
// Upto messages, whose hash is Covered (an edited or shortened history no
// longer matches and the summary is not used).
type Summary struct {
	Upto    int
	Covered string
	Text    string
}

// CoveredHash identifies a list of messages.
func CoveredHash(messages []globals.Message) string {
	h := md5.New()
	for _, m := range messages {
		h.Write([]byte(m.Role))
		h.Write([]byte{0})
		h.Write([]byte(m.Content))
		h.Write([]byte{1})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func LoadSummary(db *sql.DB, userID, conversationID int64) *Summary {
	var s Summary
	var text sql.NullString
	err := globals.QueryRowDb(db, `SELECT upto, covered, summary FROM conversation_summary WHERE user_id = ? AND conversation_id = ?`,
		userID, conversationID).Scan(&s.Upto, &s.Covered, &text)
	if err != nil || !text.Valid || text.String == "" {
		return nil
	}
	s.Text = text.String
	return &s
}

// Valid reports whether the summary still matches the start of messages.
func (s *Summary) Valid(messages []globals.Message) bool {
	return s != nil && s.Upto > 0 && s.Upto <= len(messages) && CoveredHash(messages[:s.Upto]) == s.Covered
}

func SaveSummary(db *sql.DB, userID, conversationID int64, s Summary) error {
	if !Exists(db, userID, conversationID) {
		return nil // deleted while the summary was being written (19.71)
	}
	at := time.Now().Format("2006-01-02 15:04:05")
	res, err := globals.ExecDb(db, `UPDATE conversation_summary SET upto = ?, covered = ?, summary = ?, updated_at = ? WHERE user_id = ? AND conversation_id = ?`,
		s.Upto, s.Covered, s.Text, at, userID, conversationID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = globals.ExecDb(db, `INSERT INTO conversation_summary (user_id, conversation_id, upto, covered, summary, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		userID, conversationID, s.Upto, s.Covered, s.Text, at)
	return err
}

// DeleteMemoryOf removes the summary and the recall index of a conversation
// (all of the user's when conversationID < 0).
func DeleteMemoryOf(db *sql.DB, userID, conversationID int64) {
	if conversationID < 0 {
		_, _ = globals.ExecDb(db, `DELETE FROM conversation_summary WHERE user_id = ?`, userID)
		_, _ = globals.ExecDb(db, `DELETE FROM conversation_chunk WHERE user_id = ?`, userID)
		return
	}
	_, _ = globals.ExecDb(db, `DELETE FROM conversation_summary WHERE user_id = ? AND conversation_id = ?`, userID, conversationID)
	_, _ = globals.ExecDb(db, `DELETE FROM conversation_chunk WHERE user_id = ? AND conversation_id = ?`, userID, conversationID)
}

// Exists tells whether the conversation is still there (background memory
// work finishes after the turn; a conversation deleted meanwhile must not
// get its summary or index back, 19.71).
func Exists(db *sql.DB, userID, conversationID int64) bool {
	var one int
	return globals.QueryRowDb(db, `SELECT 1 FROM conversation WHERE user_id = ? AND conversation_id = ?`, userID, conversationID).Scan(&one) == nil
}
