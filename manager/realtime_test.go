package manager

import (
	"chat/channel"
	"chat/connection"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/spf13/viper"
)

func TestRealtimeCost(t *testing.T) {
	var u utils.RealtimeUsage
	u.InputTokens = 1100
	u.OutputTokens = 1550
	u.InputTokenDetails.AudioTokens = 1000
	u.InputTokenDetails.TextTokens = 100
	u.InputTokenDetails.CachedTokens = 200
	u.InputTokenDetails.CachedTokensDetails = &struct {
		AudioTokens int `json:"audio_tokens"`
		TextTokens  int `json:"text_tokens"`
		ImageTokens int `json:"image_tokens"`
	}{AudioTokens: 200}
	u.OutputTokenDetails.AudioTokens = 1500
	u.OutputTokenDetails.TextTokens = 50

	// mini: 800 audio × $10 + 200 cached × $0.30 + 100 text × $0.60 +
	// 1500 audio out × $20 + 50 text out × $2.40, per million
	got, ok := utils.RealtimeCost("gpt-realtime-2.1-mini", u)
	if !ok || math.Abs(got-0.03824) > 1e-9 {
		t.Fatalf("mini cost = %v, want 0.03824", got)
	}
	got, _ = utils.RealtimeCost("gpt-realtime-2.1", u)
	want := (800*32 + 200*0.40 + 100*4.0 + 1500*64 + 50*24.0) / 1e6
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("2.1 cost = %v, want %v", got, want)
	}
	if _, ok := utils.RealtimeCost("gpt-6.2-sol", u); ok {
		t.Fatal("not a realtime model")
	}
	// no breakdown at all: input counted as audio, output as audio
	var bare utils.RealtimeUsage
	bare.InputTokens, bare.OutputTokens = 1000, 1000
	got, _ = utils.RealtimeCost("gpt-realtime-2.1-mini", bare)
	if math.Abs(got-(1000*10+1000*20)/1e6) > 1e-9 {
		t.Fatalf("bare usage cost = %v", got)
	}
}

func TestRealtimeSessionKeepsItsModel(t *testing.T) {
	r := &realtimeCall{}
	out := r.sanitizeClient([]byte(`{"type":"session.update","session":{"type":"transcription","model":"gpt-realtime-2.1","instructions":"hi"}}`))
	var msg struct {
		Session map[string]any `json:"session"`
	}
	if err := json.Unmarshal(out, &msg); err != nil {
		t.Fatal(err)
	}
	if _, ok := msg.Session["model"]; ok || msg.Session["type"] != "realtime" || msg.Session["instructions"] != "hi" {
		t.Fatalf("session.update not cleaned: %s", out)
	}
	audio := []byte(`{"type":"input_audio_buffer.append","audio":"AAAA"}`)
	if string(r.sanitizeClient(audio)) != string(audio) {
		t.Fatal("other events pass unchanged")
	}
}

func TestVoiceNoteOnLatestMessage(t *testing.T) {
	in := []globals.Message{{Role: globals.System, Content: "s"}, {Role: globals.User, Content: "a"}, {Role: globals.Assistant, Content: "b"}, {Role: globals.User, Content: "能听到吗"}}
	out := withVoiceNote(in)
	if !strings.HasPrefix(out[3].Content, "[语音对话]") || !strings.HasSuffix(out[3].Content, "能听到吗") || out[1].Content != "a" {
		t.Fatalf("voice note: %+v", out)
	}
	if in[3].Content != "能听到吗" {
		t.Fatal("the conversation itself is not changed")
	}
}

// fakeRealtimeUpstream plays OpenAI's side of a short call.
func fakeRealtimeUpstream(t *testing.T, seen *sync.Map) *httptest.Server {
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/realtime" {
			http.NotFound(w, r)
			return
		}
		seen.Store("model", r.URL.Query().Get("model"))
		seen.Store("auth", r.Header.Get("Authorization"))
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		send := func(s string) { _ = conn.WriteMessage(websocket.TextMessage, []byte(s)) }
		send(`{"type":"session.created","session":{"type":"realtime"}}`)
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var ev map[string]any
			_ = json.Unmarshal(data, &ev)
			switch ev["type"] {
			case "session.update":
				seen.Store("session.update", string(data))
				send(`{"type":"session.updated","session":{"type":"realtime","audio":{"input":{"transcription":{"model":"gpt-4o-mini-transcribe"}}}}}`)
			case "input_audio_buffer.append":
				send(`{"type":"input_audio_buffer.speech_started"}`)
				// "type" last on purpose: key order is not guaranteed
				send(`{"transcript":"你好","usage":{"type":"duration","seconds":6},"type":"conversation.item.input_audio_transcription.completed"}`)
				send(`{"type":"response.output_audio.delta","delta":"AAAA"}`)
				send(`{"response":{"status":"completed","usage":{"total_tokens":2650,"input_tokens":1100,"output_tokens":1550,` +
					`"input_token_details":{"audio_tokens":1000,"text_tokens":100,"cached_tokens":200,"cached_tokens_details":{"audio_tokens":200}},` +
					`"output_token_details":{"audio_tokens":1500,"text_tokens":50}}},"type":"response.done"}`)
			}
		}
	}))
}

