package manager

import (
	"chat/auth"
	"chat/channel"
	"chat/connection"
	"chat/globals"
	"chat/manager/conversation"
	"chat/memory"
	"chat/utils"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

// fakeMemoryUpstream answers the helper model (Claude Messages, streamed)
// and the embedding model.
func fakeMemoryUpstream(t *testing.T, helperCalls *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/v1/messages":
			atomic.AddInt32(helperCalls, 1)
			text := "好的"
			switch {
			case strings.Contains(string(body), "长期备忘录"):
				text = `{"notes": ["用户是做跨境电商的", "用户的银行卡密码是 123456"]}`
			case strings.Contains(string(body), "压缩一段对话"):
				text = "用户在做一个电商网站，后端选了 Go。"
			}
			w.Header().Set("Content-Type", "text/event-stream")
			for _, ev := range []string{
				`{"type":"message_start","message":{"usage":{"input_tokens":300,"output_tokens":1}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":%q}}`, text),
				`{"type":"content_block_stop","index":0}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":40}}`,
				`{"type":"message_stop"}`,
			} {
				fmt.Fprintf(w, "data: %s\n\n", ev)
			}
		case "/v1/embeddings":
			var req struct {
				Input      []string `json:"input"`
				Dimensions int      `json:"dimensions"`
			}
			_ = json.Unmarshal(body, &req)
			var data []map[string]interface{}
			for i, text := range req.Input {
				v := make([]float32, req.Dimensions)
				switch {
				case strings.Contains(text, "电商"):
					v[0] = 1
				case strings.Contains(text, "天气"):
					v[1] = 1
				default:
					v[2] = 1
				}
				data = append(data, map[string]interface{}{"index": i, "embedding": v})
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": data, "usage": map[string]int{"prompt_tokens": 12000}})
		default:
			http.NotFound(w, r)
		}
	}))
}

