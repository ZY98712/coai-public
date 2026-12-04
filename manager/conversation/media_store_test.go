package conversation

import (
	"bytes"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

func inTempDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	old, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

func storedData(t *testing.T, db *sql.DB, c *Conversation) string {
	t.Helper()
	var data string
	if err := db.QueryRow(`SELECT data FROM conversation WHERE user_id = ? AND conversation_id = ?`, c.UserID, c.Id).Scan(&data); err != nil {
		t.Fatal(err)
	}
	return data
}

func TestPicturesAreStoredAsFiles(t *testing.T) {
	viper.Set("secret", "test-secret")
	viper.Set("storage.mediafiles", nil) // default: on
	inTempDir(t)
	db := mediaTestDB(t)
	raw, photo := testPicture(5, 80<<10)
	_, small := testPicture(6, 2<<10)
	content := "看这张 ![p](" + photo + ") 和小图 ![s](" + small + ")"
	c := &Conversation{UserID: 7, Id: 1, Name: "p", Model: "gpt-image-2", Message: []globals.Message{{Role: globals.User, Content: content}}}
	if !c.SaveConversation(db) {
		t.Fatal("save")
	}
	data := storedData(t, db, c)
	hash := mediaHash(base64.StdEncoding.EncodeToString(raw))
	if !strings.Contains(data, "coai-media:jpeg:"+hash) || len(data) > 20000 {
		t.Fatalf("the big picture is a reference in the database: %d bytes", len(data))
	}
	if !strings.Contains(data, small[len("data:image/jpeg;base64,"):]) {
		t.Fatal("a small picture stays inline")
	}
	file := filepath.Join("storage", "media", "7", hash+".jpg")
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("file: %v", err)
	}
	if c.Message[0].Content != content {
		t.Fatal("the messages in memory keep the picture")
	}

	loaded := LoadConversation(db, 7, 1)
	if loaded == nil || loaded.Message[0].Content != content {
		t.Fatal("loading puts the picture back, exactly as it was")
	}
	// the signed link of the page serves it from the file
	light := lightMessages(7, 1, loaded.Message)
	if !strings.Contains(light[0].Content, "/conversation/media/7/1/"+hash+".") {
		t.Fatalf("link: %s", light[0].Content[:120])
	}
	media.forget(7, -1)
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) { c.Set("db", db); c.Next() })
	engine.GET("/conversation/media/:user/:conversation/:file", MediaAPI)
	get := func(conv string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		convID := int64(1)
		if conv == "2" {
			convID = 2
		}
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/conversation/media/7/"+conv+"/"+hash+"."+mediaSignature(7, convID, hash)+".jpg", nil))
		return w
	}
	if w := get("1"); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), raw) {
		t.Fatalf("served from the file: %d", w.Code)
	}

	// the same picture in a second conversation: one file
	c2 := &Conversation{UserID: 7, Id: 2, Name: "q", Model: "m", Message: []globals.Message{{Role: globals.User, Content: "again " + photo}}}
	c2.SaveConversation(db)
	entries, _ := os.ReadDir(filepath.Join("storage", "media", "7"))
	if len(entries) != 1 {
		t.Fatalf("one file per picture and account: %d", len(entries))
	}
	// deleting the first conversation keeps the file (still used), its link dies
	c.DeleteConversation(db)
	if _, err := os.Stat(file); err != nil {
		t.Fatal("still used by the second conversation")
	}
	if w := get("1"); w.Code != http.StatusNotFound {
		t.Fatalf("a deleted conversation's link stops working: %d", w.Code)
	}
	if w := get("2"); w.Code != 200 {
		t.Fatalf("the other conversation's link works: %d", w.Code)
	}
	// deleting the last one removes the file
	c2.DeleteConversation(db)
	if _, err := os.Stat(file); err == nil {
		t.Fatal("an unused picture file is deleted with its conversation")
	}
}

