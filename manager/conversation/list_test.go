package conversation

import (
	"chat/globals"
	"chat/utils"
	"fmt"
	"strings"
	"testing"
)

// The sidebar can reach every conversation: pages of 100 and a search over
// all of them.
func TestConversationListPagesAndSearch(t *testing.T) {
	db := mediaTestDB(t)
	for i := 1; i <= 230; i++ {
		name := fmt.Sprintf("对话 %d", i)
		if i == 7 {
			name = "旧的合同 50%_off"
		}
		if _, err := db.Exec(`INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model) VALUES (5, ?, ?, '[]', 'm')`, i, name); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = db.Exec(`INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model) VALUES (6, 1, '别人的合同', '[]', 'm')`)

	first := LoadConversationList(db, 5, 0, 100, "")
	if len(first) != 100 || first[0].Id != 230 || first[99].Id != 131 {
		t.Fatalf("first page: %d, %d..%d", len(first), first[0].Id, first[len(first)-1].Id)
	}
	third := LoadConversationList(db, 5, 200, 100, "")
	if len(third) != 30 || third[29].Id != 1 {
		t.Fatalf("third page: %d", len(third))
	}
	found := LoadConversationList(db, 5, 0, 100, "合同")
	if len(found) != 1 || found[0].Id != 7 {
		t.Fatalf("search: %+v", found)
	}
	// wildcards are matched literally
	if got := LoadConversationList(db, 5, 0, 100, "50%_"); len(got) != 1 {
		t.Fatalf("literal %%_: %d", len(got))
	}
	if got := LoadConversationList(db, 5, 0, 100, "%"); len(got) != 1 {
		t.Fatalf("%% alone matched %d", len(got))
	}
}

// 19.80: the search also finds words in the messages (with an excerpt), not
// inside pictures; pinned conversations come first.
func TestSearchMessagesAndPins(t *testing.T) {
	db := mediaTestDB(t)
	_, photo := testPicture(2, 30<<10)
	add := func(id int, name string, messages []globals.Message) {
		if _, err := db.Exec(`INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model) VALUES (5, ?, ?, ?, 'm')`,
			id, name, utils.ToJson(messages)); err != nil {
			t.Fatal(err)
		}
	}
	add(1, "周报", []globals.Message{{Role: globals.User, Content: "帮我写一份关于季度销售的总结，重点是华东区的增长和库存周转"}, {Role: globals.Assistant, Content: "好的"}})
	add(2, "图片", []globals.Message{{Role: globals.User, Content: "看图 " + photo}})
	add(3, "闲聊", []globals.Message{{Role: globals.User, Content: "你好"}})
	add(4, "系统", []globals.Message{{Role: globals.System, Content: "库存助手"}, {Role: globals.User, Content: "hi"}})

	found := LoadConversationList(db, 5, 0, 100, "库存周转")
	if len(found) != 1 || found[0].Id != 1 || !strings.Contains(found[0].Snippet, "库存周转") || !strings.HasPrefix(found[0].Snippet, "…") {
		t.Fatalf("a word in the messages: %+v", found)
	}
	inside := photo[len(photo)/2 : len(photo)/2+10]
	if got := LoadConversationList(db, 5, 0, 100, inside); len(got) != 0 {
		t.Fatalf("text inside a picture is not a match: %+v", got)
	}
	if got := LoadConversationList(db, 5, 0, 100, "库存助手"); len(got) != 0 {
		t.Fatalf("a preset's instructions are not searched: %+v", got)
	}
	if got := LoadConversationList(db, 5, 0, 100, "周报"); len(got) != 1 || got[0].Snippet != "" {
		t.Fatalf("a name match has no excerpt: %+v", got)
	}

	// pins: first, newest pin first, and gone with the conversation
	if err := PinConversation(db, 5, 1, true); err != nil {
		t.Fatal(err)
	}
	if err := PinConversation(db, 5, 3, true); err != nil {
		t.Fatal(err)
	}
	if err := PinConversation(db, 5, 99, true); err == nil {
		t.Fatal("a conversation that is not there cannot be pinned")
	}
	list := LoadConversationList(db, 5, 0, 100, "")
	if len(list) != 4 || list[0].Id != 3 || !list[0].Pinned || list[1].Id != 1 || !list[1].Pinned || list[2].Id != 4 || list[2].Pinned {
		t.Fatalf("order: %+v", list)
	}
	_ = PinConversation(db, 5, 3, false)
	if list = LoadConversationList(db, 5, 0, 100, ""); list[0].Id != 1 || list[1].Id != 4 {
		t.Fatalf("unpinned: %+v", list)
	}
	(&Conversation{UserID: 5, Id: 1}).DeleteConversation(db)
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM conversation_pin WHERE user_id = 5`).Scan(&n)
	if n != 0 {
		t.Fatal("the pin goes with the conversation")
	}
}
