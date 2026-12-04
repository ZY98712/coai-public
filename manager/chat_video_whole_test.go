package manager

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// A video asked for without stream gets its status at once and spaces
// while it is made, so proxies do not cut the request (19.71).
func TestVideoChatWholeKeepsTheConnectionOpen(t *testing.T) {
	old := videoKeepAlive
	videoKeepAlive = 10 * time.Millisecond
	t.Cleanup(func() { videoKeepAlive = old })
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)

	generate := func() (RelayVideoJob, error) {
		time.Sleep(60 * time.Millisecond)
		return RelayVideoJob{}, errors.New("blocked by the provider")
	}
	lost := false
	sendVideoChatWhole(c, RelayForm{Model: "grok-imagine-video"}, nil, nil, nil, "x", 1,
		generate, func(RelayVideoJob) string { return "" }, func() { lost = true })

	body := w.Body.String()
	if w.Code != 200 || !strings.HasPrefix(body, " ") {
		t.Fatalf("status at once and spaces first: %d %q", w.Code, body)
	}
	var resp RelayErrorResponse
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &resp); err != nil || resp.Error.Message != "blocked by the provider" {
		t.Fatalf("the error is sent as JSON: %v %q", err, body)
	}
	if !lost {
		t.Fatal("a failed video is noted")
	}
}
