package conversation

import (
	"chat/auth"
	"chat/connection"
	"chat/globals"
	"regexp"
	"testing"
)

func TestShareLinksAreRandomAndGoWithTheConversation(t *testing.T) {
	db := mediaTestDB(t)
	connection.CreateSharingTable(db)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS auth (id INTEGER PRIMARY KEY, username TEXT)`); err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`INSERT INTO auth (id, username) VALUES (5, 'alice')`)
	for _, id := range []int{9, 10} {
		if _, err := db.Exec(`INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model) VALUES (5, ?, 'c', '[]', 'm')`, id); err != nil {
			t.Fatal(err)
		}
	}
	user := &auth.User{ID: 5, Username: "alice"}

	first, err := ShareConversation(db, user, 9, []int{-1})
	if err != nil || !regexp.MustCompile(`^[0-9A-Za-z]{32}$`).MatchString(first) || oldShareHash.MatchString(first) {
		t.Fatalf("link: %q %v", first, err)
	}
	if again, _ := ShareConversation(db, user, 9, []int{-1}); again != first {
		t.Fatal("sharing the same messages again gives the same link")
	}
	other, _ := ShareConversation(db, user, 10, []int{-1})
	if other == first {
		t.Fatal("another conversation, another link")
	}
	if _, err := GetSharedConversation(db, first); err != nil {
		t.Fatal(err)
	}

	// a link made the old way gets a new name
	_, _ = db.Exec(`INSERT INTO sharing (hash, user_id, conversation_id, refs) VALUES ('0123456789abcdef0123456789abcdef', 5, 10, '1')`)
	MigrateSharingHashes(db)
	if _, err := GetSharedConversation(db, "0123456789abcdef0123456789abcdef"); err == nil {
		t.Fatal("the old link no longer opens")
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM sharing WHERE user_id = 5 AND conversation_id = 10`).Scan(&n)
	if n != 2 {
		t.Fatalf("the renamed link is kept: %d", n)
	}
	if again, _ := ShareConversation(db, user, 9, []int{-1}); again != first {
		t.Fatal("a new link is not renamed")
	}

	// deleting the conversation deletes its links
	(&Conversation{UserID: 5, Id: 9}).DeleteConversation(db)
	if _, err := GetSharedConversation(db, first); err == nil {
		t.Fatal("deleted")
	}
	_ = db.QueryRow(`SELECT COUNT(*) FROM sharing WHERE conversation_id = 9`).Scan(&n)
	if n != 0 {
		t.Fatal("the link rows are gone")
	}
	_ = DeleteAllConversations(db, *user)
	_ = db.QueryRow(`SELECT COUNT(*) FROM sharing`).Scan(&n)
	if n != 0 {
		t.Fatal("all links are gone with all conversations")
	}
}

func TestDeletedConversationPicturesLeaveTheCache(t *testing.T) {
	media.put(mediaKey(7, 1, "a"), "x")
	media.put(mediaKey(7, 2, "b"), "y")
	media.put(mediaKey(77, 1, "c"), "z")
	media.forget(7, 1)
	if _, ok := media.get(mediaKey(7, 1, "a")); ok {
		t.Fatal("forgotten")
	}
	if _, ok := media.get(mediaKey(7, 2, "b")); !ok {
		t.Fatal("other conversation kept")
	}
	media.forget(7, -1)
	if _, ok := media.get(mediaKey(7, 2, "b")); ok {
		t.Fatal("all of the account")
	}
	if _, ok := media.get(mediaKey(77, 1, "c")); !ok {
		t.Fatal("another account (77 starts with 7) kept")
	}
}

