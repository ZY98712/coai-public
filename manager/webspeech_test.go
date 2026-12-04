package manager

import (
	"chat/channel"
	"chat/utils"
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

func speechTestSite(t *testing.T, upstream *httptest.Server) (*gin.Engine, *sql.DB) {
	t.Helper()
	db := realtimeTestDB(t, upstream.URL)
	viper.Set("channel", []map[string]interface{}{
		{"id": 1, "name": "openai-test", "type": "openai", "priority": 0, "weight": 1, "models": []string{"tts-1"},
			"retry": 1, "secret": "sk-upstream", "endpoint": upstream.URL, "state": true, "group": []string{}},
	})
	channel.InitManager()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) { c.Set("db", db); c.Set("user", "alice"); c.Set("agent", "token"); c.Next() })
	engine.POST("/audio/speech", WebSpeechAPI)
	return engine, db
}

func TestWebSpeechChargesPerCharacter(t *testing.T) {
	var got map[string]interface{}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" || r.Header.Get("Authorization") != "Bearer sk-upstream" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		if got["input"] == "坏" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write([]byte("ID3fake-mp3"))
	}))
	defer upstream.Close()
	engine, db := speechTestSite(t, upstream)
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/audio/speech", strings.NewReader(body)))
		return w
	}
	balance := func() float64 {
		var q float64
		_ = db.QueryRow(`SELECT quota FROM quota WHERE user_id = 2`).Scan(&q)
		return q
	}

	text := "你好，我能听到你。今天想聊点什么？"
	w := post(`{"input":"` + text + `","voice":"onyx"}`)
	if w.Code != http.StatusOK || w.Body.String() != "ID3fake-mp3" || w.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("speech: %d %q", w.Code, w.Body.String())
	}
	if got["model"] != "tts-1" || got["voice"] != "onyx" || got["response_format"] != "mp3" || got["input"] != text {
		t.Fatalf("upstream body: %v", got)
	}
	// tts-1: $15 per million characters
	want := float64(len([]rune(text))) * 15 / 1e6 * utils.UpstreamPointsPerUSD
	if spent := 100 - balance(); math.Abs(spent-want) > 0.001 {
		t.Fatalf("charged %.5f, want %.5f", spent, want)
	}
	if w.Header().Get("X-Quota") == "" {
		t.Fatal("the charge is reported to the page")
	}

	before := balance()
	_ = post(`{"input":"x","voice":"<script>"}`)
	if got["voice"] != "nova" {
		t.Fatalf("unknown voice falls back to nova: %v", got["voice"])
	}
	before = balance()
	for _, bad := range []string{`{"input":""}`, `{"input":"` + strings.Repeat("长", 601) + `"}`, `{"input":"坏"}`, `not json`} {
		w := post(bad)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":false`) {
			t.Fatalf("%.30s: %d %s", bad, w.Code, w.Body.String())
		}
	}
	if balance() != before {
		t.Fatal("refused or failed requests are not charged")
	}
}
