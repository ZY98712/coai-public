package conversation

import (
	"bytes"
	"chat/connection"
	"chat/globals"
	"compress/gzip"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

func testPicture(seed byte, size int) (raw []byte, dataURL string) {
	raw = make([]byte, size)
	for i := range raw {
		raw[i] = seed + byte(i*7)
	}
	return raw, "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw)
}

var linkInText = regexp.MustCompile(`/conversation/media/[^\s)]+`)

func TestBigPicturesAreSentAsLinks(t *testing.T) {
	viper.Set("secret", "test-secret")
	_, photo := testPicture(1, 60<<10)
	_, drawn := testPicture(2, 40<<10)
	small := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("tiny"))
	svg := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("<svg/>"), 4000))
	messages := []globals.Message{
		{Role: globals.User, Content: "```file\n[[IMG_1.jpg]]\n" + photo + "\n```\n\n这是什么？"},
		{Role: globals.Assistant, Content: "画好了：\n\n![image](" + drawn + ")\n\n小图 ![s](" + small + ") 和 " + svg},
		{Role: globals.User, Content: "short"},
	}
	light := lightMessages(2, 7, messages)

	if strings.Contains(light[0].Content, "base64") || !strings.HasPrefix(light[0].Content, "```file\n[[IMG_1.jpg]]\n/conversation/media/2/7/") ||
		!strings.HasSuffix(light[0].Content, ".jpg\n```\n\n这是什么？") {
		t.Fatalf("photo in a file block: %q", light[0].Content)
	}
	if strings.Contains(light[1].Content, drawn) || !strings.Contains(light[1].Content, small) || !strings.Contains(light[1].Content, svg) {
		t.Fatal("the drawn picture is a link; the small picture and the SVG stay inline")
	}
	if messages[0].Content == light[0].Content {
		t.Fatal("the conversation itself is not changed")
	}
	if len(light[0].Content)+len(light[1].Content) > 2*len(small)+len(svg)+600 {
		t.Fatalf("the light conversation is still big: %d bytes", len(light[0].Content)+len(light[1].Content))
	}

	// an edited message (with the site address in front, as the browser
	// shows it) gets its picture back
	link := linkInText.FindString(light[0].Content)
	edited := "```file\n[[IMG_1.jpg]]\nhttps://chat.example.com/api" + link + "\n```\n\n换个问题"
	if got := restoreMedia(messages, edited); got != "```file\n[[IMG_1.jpg]]\n"+photo+"\n```\n\n换个问题" {
		t.Fatalf("restored: %.120q", got)
	}
	unknown := "![x](/conversation/media/2/7/" + strings.Repeat("a", 32) + "." + strings.Repeat("b", 32) + ".png)"
	if restoreMedia(messages, unknown) != unknown {
		t.Fatal("a link that is not in the conversation stays as it is")
	}
	c := &Conversation{Message: append([]globals.Message{}, messages...)}
	c.EditMessage(0, edited)
	if !strings.Contains(c.Message[0].Content, photo) {
		t.Fatal("EditMessage restores the picture")
	}
}

func mediaTestDB(t *testing.T) *sql.DB {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "media.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	connection.CreateConversationTable(db)
	return db
}

func TestMediaAPIServesTheOwnersPicture(t *testing.T) {
	viper.Set("secret", "test-secret")
	db := mediaTestDB(t)
	raw, photo := testPicture(3, 50<<10)
	data, _ := json.Marshal([]globals.Message{{Role: globals.User, Content: "![p](" + photo + ")"}})
	if _, err := db.Exec(`INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model) VALUES (5, 9, 'p', ?, 'm')`, string(data)); err != nil {
		t.Fatal(err)
	}

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) { c.Set("db", db); c.Next() })
	engine.GET("/conversation/media/:user/:conversation/:file", MediaAPI)
	get := func(path string, header ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		return w
	}

	hash := mediaHash(photo[len("data:image/jpeg;base64,"):])
	// not in the cache (e.g. after a restart): read from the conversation
	media.mu.Lock()
	delete(media.items, mediaKey(5, 9, hash))
	media.mu.Unlock()
	link := "/conversation/media/5/9/" + hash + "." + mediaSignature(5, 9, hash) + ".jpg"
	w := get(link)
	if w.Code != http.StatusOK || !bytes.Equal(w.Body.Bytes(), raw) || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("picture: %d %s (%d bytes)", w.Code, w.Header().Get("Content-Type"), w.Body.Len())
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatal("the browser keeps the picture")
	}
	if w := get(link, "If-None-Match", `"`+hash+`"`); w.Code != http.StatusNotModified {
		t.Fatalf("cached copy: %d", w.Code)
	}
	// another user's conversation, a made-up signature, another type
	for _, bad := range []string{
		"/conversation/media/6/9/" + hash + "." + mediaSignature(5, 9, hash) + ".jpg",
		"/conversation/media/5/9/" + hash + "." + strings.Repeat("0", 32) + ".jpg",
		"/conversation/media/5/9/" + hash + "." + mediaSignature(5, 9, hash) + ".svg",
		"/conversation/media/5/8/" + hash + "." + mediaSignature(5, 8, hash) + ".jpg",
	} {
		if w := get(bad); w.Code != http.StatusNotFound {
			t.Fatalf("%s: %d", bad, w.Code)
		}
	}
}