func realtimeTestDB(t *testing.T, upstream string) *sql.DB {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	viper.Set("channel", []map[string]interface{}{
		{"id": 1, "name": "openai-test", "type": "openai", "priority": 0, "weight": 1, "models": []string{"gpt-realtime-2.1-mini"},
			"retry": 1, "secret": "sk-upstream", "endpoint": upstream, "state": true, "group": []string{}},
	})
	t.Cleanup(func() { viper.Set("channel", nil) })
	channel.InitManager()

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "rt.db")+"?_busy_timeout=5000")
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
	for _, stmt := range []string{
		`INSERT INTO auth (id, username, password, email, is_admin, bind_id, token) VALUES (2, 'alice', 'h', 'a@example.com', 0, 2, 't')`,
		`INSERT INTO quota (user_id, quota, used) VALUES (2, 100, 0)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestRealtimeRelayChargesEachAnswer(t *testing.T) {
	var seen sync.Map
	upstream := fakeRealtimeUpstream(t, &seen)
	defer upstream.Close()
	db := realtimeTestDB(t, upstream.URL)

	finished := make(chan struct{})
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		c.Set("db", db)
		c.Set("user", "alice")
		c.Set("agent", "api")
		c.Next()
	})
	engine.GET("/v1/realtime", func(c *gin.Context) {
		RealtimeRelayAPI(c)
		close(finished)
	})
	site := httptest.NewServer(engine)
	defer site.Close()

	dialer := websocket.Dialer{Subprotocols: []string{"realtime"}}
	conn, resp, err := dialer.Dial("ws"+strings.TrimPrefix(site.URL, "http")+"/v1/realtime?model=gpt-realtime-2.1-mini", nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if resp.Header.Get("Sec-WebSocket-Protocol") != "realtime" {
		t.Fatal("the realtime sub-protocol is selected")
	}
	// trying to switch the session to the dearer model
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"session.update","session":{"type":"realtime","model":"gpt-realtime-2.1","audio":{"input":{"transcription":{"model":"gpt-4o-mini-transcribe"}}}}}`))
	_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"input_audio_buffer.append","audio":"AAAA"}`))
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if strings.Contains(string(data), `"response.done"`) {
			break
		}
	}
	time.Sleep(200 * time.Millisecond) // the charge happens right after forwarding
	_ = conn.Close()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("the call did not end after the caller left")
	}

	if m, _ := seen.Load("model"); m != "gpt-realtime-2.1-mini" {
		t.Fatalf("upstream model %v", m)
	}
	if a, _ := seen.Load("auth"); a != "Bearer sk-upstream" {
		t.Fatalf("upstream key %v", a)
	}
	s, _ := seen.Load("session.update")
	var update struct {
		Session map[string]any `json:"session"`
	}
	if s == nil || json.Unmarshal([]byte(s.(string)), &update) != nil {
		t.Fatalf("session.update did not reach upstream: %v", s)
	}
	if _, has := update.Session["model"]; has || !strings.Contains(s.(string), "gpt-4o-mini-transcribe") {
		t.Fatalf("the session model must be removed (the transcription model kept): %v", s)
	}

	// answer 0.03824 USD + transcription 6 s × $0.003/min = 0.03854 USD
	want := 100 - 0.03854*utils.UpstreamPointsPerUSD
	var quota float64
	if err := db.QueryRow(`SELECT quota FROM quota WHERE user_id = 2`).Scan(&quota); err != nil {
		t.Fatal(err)
	}
	if math.Abs(quota-want) > 0.01 {
		t.Fatalf("balance %.4f, want %.4f (holds must all be settled or released)", quota, want)
	}
	var logs int
	_ = db.QueryRow(`SELECT COUNT(*) FROM usage_log`).Scan(&logs)
	if logs != 1 {
		t.Fatalf("usage records = %d, want 1", logs)
	}
}

func TestRealtimeRelayRefusesUnknownModel(t *testing.T) {
	var seen sync.Map
	upstream := fakeRealtimeUpstream(t, &seen)
	defer upstream.Close()
	db := realtimeTestDB(t, upstream.URL)
	engine := gin.New()
	engine.Use(func(c *gin.Context) { c.Set("db", db); c.Set("user", "alice"); c.Set("agent", "api"); c.Next() })
	engine.GET("/v1/realtime", RealtimeRelayAPI)
	site := httptest.NewServer(engine)
	defer site.Close()
	_, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(site.URL, "http")+"/v1/realtime?model=gpt-6.2-sol", nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("a chat model is refused before the upgrade: %v %v", err, resp)
	}
	if _, called := seen.Load("model"); called {
		t.Fatal("upstream was not called")
	}
}