func TestSavingKeepsTheNameAndDoesNotBringBackADeletedConversation(t *testing.T) {
	db := mediaTestDB(t)
	// (the first save is an INSERT ... ON DUPLICATE KEY, MySQL only: the
	// row is written directly here)
	if _, err := db.Exec(`INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model) VALUES (3, 1, '第一个问题', '[{"role":"user","content":"你好"}]', 'm'), (3, 2, 'x', '[]', 'm')`); err != nil {
		t.Fatal(err)
	}
	c := LoadConversation(db, 3, 1)
	// renamed in the sidebar while the connection stays open
	(&Conversation{UserID: 3, Id: 1}).RenameConversation(db, "我改的名字")
	c.AddMessageFromAssistant("你好！")
	c.SaveConversation(db)
	if got := LoadConversation(db, 3, 1); got == nil || got.Name != "我改的名字" || len(got.Message) != 2 {
		t.Fatalf("after the answer: %+v", got)
	}
	// deleted while an answer was being written
	(&Conversation{UserID: 3, Id: 1}).DeleteConversation(db)
	c.AddMessageFromAssistant("late")
	c.SaveConversation(db)
	if LoadConversation(db, 3, 1) != nil {
		t.Fatal("a deleted conversation is not written back")
	}
	// a name set on purpose (a shared conversation's title) is saved
	d := LoadConversation(db, 3, 2)
	d.SetName(db, "新标题")
	if got := LoadConversation(db, 3, 2); got.Name != "新标题" {
		t.Fatalf("set name: %q", got.Name)
	}
}

// 19.69: a share pointing past the end of a conversation (crafted with
// refs [99] or [-2], or left by an older version) crashed the whole server
// when the link was opened on the chat websocket.
func TestShareRefsOutOfRange(t *testing.T) {
	db := mediaTestDB(t)
	connection.CreateSharingTable(db)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS auth (id INTEGER PRIMARY KEY, username TEXT)`); err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`INSERT INTO auth (id, username) VALUES (5, 'u5')`)
	if _, err := db.Exec(`INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model) VALUES (5, 1, 'c', '[{"role":"user","content":"hi"},{"role":"assistant","content":"yo"}]', 'm')`); err != nil {
		t.Fatal(err)
	}
	user := &auth.User{ID: 5, Username: "u5"}

	for _, refs := range [][]int{{99}, {-2}, {0, 2}} {
		if hash, err := ShareConversation(db, user, 1, refs); err == nil || hash != "" {
			t.Fatalf("refs %v must be refused: %q %v", refs, hash, err)
		}
	}
	if hash, err := ShareConversation(db, user, 7, []int{-1}); err == nil || hash != "" {
		t.Fatalf("a conversation that does not exist must be refused: %q %v", hash, err)
	}
	if hash, err := ShareConversation(db, user, 1, []int{0, 1}); err != nil || hash == "" {
		t.Fatalf("valid refs: %q %v", hash, err)
	}

	// a share stored by an older version with a bad index: skipped, no panic
	if _, err := db.Exec(`INSERT INTO sharing (hash, user_id, conversation_id, refs) VALUES ('oldbad', 5, 1, '1,99,-2')`); err != nil {
		t.Fatal(err)
	}
	shared, err := GetSharedConversation(db, "oldbad")
	if err != nil || len(shared.Messages) != 1 || shared.Messages[0].Content != "yo" {
		t.Fatalf("old share: %+v %v", shared, err)
	}
	victim := &Conversation{UserID: -1, Id: -1}
	victim.LoadSharing(db, "oldbad") // what the websocket "share" message does
}

// 19.71: a message refused by the content check is replaced in the
// conversation, so later turns and the memory helpers never read it.
func TestHideLatestUserMessage(t *testing.T) {
	c := &Conversation{Message: []globals.Message{
		{Role: globals.User, Content: "第一条"},
		{Role: globals.Assistant, Content: "回答"},
		{Role: globals.User, Content: "违规内容"},
	}}
	c.HideLatestUserMessage()
	if c.Message[2].Content != BlockedPlaceholder || c.Message[0].Content != "第一条" {
		t.Fatalf("%+v", c.Message)
	}
	if c.Answered() {
		t.Fatal("not answered yet")
	}
	c.SetAnswered(true)
	if !c.Answered() {
		t.Fatal("answered")
	}
}