func TestConversationAnswerIsCompressed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	text := strings.Repeat("一段很长的回答。", 2000)
	engine.GET("/x", func(c *gin.Context) { writeJSON(c, gin.H{"status": true, "data": text}) })

	r := httptest.NewRequest(http.MethodGet, "/x", nil)
	r.Header.Set("Accept-Encoding", "gzip, deflate, br")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, r)
	if w.Header().Get("Content-Encoding") != "gzip" || w.Body.Len() > len(text)/5 {
		t.Fatalf("not compressed: %q, %d bytes", w.Header().Get("Content-Encoding"), w.Body.Len())
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := io.ReadAll(zr)
	var got struct {
		Data string `json:"data"`
	}
	if json.Unmarshal(plain, &got) != nil || got.Data != text {
		t.Fatal("the answer is intact")
	}

	r = httptest.NewRequest(http.MethodGet, "/x", nil)
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, r)
	if w.Header().Get("Content-Encoding") != "" || !strings.Contains(w.Body.String(), "一段很长的回答") {
		t.Fatal("plain when gzip is not accepted")
	}
}

func TestFindDataImages(t *testing.T) {
	text := "a data:image/png;base64,QUJD= b ![x](data:image/jpeg;base64,QUJDRA==) data:image/;base64,AA data:image/png;base64, data:text/plain;base64,QQ data:image/png;base64,QQ==="
	found := findDataImages(text)
	if len(found) != 3 {
		t.Fatalf("found %d: %+v", len(found), found)
	}
	want := []string{"data:image/png;base64,QUJD=", "data:image/jpeg;base64,QUJDRA==", "data:image/png;base64,QQ=="}
	for i, image := range found {
		if text[image.start:image.end] != want[i] {
			t.Fatalf("picture %d: %q", i, text[image.start:image.end])
		}
	}
	if found[1].kind != "jpeg" || found[1].payload != "QUJDRA==" {
		t.Fatalf("kind/payload: %+v", found[1])
	}
}

func TestLightConversationIsQuick(t *testing.T) {
	var messages []globals.Message
	for i := 0; i < 4; i++ {
		_, photo := testPicture(byte(i), 1300<<10) // 1.7 MB as base64
		messages = append(messages, globals.Message{Role: globals.User, Content: "```file\n[[p.jpg]]\n" + photo + "\n```\n\n看看"})
	}
	start := time.Now()
	light := lightMessages(1, 1, messages)
	if took := time.Since(start); took > 300*time.Millisecond {
		t.Fatalf("7 MB of pictures took %v", took)
	}
	if strings.Contains(light[3].Content, "base64") {
		t.Fatal("replaced")
	}
}

func TestPresetStaysInTheWindow(t *testing.T) {
	msgs := []globals.Message{{Role: globals.System, Content: "你是英语翻译，把所有内容翻译成英文"}}
	for i := 0; i < 12; i++ {
		msgs = append(msgs, globals.Message{Role: globals.User, Content: "问题"}, globals.Message{Role: globals.Assistant, Content: "回答"})
	}
	c := &Conversation{Message: msgs, Context: 8}
	got := c.GetChatMessage(false)
	if len(got) != 9 || got[0].Role != globals.System || got[1].Role != globals.User {
		t.Fatalf("the preset and the last 8 messages: %d %+v", len(got), got[:2])
	}
	if r := c.GetChatMessage(true); r[0].Role != globals.System {
		t.Fatal("also when the answer is written again")
	}
	short := &Conversation{Message: msgs[:5], Context: 8}
	if got := short.GetChatMessage(false); len(got) != 5 {
		t.Fatal("a short conversation is sent whole")
	}
	none := &Conversation{Message: msgs[1:], Context: 8}
	if got := none.GetChatMessage(false); len(got) != 8 || got[0].Role != globals.User {
		t.Fatal("without a preset: the last 8")
	}
}
