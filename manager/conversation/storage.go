package conversation

import (
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

func (c *Conversation) SaveConversation(db *sql.DB) bool {
	if c.UserID == -1 || c.ephemeral {
		// anonymous request, or an incognito conversation (19.105)
		return true
	}

	// big pictures go to files, the message keeps a reference (19.79)
	data := utils.ToJson(storedMessages(c.UserID, c.GetMessage()))
	var taskID sql.NullString
	if c.TaskID != "" {
		taskID = sql.NullString{String: c.TaskID, Valid: true}
	}

	// updated_at: the last time the conversation changed, for the
	// auto-delete of old conversations (19.105: it kept the creation time)
	now := time.Now().Format("2006-01-02 15:04:05")
	var err error
	if c.stored {
		// already in the database: update it (a conversation deleted while
		// an answer was being written stays deleted), and keep its name
		// unless it was set here
		if c.renamed {
			_, err = globals.ExecDb(db, `UPDATE conversation SET conversation_name = ?, data = ?, task_id = ?, updated_at = ? WHERE user_id = ? AND conversation_id = ?`,
				c.Name, data, taskID, now, c.UserID, c.Id)
		} else {
			_, err = globals.ExecDb(db, `UPDATE conversation SET data = ?, task_id = ?, updated_at = ? WHERE user_id = ? AND conversation_id = ?`,
				data, taskID, now, c.UserID, c.Id)
		}
	} else {
		_, err = globals.ExecDb(db, `
			INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model, task_id, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE conversation_name = VALUES(conversation_name), data = VALUES(data), task_id = VALUES(task_id), updated_at = VALUES(updated_at)
		`, c.UserID, c.Id, c.Name, data, c.Model, taskID, now)
	}
	if err != nil {
		// not saved: what the user wrote since would be lost on reload
		globals.Warn(fmt.Sprintf("[conversation] could not save conversation %d of user %d (%d KB): %s",
			c.Id, c.UserID, len(data)>>10, err.Error()))
		return false
	}
	c.stored = true
	c.renamed = false
	return true
}

func GetConversationLengthByUserID(db *sql.DB, userId int64) int64 {
	var length int64
	err := globals.QueryRowDb(db, "SELECT MAX(conversation_id) FROM conversation WHERE user_id = ?", userId).Scan(&length)
	if err != nil || length < 0 {
		return 0
	}
	return length
}

func LoadConversation(db *sql.DB, userId int64, conversationId int64) *Conversation {
	conversation := Conversation{
		UserID: userId,
		Id:     conversationId,
	}

	var (
		data   string
		model  sql.NullString
		taskID sql.NullString
	)
	err := globals.QueryRowDb(db, `
		SELECT conversation_name, model, data, task_id FROM conversation
		WHERE user_id = ? AND conversation_id = ?
		`, userId, conversationId).Scan(&conversation.Name, &model, &data, &taskID)
	// a NullString reads the model from MySQL and SQLite alike (an
	// interface{} only matched MySQL's []byte: SQLite gave every
	// conversation the placeholder model)
	if model.Valid && model.String != "" {
		conversation.Model = model.String
	} else {
		conversation.Model = globals.GPT3Turbo
	}

	if taskID.Valid {
		conversation.TaskID = taskID.String
	}

	if err != nil {
		return nil
	}

	conversation.Message, err = utils.Unmarshal[[]globals.Message]([]byte(data))
	if err != nil {
		return nil
	}
	loadMediaMessages(userId, conversation.Message) // pictures kept as files (19.79)
	conversation.stored = true

	return &conversation
}

// ConversationPageSize: the conversations the sidebar loads at a time.
const ConversationPageSize = 100

// LoadConversationList returns the newest conversations of a user, from
// offset (newest first, the pinned ones before the others), at most limit
// of them; with query, only those whose name or messages contain it (19.80:
// the name only), with a short excerpt of where the messages matched. The
// sidebar used to get the newest 100 and no way to reach older ones.
func LoadConversationList(db *sql.DB, userId int64, offset, limit int, query string) []Conversation {
	conversationList := make([]Conversation, 0)
	if limit <= 0 || limit > 1000 {
		limit = ConversationPageSize
	}
	if offset < 0 {
		offset = 0
	}
	where := "c.user_id = ?"
	args := []interface{}{userId}
	columns := "c.conversation_id, c.conversation_name, p.conversation_id IS NOT NULL"
	if query = strings.TrimSpace(query); query != "" {
		if r := []rune(query); len(r) > 50 {
			query = string(r[:50])
		}
		// "!" escapes the wildcards (the same in MySQL and SQLite)
		escaped := "%" + strings.NewReplacer(`!`, `!!`, `%`, `!%`, `_`, `!_`).Replace(query) + "%"
		where += ` AND (c.conversation_name LIKE ? ESCAPE '!' OR c.data LIKE ? ESCAPE '!')`
		args = append(args, escaped, escaped)
		columns += ", c.data"
	}
	args = append(args, limit, offset)
	rows, err := globals.QueryDb(db, `
			SELECT `+columns+` FROM conversation c
			LEFT JOIN conversation_pin p ON p.user_id = c.user_id AND p.conversation_id = c.conversation_id
			WHERE `+where+`
			ORDER BY (p.conversation_id IS NULL), p.pinned_at DESC, c.conversation_id DESC LIMIT ? OFFSET ?
	`, args...)
	if err != nil {
		return conversationList
	}
	defer rows.Close()

	for rows.Next() {
		var conversation Conversation
		var name sql.NullString
		var data sql.NullString
		dest := []interface{}{&conversation.Id, &name, &conversation.Pinned}
		if query != "" {
			dest = append(dest, &data)
		}
		if err := rows.Scan(dest...); err != nil {
			continue
		}
		conversation.Name = name.String
		if query != "" {
			snippet, found := searchSnippet(data.String, query)
			if !found && !strings.Contains(strings.ToLower(conversation.Name), strings.ToLower(query)) {
				continue // matched only inside a picture, a reference or the JSON
			}
			conversation.Snippet = snippet
		}
		conversationList = append(conversationList, conversation)
	}

	return conversationList
}

// searchSnippet finds query in the text of stored messages (pictures and
// references left out) and returns about 40 characters around it.
func searchSnippet(data, query string) (string, bool) {
	messages, err := utils.Unmarshal[[]globals.Message]([]byte(data))
	if err != nil {
		return "", false
	}
	needle := []rune(strings.ToLower(query))
	for _, m := range messages {
		if m.Role == globals.System {
			continue
		}
		text := []rune(readableText(m.Content))
		lower := []rune(strings.ToLower(string(text)))
		if len(lower) != len(text) {
			text = lower // a letter whose lower case is longer: show it lowered
		}
		i := runeIndex(lower, needle)
		if i < 0 {
			continue
		}
		from, to := i-16, i+len(needle)+24
		if from < 0 {
			from = 0
		}
		if to > len(text) {
			to = len(text)
		}
		snippet := strings.Join(strings.Fields(string(text[from:to])), " ")
		if from > 0 {
			snippet = "…" + snippet
		}
		if to < len(text) {
			snippet += "…"
		}
		return snippet, true
	}
	return "", false
}

// readableText leaves pictures and picture references out of a message.
func readableText(content string) string {
	if strings.Contains(content, "data:image/") {
		var b strings.Builder
		last := 0
		for _, image := range findDataImages(content) {
			b.WriteString(content[last:image.start])
			last = image.end
		}
		b.WriteString(content[last:])
		content = b.String()
	}
	return mediaRefPattern.ReplaceAllString(content, "")
}

func runeIndex(haystack, needle []rune) int {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return -1
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// PinConversation pins (or unpins) a conversation of the user.
func PinConversation(db *sql.DB, userID, conversationID int64, pinned bool) error {
	if !pinned {
		_, err := globals.ExecDb(db, `DELETE FROM conversation_pin WHERE user_id = ? AND conversation_id = ?`, userID, conversationID)
		return err
	}
	if !Exists(db, userID, conversationID) {
		return fmt.Errorf("conversation not found")
	}
	var one int
	if globals.QueryRowDb(db, `SELECT 1 FROM conversation_pin WHERE user_id = ? AND conversation_id = ?`, userID, conversationID).Scan(&one) == nil {
		return nil
	}
	_, err := globals.ExecDb(db, `INSERT INTO conversation_pin (user_id, conversation_id, pinned_at) VALUES (?, ?, ?)`,
		userID, conversationID, time.Now().Format("2006-01-02 15:04:05.000"))
	return err
}

func (c *Conversation) DeleteConversation(db *sql.DB) bool {
	// the stored PDFs it uses (read from the database: c may not be loaded)
	var refs []globals.FileRef
	var pictures map[string]string
	var data sql.NullString
	if globals.QueryRowDb(db, "SELECT data FROM conversation WHERE user_id = ? AND conversation_id = ?", c.UserID, c.Id).Scan(&data) == nil && data.Valid {
		if messages, err := utils.Unmarshal[[]globals.Message]([]byte(data.String)); err == nil {
			refs = messageRefs(messages)
		}
		pictures = mediaRefs(data.String)
	}
	_, err := globals.ExecDb(db, "DELETE FROM conversation WHERE user_id = ? AND conversation_id = ?", c.UserID, c.Id)
	if err != nil {
		return false
	}
	removeFiles(db, c.UserID, refs)
	removeUnusedMedia(db, c.UserID, pictures)
	_, _ = globals.ExecDb(db, "DELETE FROM conversation_pin WHERE user_id = ? AND conversation_id = ?", c.UserID, c.Id)
	DeleteMemoryOf(db, c.UserID, c.Id)
	deleteSharingOf(db, c.UserID, c.Id)
	media.forget(c.UserID, c.Id)
	return true
}

func (c *Conversation) RenameConversation(db *sql.DB, name string) bool {
	_, err := globals.ExecDb(db, "UPDATE conversation SET conversation_name = ? WHERE user_id = ? AND conversation_id = ?", name, c.UserID, c.Id)
	if err != nil {
		return false
	}
	return true
}

func DeleteAllConversations(db *sql.DB, user auth.User) error {
	_, err := globals.ExecDb(db, "DELETE FROM conversation WHERE user_id = ?", user.GetID(db))
	if err == nil {
		DeleteMemoryOf(db, user.GetID(db), -1)
		deleteSharingOf(db, user.GetID(db), -1)
		media.forget(user.GetID(db), -1)
		RemoveAllFiles(user.GetID(db))
		RemoveAllMedia(user.GetID(db))
		_, _ = globals.ExecDb(db, "DELETE FROM conversation_pin WHERE user_id = ?", user.GetID(db))
	}
	return err
}
