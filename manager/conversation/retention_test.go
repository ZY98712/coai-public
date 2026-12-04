package conversation

import (
	"chat/globals"
	"testing"
	"time"
)

// 19.105: old conversations are deleted only after the setting has been on
// for that many days; pinned ones and recent ones stay; saving refreshes
// the time.
func TestAutoDeleteOldConversations(t *testing.T) {
	db := mediaTestDB(t)
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.Local)
	at := func(daysAgo int) string { return now.AddDate(0, 0, -daysAgo).Format(retentionTimeLayout) }
	add := func(user, id int, daysAgo int) {
		if _, err := db.Exec(`INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model, updated_at) VALUES (?, ?, 'c', '[]', 'm', ?)`,
			user, id, at(daysAgo)); err != nil {
			t.Fatal(err)
		}
	}
	add(5, 1, 40) // old
	add(5, 2, 40) // old but pinned
	add(5, 3, 3)  // recent
	add(6, 1, 40) // another user, setting off
	_, _ = db.Exec(`INSERT INTO conversation_pin (user_id, conversation_id, pinned_at) VALUES (5, 2, 'x')`)

	if err := SetRetention(db, 5, 31); err == nil {
		t.Fatal("only the offered day counts are accepted")
	}
	if err := SetRetention(db, 5, 30); err != nil {
		t.Fatal(err)
	}
	// turned on just now: nothing goes yet, even 40-day-old conversations
	if n := CleanExpiredConversations(db, time.Now()); n != 0 {
		t.Fatalf("deleted %d right after turning it on", n)
	}
	// 30 days after turning it on
	_, _ = db.Exec(`UPDATE conversation_retention SET since = ? WHERE user_id = 5`, at(31))
	if n := CleanExpiredConversations(db, now); n != 1 {
		t.Fatalf("deleted %d, want the one old unpinned conversation", n)
	}
	left := map[[2]int]bool{}
	rows, _ := db.Query(`SELECT user_id, conversation_id FROM conversation`)
	for rows.Next() {
		var u, id int
		_ = rows.Scan(&u, &id)
		left[[2]int{u, id}] = true
	}
	rows.Close()
	if left[[2]int{5, 1}] || !left[[2]int{5, 2}] || !left[[2]int{5, 3}] || !left[[2]int{6, 1}] {
		t.Fatalf("left: %v", left)
	}
	if days, since := GetRetention(db, 5); days != 30 || since == "" {
		t.Fatalf("setting %d %q", days, since)
	}

	// saving a conversation refreshes its time
	c := &Conversation{UserID: 5, Id: 3, Name: "c", Model: "m", stored: true}
	if !c.SaveConversation(db) {
		t.Fatal("save")
	}
	var updated string
	_ = db.QueryRow(`SELECT updated_at FROM conversation WHERE user_id = 5 AND conversation_id = 3`).Scan(&updated)
	if updated < time.Now().Add(-time.Minute).Format(retentionTimeLayout) {
		t.Fatalf("updated_at not refreshed: %q", updated)
	}
}

// 19.105: an incognito conversation is never written.
func TestIncognitoConversationIsNotSaved(t *testing.T) {
	db := mediaTestDB(t)
	c := NewEphemeralConversation(5)
	if !c.Ephemeral() || c.GetId() != 0 {
		t.Fatalf("ephemeral %v id %d", c.Ephemeral(), c.GetId())
	}
	c.Message = append(c.Message, globals.Message{Role: globals.User, Content: "secret"})
	if !c.SaveConversation(db) {
		t.Fatal("saving reports success")
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM conversation`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d rows written", n)
	}
	if NewConversation(db, 5).Ephemeral() {
		t.Fatal("a normal conversation is not ephemeral")
	}
}
