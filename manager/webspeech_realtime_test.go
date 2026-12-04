package manager

import (
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"encoding/base64"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// fakeSpeechUpstream reads a sentence aloud the way a Realtime session does.
func fakeSpeechUpstream(t *testing.T, seen *sync.Map, pcm []byte) *httptest.Server {
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.Store("model", r.URL.Query().Get("model"))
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
			case "session.update", "conversation.item.create":
				seen.Store(ev["type"], string(data))
			case "response.create":
				half := len(pcm) / 2
				send(`{"type":"response.output_audio.delta","delta":"` + base64.StdEncoding.EncodeToString(pcm[:half]) + `"}`)
				send(`{"type":"response.output_audio.delta","delta":"` + base64.StdEncoding.EncodeToString(pcm[half:]) + `"}`)
				send(`{"type":"response.done","response":{"status":"completed","usage":{"total_tokens":620,"input_tokens":120,"output_tokens":500,` +
					`"input_token_details":{"text_tokens":120},"output_token_details":{"audio_tokens":500}}}}`)
			}
		}
	}))
}

// After OpenAI shuts down tts-1, the natural voice is read by
// gpt-realtime-2.1-mini through a Realtime session and billed by its usage.
func TestWebSpeechThroughRealtime(t *testing.T) {
	var seen sync.Map
	pcm := make([]byte, 4800) // 0.1 s of 24 kHz 16-bit audio
	for i := range pcm {
		pcm[i] = byte(i)
	}
	upstream := fakeSpeechUpstream(t, &seen, pcm)
	defer upstream.Close()
	db := realtimeTestDB(t, upstream.URL)

	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/audio/speech", nil)
	c.Set("db", db)
	user := &auth.User{ID: 2, Username: "alice"}
	channels := channelsOfType(realtimeSpeechModel, auth.GetGroup(db, user), globals.OpenAIChannelType)
	if len(channels) == 0 {
		t.Fatal("the test channel serves gpt-realtime-2.1-mini")
	}
	webSpeechRealtime(c, user, channels, "你好，今天天气不错。", "nova")

	body := w.Body.Bytes()
	if w.Code != 200 || w.Header().Get("Content-Type") != "audio/wav" || len(body) != 44+len(pcm) || string(body[:4]) != "RIFF" || string(body[44:]) != string(pcm) {
		t.Fatalf("wav: %d %s %d bytes", w.Code, w.Header().Get("Content-Type"), len(body))
	}
	if m, _ := seen.Load("model"); m != "gpt-realtime-2.1-mini" {
		t.Fatalf("model: %v", m)
	}
	update, _ := seen.Load("session.update")
	if s, _ := update.(string); !strings.Contains(s, `"voice":"marin"`) || !strings.Contains(s, "word for word") || !strings.Contains(s, `"output_modalities":["audio"]`) {
		t.Fatalf("session: %v", update)
	}
	item, _ := seen.Load("conversation.item.create")
	if s, _ := item.(string); !strings.Contains(s, "你好，今天天气不错。") {
		t.Fatalf("the text to read: %v", item)
	}
	var u utils.RealtimeUsage
	u.InputTokens, u.OutputTokens = 120, 500
	u.InputTokenDetails.TextTokens, u.OutputTokenDetails.AudioTokens = 120, 500
	usd, _ := utils.RealtimeCost("gpt-realtime-2.1-mini", u)
	var quota float64
	_ = db.QueryRow(`SELECT quota FROM quota WHERE user_id = 2`).Scan(&quota)
	if math.Abs((100-quota)-float64(utils.PointsForUSD(usd))) > 1e-3 {
		t.Fatalf("charged %v, want %v points", 100-quota, utils.PointsForUSD(usd))
	}
}

// Website calls transcribe with gpt-transcribe once the model they ask for
// is shut down (gpt-4o-mini-transcribe on 2027-02-26).
func TestRealtimeTranscriptionModelByDate(t *testing.T) {
	if got := realtimeTranscribeModel("gpt-4o-mini-transcribe"); got != "gpt-4o-mini-transcribe" && !globals.IsRetiredModel("gpt-4o-mini-transcribe") {
		t.Fatalf("before the shutdown it stays: %s", got)
	}
	if got := realtimeTranscribeModel("gpt-4-32k"); got != "gpt-transcribe" {
		t.Fatalf("a retired model is replaced: %s", got)
	}
	r := &realtimeCall{web: true}
	out := r.sanitizeClient([]byte(`{"type":"session.update","session":{"type":"realtime","audio":{"input":{"transcription":{"model":"gpt-4-32k"}}}}}`))
	if !strings.Contains(string(out), `"model":"gpt-transcribe"`) {
		t.Fatalf("website call: %s", out)
	}
	api := &realtimeCall{}
	if out := api.sanitizeClient([]byte(`{"type":"session.update","session":{"audio":{"input":{"transcription":{"model":"gpt-4-32k"}}}}}`)); strings.Contains(string(out), "gpt-transcribe") {
		t.Fatalf("an app's own choice is left alone: %s", out)
	}
}
