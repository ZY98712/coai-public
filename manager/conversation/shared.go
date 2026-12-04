package conversation

import (
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type SharedPreviewForm struct {
	Name           string    `json:"name"`
	ConversationId int64     `json:"conversation_id"`
	Time           time.Time `json:"time"`
	Hash           string    `json:"hash"`
}

type SharedForm struct {
	Username string            `json:"username"`
	Name     string            `json:"name"`
	Messages []globals.Message `json:"messages"`
	Model    string            `json:"model"`
	Time     time.Time         `json:"time"`
}

type SharedHashForm struct {
	Id             int64 `json:"id"`
	ConversationId int64 `json:"conversation_id"`
	Refs           []int `json:"refs"`
}

func GetRef(refs []int) (result string) {
	for _, v := range refs {
		result += strconv.Itoa(v) + ","
	}
	return strings.TrimSuffix(result, ",")
}

// ShareConversation returns the link name of a shared conversation (the
// same one when the same messages are shared again). The name is random:
// it used to be made from the account and conversation numbers, so anyone
// could work out the links of shared conversations.
func ShareConversation(db *sql.DB, user *auth.User, id int64, refs []int) (string, error) {
	if id < 0 || user == nil {
		return "", nil
	}

	userId := user.GetID(db)
	// only an existing conversation, and only messages it has (19.69): a
	// number past the end used to be stored as-is and crashed the whole
	// server when the link was opened; a deleted conversation's link would
	// show the next conversation given the same number
	instance := LoadConversation(db, userId, id)
	if instance == nil {
		return "", fmt.Errorf("conversation not found")
	}
	for _, v := range refs {
		if v != -1 && (v < 0 || v >= instance.GetMessageLength()) {
			return "", fmt.Errorf("invalid message index %d", v)
		}
	}

	ref := GetRef(refs)
	var hash string
	if err := globals.QueryRowDb(db, `
		SELECT hash FROM sharing WHERE user_id = ? AND conversation_id = ? AND refs = ? ORDER BY id DESC LIMIT 1
	`, userId, id, ref).Scan(&hash); err == nil && hash != "" {
		_, _ = globals.ExecDb(db, `UPDATE sharing SET updated_at = CURRENT_TIMESTAMP WHERE hash = ?`, hash)
		return hash, nil
	}

	hash = utils.RandomToken(32)
	if _, err := globals.ExecDb(db, `
		INSERT INTO sharing (hash, user_id, conversation_id, refs) VALUES (?, ?, ?, ?)
	`, hash, userId, id, ref); err != nil {
		return "", err
	}

	return hash, nil
}

var oldShareHash = regexp.MustCompile(`^[0-9a-f]{32}$`)

// MigrateSharingHashes gives the links made the old way (guessable) new
// random names, once, at startup. The old links stop working; the owner
// finds the new ones under "shared conversations".
func MigrateSharingHashes(db *sql.DB) {
	rows, err := globals.QueryDb(db, `SELECT id, hash FROM sharing`)
	if err != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		var hash sql.NullString
		if rows.Scan(&id, &hash) == nil && oldShareHash.MatchString(hash.String) {
			ids = append(ids, id)
		}
	}
	_ = rows.Close()
	for _, id := range ids {
		if _, err := globals.ExecDb(db, `UPDATE sharing SET hash = ? WHERE id = ?`, utils.RandomToken(32), id); err != nil {
			globals.Warn(fmt.Sprintf("[sharing] cannot renew link %d: %s", id, err.Error()))
		}
	}
	if len(ids) > 0 {
		globals.Info(fmt.Sprintf("[sharing] %d shared links renewed with random names", len(ids)))
	}
}

// deleteSharingOf removes the share links of a conversation (-1: all of the
// account's): a new conversation can get the number of a deleted one, and
// the old link would show it.
func deleteSharingOf(db *sql.DB, userId, conversationId int64) {
	if conversationId < 0 {
		_, _ = globals.ExecDb(db, `DELETE FROM sharing WHERE user_id = ?`, userId)
		return
	}
	_, _ = globals.ExecDb(db, `DELETE FROM sharing WHERE user_id = ? AND conversation_id = ?`, userId, conversationId)
}

