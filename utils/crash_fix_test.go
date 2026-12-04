package utils

import (
	"chat/globals"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// 19.70: pings are skipped in a loop. ReadForm used to call itself once per
// ping, so a client sending only pings overflowed the stack and stopped the
// whole server. With a small stack limit the old code dies here.
func TestReadFormSkipsManyPings(t *testing.T) {
	old := debug.SetMaxStack(512 << 10)
	defer debug.SetMaxStack(old)

	gin.SetMode(gin.TestMode)
	type form struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	got := make(chan *form, 1)
	r := gin.New()
	r.GET("/ws", func(c *gin.Context) {
		conn := NewWebsocket(c, false)
		f, _ := ReadForm[form](conn)
		got <- f
	})
	server := httptest.NewServer(r)
	defer server.Close()
	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws", http.Header{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for i := 0; i < 20000; i++ {
		if err := client.WriteMessage(websocket.TextMessage, []byte(`{"type":"ping"}`)); err != nil {
			t.Fatal(err)
		}
	}
	_ = client.WriteMessage(websocket.TextMessage, []byte(`{"type":"chat","message":"hi"}`))
	select {
	case f := <-got:
		if f == nil || f.Type != "chat" || f.Message != "hi" {
			t.Fatalf("form %+v", f)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("no form")
	}
}

// 19.70: without any tokenizer (its dictionary could not be downloaded)
// the count is estimated; it used to recurse forever. Run in a child
// process with an empty cache and no network, so the dictionary is missing.
func TestTokenCountWithoutDictionary(t *testing.T) {
	if os.Getenv("TOKENIZER_OFFLINE_CHILD") == "1" {
		n := NumTokensFromMessages([]globals.Message{{Role: "user", Content: "你好，这是一段测试文字 hello world"}}, "some-unknown-model", false)
		if n <= 0 {
			t.Fatalf("tokens %d", n)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestTokenCountWithoutDictionary$", "-test.count=1")
	cmd.Env = append(os.Environ(), "TOKENIZER_OFFLINE_CHILD=1", "TIKTOKEN_CACHE_DIR="+t.TempDir(),
		"HTTPS_PROXY=http://127.0.0.1:1", "HTTP_PROXY=http://127.0.0.1:1", "NO_PROXY=", "https_proxy=http://127.0.0.1:1", "no_proxy=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child failed: %v\n%s", err, lastLines(string(out), 8))
	}
	if rough := roughTokens([]globals.Message{{Role: "user", Content: strings.Repeat("中", 300)}}, 3, false); rough < 300 {
		t.Fatalf("rough estimate too low: %d", rough)
	}
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