func TestPictureFilesSwitchAndSafety(t *testing.T) {
	inTempDir(t)
	db := mediaTestDB(t)
	raw, photo := testPicture(9, 40<<10)
	viper.Set("storage.mediafiles", false)
	defer viper.Set("storage.mediafiles", nil)
	c := &Conversation{UserID: 8, Id: 1, Name: "p", Model: "m", Message: []globals.Message{{Role: globals.User, Content: photo}}}
	c.SaveConversation(db)
	if strings.Contains(storedData(t, db, c), "coai-media:") {
		t.Fatal("switched off: pictures stay inline")
	}
	viper.Set("storage.mediafiles", true)

	// base64 without padding is stored and comes back as standard base64
	unpadded := "data:image/png;base64," + strings.TrimRight(base64.StdEncoding.EncodeToString(raw[:40001]), "=")
	c3 := &Conversation{UserID: 8, Id: 3, Name: "u", Model: "m", Message: []globals.Message{{Role: globals.User, Content: unpadded}}}
	c3.SaveConversation(db)
	loaded := LoadConversation(db, 8, 3)
	if loaded.Message[0].Content != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(raw[:40001]) {
		t.Fatal("unpadded base64 comes back padded (the same picture)")
	}

	// a reference typed by another account does not read this account's file
	hash := mediaHash(base64.StdEncoding.EncodeToString(raw[:40001]))
	trick := &Conversation{UserID: 9, Id: 1, Name: "t", Model: "m", Message: []globals.Message{{Role: globals.User, Content: "coai-media:png:" + hash}}}
	trick.SaveConversation(db)
	if got := LoadConversation(db, 9, 1); strings.Contains(got.Message[0].Content, "base64") {
		t.Fatal("pictures are read from the conversation owner's own folder only")
	}
	// an SVG (could hold scripts) or an unknown type stays inline
	svg := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("<svg/>"), 8000))
	c4 := &Conversation{UserID: 8, Id: 4, Name: "s", Model: "m", Message: []globals.Message{{Role: globals.User, Content: svg}}}
	c4.SaveConversation(db)
	if strings.Contains(storedData(t, db, c4), "coai-media:") {
		t.Fatal("svg stays inline")
	}
	// clearing all conversations removes the account's pictures
	RemoveAllMedia(8)
	if _, err := os.Stat(filepath.Join("storage", "media", "8")); err == nil {
		t.Fatal("folder removed")
	}
}

func TestMigrateOldPictures(t *testing.T) {
	viper.Set("storage.mediafiles", nil)
	inTempDir(t)
	db := mediaTestDB(t)
	raw, photo := testPicture(11, 70<<10)
	_, small := testPicture(12, 1<<10)
	old := utils.ToJson([]globals.Message{{Role: globals.User, Content: "旧图 " + photo}, {Role: globals.Assistant, Content: "好的"}})
	onlySmall := utils.ToJson([]globals.Message{{Role: globals.User, Content: small}})
	for _, stmt := range []struct {
		uid, cid int
		data     string
	}{{3, 1, old}, {3, 2, onlySmall}, {4, 1, `[{"role":"user","content":"hi"}]`}} {
		if _, err := db.Exec(`INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model) VALUES (?, ?, 'x', ?, 'm')`, stmt.uid, stmt.cid, stmt.data); err != nil {
			t.Fatal(err)
		}
	}
	before := mediaStats(db)
	if before.InlineConversations != 2 || before.Files != 0 {
		t.Fatalf("before: %+v", before)
	}
	result, err := migrateMedia(db, 0, 1<<62)
	if err != nil || !result.Done || result.Migrated != 1 || result.Pictures != 1 || result.Failed != 0 || result.BytesTo >= result.BytesFrom {
		t.Fatalf("migrate: %v %+v", err, result)
	}
	after := mediaStats(db)
	if after.InlineConversations != 1 || after.Files != 1 || after.BackupRows != 1 || after.BackupBytes < int64(len(old))-16 {
		t.Fatalf("after (the small-only conversation stays, the original is backed up): %+v", after)
	}
	loaded := LoadConversation(db, 3, 1)
	if loaded == nil || loaded.Message[0].Content != "旧图 "+photo {
		t.Fatal("the migrated conversation loads with its picture")
	}
	if got, _ := os.ReadFile(filepath.Join("storage", "media", "3", mediaHash(base64.StdEncoding.EncodeToString(raw))+".jpg")); !bytes.Equal(got, raw) {
		t.Fatal("file")
	}
	// again: nothing more to do
	if again, _ := migrateMedia(db, 0, 1<<62); again.Migrated != 0 || !again.Done {
		t.Fatalf("second run: %+v", again)
	}
	// the backup copy can be deleted
	if _, err := db.Exec(`DELETE FROM conversation_media_backup`); err != nil {
		t.Fatal(err)
	}
	if s := mediaStats(db); s.BackupRows != 0 {
		t.Fatalf("backup: %+v", s)
	}
}
