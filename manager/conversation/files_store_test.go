package conversation

import (
	"chat/globals"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// A PDF sent whole is stored, survives the conversation being saved and
// loaded again (a reload or reconnect), and is deleted with the last
// conversation that uses it.
func TestStoredPDFsSurviveReload(t *testing.T) {
	db := mediaTestDB(t)
	dir := t.TempDir()
	old, _ := os.Getwd()
	_ = os.Chdir(dir)
	defer os.Chdir(old)

	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.7 test document"))
	c := &Conversation{UserID: 5, Id: 1, Name: "a", Model: "claude-sonnet-5-5"}
	if err := c.AddMessageFromForm(&FormMessage{Message: "看看这份文件", Files: []FormFile{{Name: "合同.pdf", Data: "data:application/pdf;base64," + pdf}}}); err != nil {
		t.Fatal(err)
	}
	refs := c.Message[0].FileRefs
	if len(refs) != 1 || refs[0].Name != "合同.pdf" || len(refs[0].Hash) != 64 {
		t.Fatalf("refs: %+v", refs)
	}
	if _, err := os.Stat(filepath.Join("storage", "files", "5", refs[0].Hash+".pdf")); err != nil {
		t.Fatal("not stored")
	}

	// saved, then loaded again: the data is read back for the next request
	data, _ := json.Marshal(c.Message)
	if _, err := db.Exec(`INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model) VALUES (5, 1, 'a', ?, 'm'), (5, 2, 'b', ?, 'm')`, string(data), string(data)); err != nil {
		t.Fatal(err)
	}
	var loaded []globals.Message
	_ = json.Unmarshal(data, &loaded)
	if len(loaded[0].Files) != 0 || len(loaded[0].FileRefs) != 1 {
		t.Fatal("the data itself must not be in the stored conversation")
	}
	again := &Conversation{UserID: 5, Id: 1, Message: loaded}
	msgs := again.GetChatMessage(false)
	if len(msgs) == 0 || len(msgs[0].Files) != 1 || msgs[0].Files[0].Data != pdf || msgs[0].Files[0].Filename != "合同.pdf" {
		t.Fatalf("not read back: %+v", msgs)
	}

	// another conversation still uses it: kept; then the last one: removed
	if !(&Conversation{UserID: 5, Id: 1}).DeleteConversation(db) {
		t.Fatal("delete 1")
	}
	if _, err := os.Stat(filepath.Join("storage", "files", "5", refs[0].Hash+".pdf")); err != nil {
		t.Fatal("removed while another conversation uses it")
	}
	if !(&Conversation{UserID: 5, Id: 2}).DeleteConversation(db) {
		t.Fatal("delete 2")
	}
	if _, err := os.Stat(filepath.Join("storage", "files", "5", refs[0].Hash+".pdf")); !os.IsNotExist(err) {
		t.Fatal("left after the last conversation was deleted")
	}

	// anonymous: memory only
	anon := &Conversation{UserID: -1}
	_ = anon.AddMessageFromForm(&FormMessage{Message: "x", Files: []FormFile{{Name: "a.pdf", Data: "data:application/pdf;base64," + pdf}}})
	if len(anon.Message[0].FileRefs) != 0 || len(anon.Message[0].Files) != 1 {
		t.Fatal("anonymous files stored")
	}
}

// 19.71: only real PDFs are stored; messages from a share or a preset carry
// no files of this account.
func TestStoreOnlyPDFsAndStripForeignRefs(t *testing.T) {
	old, _ := os.Getwd()
	dir := t.TempDir()
	_ = os.Chdir(dir)
	defer os.Chdir(old)

	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.7 test"))
	junk := base64.StdEncoding.EncodeToString([]byte("not a pdf at all"))
	refs := storeFiles(7, []globals.FileContent{{Filename: "a.pdf", Data: pdf}, {Filename: "b.pdf", Data: junk}})
	if len(refs) != 1 || refs[0].Name != "a.pdf" {
		t.Fatalf("refs %+v", refs)
	}
	msgs := withoutFiles([]globals.Message{{Role: globals.User, Content: "x", FileRefs: refs, Files: []globals.FileContent{{Data: pdf}}}})
	if len(msgs[0].FileRefs) != 0 || len(msgs[0].Files) != 0 || msgs[0].Content != "x" {
		t.Fatalf("not stripped: %+v", msgs[0])
	}
}