func GetSharedMessages(db *sql.DB, userId int64, conversationId int64, refs []string) []globals.Message {
	conversation := LoadConversation(db, userId, conversationId)
	if conversation == nil {
		return nil
	}

	messages := make([]globals.Message, 0)
	for _, v := range refs {
		if v == "-1" {
			return conversation.GetMessage()
		} else {
			id, err := strconv.Atoi(v)
			if err != nil || id < 0 || id >= conversation.GetMessageLength() {
				continue // a message removed since it was shared
			}
			messages = append(messages, conversation.GetMessageById(id))
		}
	}
	return messages
}

func ListSharedConversation(db *sql.DB, user *auth.User) []SharedPreviewForm {
	if user == nil {
		return nil
	}

	id := user.GetID(db)
	rows, err := globals.QueryDb(db, `
		SELECT conversation.conversation_name, conversation.conversation_id, sharing.updated_at, sharing.hash
		FROM sharing
		INNER JOIN conversation 
		    ON conversation.conversation_id = sharing.conversation_id 
		    AND conversation.user_id = sharing.user_id
		WHERE sharing.user_id = ?
		ORDER BY sharing.updated_at DESC
		LIMIT 100
	`, id)
	if err != nil {
		return nil
	}

	result := make([]SharedPreviewForm, 0)
	for rows.Next() {
		var updated []uint8
		var form SharedPreviewForm
		if err := rows.Scan(&form.Name, &form.ConversationId, &updated, &form.Hash); err != nil {
			continue
		}

		form.Time = *utils.ConvertTime(updated)
		result = append(result, form)
	}
	return result
}

func DeleteSharedConversation(db *sql.DB, user *auth.User, hash string) error {
	if user == nil {
		return nil
	}

	id := user.GetID(db)
	if _, err := globals.ExecDb(db, `
		DELETE FROM sharing WHERE user_id = ? AND hash = ?
	`, id, hash); err != nil {
		return err
	}
	return nil
}

func GetSharedConversation(db *sql.DB, hash string) (*SharedForm, error) {
	var shared SharedForm
	var (
		uid     int64
		cid     int64
		ref     string
		updated []uint8
	)
	if err := globals.QueryRowDb(db, `
		SELECT auth.username, sharing.refs, sharing.updated_at, conversation.conversation_name,
		       sharing.user_id, sharing.conversation_id, conversation.model
		FROM sharing
		INNER JOIN auth ON auth.id = sharing.user_id
		INNER JOIN conversation ON conversation.conversation_id = sharing.conversation_id AND conversation.user_id = sharing.user_id
		WHERE sharing.hash = ?
	`, hash).Scan(&shared.Username, &ref, &updated, &shared.Name, &uid, &cid, &shared.Model); err != nil {
		return nil, err
	}

	shared.Time = *utils.ConvertTime(updated)
	refs := strings.Split(ref, ",")
	shared.Messages = withoutFiles(GetSharedMessages(db, uid, cid, refs))

	return &shared, nil
}

func UseSharedConversation(db *sql.DB, user *auth.User, hash string) *Conversation {
	shared, err := GetSharedConversation(db, hash)
	if err != nil {
		return nil
	}

	if user == nil {
		// anonymous
		return &Conversation{
			Auth:    false,
			UserID:  -1,
			Id:      -1,
			Name:    shared.Name,
			Message: shared.Messages,
			Model:   globals.GPT3Turbo,
		}
	}

	// create new conversation
	id := user.GetID(db)
	return &Conversation{
		Auth:    true,
		Id:      GetConversationLengthByUserID(db, id) + 1,
		UserID:  id,
		Name:    shared.Name,
		Model:   globals.GPT3Turbo,
		Message: shared.Messages,
	}
}

func (c *Conversation) LoadSharing(db *sql.DB, hash string) {
	if strings.TrimSpace(hash) == "" || c.Shared == true {
		return
	}

	shared, err := GetSharedConversation(db, hash)
	if err != nil {
		return
	}

	c.InsertMessages(shared.Messages, 0)
	c.SetName(db, shared.Name)
	c.Shared = true
}