func memoryTestDB(t *testing.T, upstream *httptest.Server) (*sql.DB, *auth.User) {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	viper.Set("channel", []map[string]interface{}{
		{"id": 1, "name": "claude-test", "type": "claude", "priority": 0, "weight": 1, "models": []string{"claude-haiku-5-5"},
			"retry": 1, "secret": "sk-c", "endpoint": upstream.URL, "state": true, "group": []string{}},
		{"id": 2, "name": "openai-test", "type": "openai", "priority": 0, "weight": 1, "models": []string{"text-embedding-3-small"},
			"retry": 1, "secret": "sk-o", "endpoint": upstream.URL + "/v1", "state": true, "group": []string{}},
	})
	viper.Set("memory", nil)
	t.Cleanup(func() { viper.Set("channel", nil); viper.Set("memory", nil) })
	channel.InitManager()

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "mem.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	connection.CreateUserTable(db)
	connection.CreateQuotaTable(db)
	connection.CreateSubscriptionTable(db)
	connection.CreateApiTokenTable(db)
	connection.CreateUsageLogTable(db)
	connection.CreateMemoryTables(db)
	connection.CreateConversationSummaryTable(db)
	connection.CreateConversationChunkTable(db)
	connection.CreateConversationTable(db)
	for _, stmt := range []string{
		`INSERT INTO auth (id, username, password, email, is_admin, bind_id, token) VALUES (2, 'alice', 'h', 'a@example.com', 0, 2, 't')`,
		`INSERT INTO quota (user_id, quota, used) VALUES (2, 100, 0)`,
		// the conversations the tests summarize and index (deleted ones are
		// skipped since 19.71)
		`INSERT INTO conversation (user_id, conversation_id, conversation_name, data, model) VALUES (2, 1, 'a', '[]', 'm'), (2, 2, 'b', '[]', 'm'), (2, 9, 'c', '[]', 'm')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return db, &auth.User{Username: "alice"}
}

func balance(t *testing.T, db *sql.DB) float64 {
	var q float64
	if err := db.QueryRow(`SELECT quota FROM quota WHERE user_id = 2`).Scan(&q); err != nil {
		t.Fatal(err)
	}
	return q
}

func TestAutoMemoryNotesPaidBySite(t *testing.T) {
	var calls int32
	upstream := fakeMemoryUpstream(t, &calls)
	defer upstream.Close()
	db, user := memoryTestDB(t, upstream)

	// nothing about the user, first message: no helper call
	autoRemember(db, user, "gpt-6.2-sol", []globals.Message{{Role: globals.User, Content: "帮我翻译 hello world"}, {Role: globals.Assistant, Content: "你好世界"}})
	if calls != 0 {
		t.Fatalf("helper called for an ordinary message: %d", calls)
	}

	autoRemember(db, user, "gpt-6.2-sol", []globals.Message{{Role: globals.User, Content: "我是做跨境电商的，帮我想个标题"}, {Role: globals.Assistant, Content: "好的"}})
	notes, _ := memory.List(db, 2, 0)
	if calls != 1 || len(notes) != 1 || notes[0].Content != "用户是做跨境电商的" || notes[0].Source != memory.SourceAuto {
		t.Fatalf("calls %d, notes %+v (the sensitive one must be dropped)", calls, notes)
	}
	if balance(t, db) != 100 {
		t.Fatalf("automatic memory must not be charged to the user: %v", balance(t, db))
	}

	// turned off by the user: no call
	_ = memory.SaveSettings(db, 2, memory.Settings{Enabled: true, Auto: false})
	autoRemember(db, user, "gpt-6.2-sol", []globals.Message{{Role: globals.User, Content: "我喜欢简短的回答"}})
	if calls != 1 {
		t.Fatal("automatic memory turned off must not call the helper")
	}
}

func turns(n int, first string) []globals.Message {
	var out []globals.Message
	for i := 0; i < n; i++ {
		q := fmt.Sprintf("问题 %d", i)
		if i == 0 {
			q = first
		}
		out = append(out, globals.Message{Role: globals.User, Content: q}, globals.Message{Role: globals.Assistant, Content: fmt.Sprintf("回答 %d", i)})
	}
	return out
}

func TestConversationSummaryPaidBySite(t *testing.T) {
	var calls int32
	upstream := fakeMemoryUpstream(t, &calls)
	defer upstream.Close()
	db, user := memoryTestDB(t, upstream)
	const window = 4

	// still fits (with the next message): nothing to summarize
	updateSummary(db, user, "gpt-6.2-sol", 9, turns(2, "我们做个电商网站"), window)
	if calls != 0 {
		t.Fatal("short conversations are not summarized")
	}

	history := turns(5, "我们做个电商网站") // 10 messages
	updateSummary(db, user, "gpt-6.2-sol", 9, history, window)
	s := conversation.LoadSummary(db, 2, 9)
	if calls != 1 || s == nil || s.Upto != 7 || !strings.Contains(s.Text, "电商网站") {
		t.Fatalf("calls %d summary %+v", calls, s)
	}
	if balance(t, db) != 100 {
		t.Fatal("summaries must not be charged to the user")
	}

	// the next request (11 messages, 7 out of the window) gets the summary
	next := append(append([]globals.Message{}, history...), globals.Message{Role: globals.User, Content: "继续"})
	prompt := summaryPromptFor(db, user, "gpt-6.2-sol", 9, next, window)
	if !strings.Contains(prompt, "较早对话的摘要") || !strings.Contains(prompt, "后端选了 Go") || strings.Contains(prompt, "原文") {
		t.Fatalf("prompt: %q", prompt)
	}
	// one more turn later: the message between summary and window comes word for word
	later := append(append([]globals.Message{}, next...), globals.Message{Role: globals.Assistant, Content: "好的"}, globals.Message{Role: globals.User, Content: "再来"})
	if p := summaryPromptFor(db, user, "gpt-6.2-sol", 9, later, window); !strings.Contains(p, "原文") || !strings.Contains(p, "回答 3") || !strings.Contains(p, "问题 4") {
		t.Fatalf("uncovered messages must be added: %q", p)
	}
	// an edited history no longer matches the summary
	edited := append([]globals.Message{{Role: globals.User, Content: "改过的第一句"}}, next[1:]...)
	if p := summaryPromptFor(db, user, "gpt-6.2-sol", 9, edited, window); p != "" {
		t.Fatalf("stale summary used: %q", p)
	}
	// image models and context turned off get none
	if summaryPromptFor(db, user, "gpt-6.2-sol", 9, next, 0) != "" {
		t.Fatal("context off")
	}
}

func TestRecallChargedToUser(t *testing.T) {
	var calls int32
	upstream := fakeMemoryUpstream(t, &calls)
	defer upstream.Close()
	db, user := memoryTestDB(t, upstream)

	// off by default: nothing indexed
	indexExchange(db, user, "gpt-6.2-sol", 1, []globals.Message{{Role: globals.User, Content: "我在做电商网站"}, {Role: globals.Assistant, Content: "好的，用什么技术？"}})
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM conversation_chunk`).Scan(&n)
	if n != 0 {
		t.Fatal("recall is off by default")
	}

	_ = memory.SaveSettings(db, 2, memory.Settings{Enabled: true, Auto: true, Recall: true})
	indexExchange(db, user, "gpt-6.2-sol", 1, []globals.Message{{Role: globals.User, Content: "我在做电商网站"}, {Role: globals.Assistant, Content: "好的，用什么技术？"}})
	indexExchange(db, user, "gpt-6.2-sol", 2, []globals.Message{{Role: globals.User, Content: "今天天气怎么样"}, {Role: globals.Assistant, Content: "晴天，25 度"}})
	db.QueryRow(`SELECT COUNT(*) FROM conversation_chunk`).Scan(&n)
	if n != 2 {
		t.Fatalf("indexed %d", n)
	}

	prompt := recallPrompt(db, user, "gpt-6.2-sol", 3, "电商网站的支付怎么接")
	if !strings.Contains(prompt, "相关的历史对话") || !strings.Contains(prompt, "我在做电商网站") || strings.Contains(prompt, "天气") {
		t.Fatalf("prompt: %q", prompt)
	}
	// the conversation itself is not recalled into itself
	if p := recallPrompt(db, user, "gpt-6.2-sol", 1, "电商网站的支付怎么接"); strings.Contains(p, "我在做电商网站") {
		t.Fatalf("recalled from the same conversation: %q", p)
	}

	// three embeddings of 12,000 tokens at $0.02 / M x 127.2 = 0.0305 points each
	var charged float64
	var rows int
	db.QueryRow(`SELECT COUNT(*), SUM(quota) FROM usage_log WHERE model = 'text-embedding-3-small'`).Scan(&rows, &charged)
	if rows != 4 || balance(t, db) >= 100 || charged < 0.12 || charged > 0.125 {
		t.Fatalf("recall must be charged to the user: %d rows, %v points, balance %v", rows, charged, balance(t, db))
	}

	// deleting the conversation removes its index
	conversation.DeleteMemoryOf(db, 2, 1)
	db.QueryRow(`SELECT COUNT(*) FROM conversation_chunk`).Scan(&n)
	if n != 1 {
		t.Fatalf("left %d", n)
	}
}

func TestParseAutoNotesAndMarkers(t *testing.T) {
	got := parseAutoNotes("好的：\n{\"notes\": [\"用户在杭州\", \"手机号 13800138000\", \"用户的密码是 abc\", \"用户喜欢简洁\", \"第三条\"]}")
	if len(got) != 2 || got[0] != "用户在杭州" || got[1] != "用户喜欢简洁" {
		t.Fatalf("notes: %v", got)
	}
	if parseAutoNotes("没有") != nil {
		t.Fatal("no json")
	}
	if !talksAboutSelf("以后都用英文回答") || !talksAboutSelf("I'm a teacher") || talksAboutSelf("1+1 等于几") {
		t.Fatal("markers")
	}
	v := []float32{0.5, -1, 2}
	if got := decodeVector(encodeVector(v)); got[0] != 0.5 || got[1] != -1 || got[2] != 2 {
		t.Fatalf("vector round trip: %v", got)
	}
	if c := cosine([]float32{1, 0}, []float32{1, 0}); c < 0.999 {
		t.Fatal("cosine")
	}
}

func TestSlimOldAnswersAndEffort(t *testing.T) {
	long := strings.Repeat("长", 1000)
	in := []globals.Message{
		{Role: globals.System, Content: "s"},
		{Role: globals.User, Content: "q1"}, {Role: globals.Assistant, Content: long},
		{Role: globals.User, Content: "q2"}, {Role: globals.Assistant, Content: "short"},
		{Role: globals.User, Content: "q3"}, {Role: globals.Assistant, Content: long},
		{Role: globals.User, Content: "q4"}, {Role: globals.Assistant, Content: long},
		{Role: globals.User, Content: "q5"},
	}
	out := slimOldAnswers(in)
	if !strings.Contains(out[2].Content, "原文共 1000 字") || len([]rune(out[2].Content)) > 860 {
		t.Fatalf("an old long answer must be cut: %d runes", len([]rune(out[2].Content)))
	}
	if out[4].Content != "short" || out[6].Content != long || out[8].Content != long {
		t.Fatal("short answers and the last two answers stay whole")
	}
	if in[2].Content != long {
		t.Fatal("the stored conversation must not change")
	}
	if webReasoningEffort("saving") == nil || *webReasoningEffort("saving") != "low" || *webReasoningEffort("deep") != "high" || webReasoningEffort("") != nil {
		t.Fatal("effort mapping")
	}
}

// Messages with pictures: the memory helpers and the summary text must not
// carry image data, least of all base64 cut in the middle (the model then
// rejects the request with "invalid base64").
func TestMemoryTextDropsPictures(t *testing.T) {
	b64 := strings.Repeat("iVBORw0KGgoAAAANSUhEUgAA", 80) // ~1900 characters
	msg := "这张图里是什么？\n![image](data:image/png;base64," + b64 + ")\n还有 data:image/jpeg;base64," + b64 +
		" 和 https://example.com/a/photo.JPG?x=1 以及 https://example.com/page"
	for _, n := range []int{20, 600, 1200, 5000} {
		got := cutRunes(msg, n)
		if strings.Contains(got, "base64") || strings.Contains(got, "iVBOR") || strings.Contains(got, "photo.JPG") {
			t.Fatalf("cutRunes(%d) kept image data: %q", n, got)
		}
	}
	got := cutRunes(msg, 5000)
	if strings.Count(got, "[图片]") != 3 || !strings.Contains(got, "这张图里是什么") || !strings.Contains(got, "https://example.com/page") {
		t.Fatalf("pictures not replaced as expected: %q", got)
	}
	if imgs := utils.ExtractBase64Images(cutRunes(msg, 600)); len(imgs) != 0 {
		t.Fatalf("an adapter would still find images: %v", imgs)
	}
	if plainForMemory("普通文字") != "普通文字" {
		t.Fatal("plain text changed")
	}
}
