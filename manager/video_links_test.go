package manager

import (
	"chat/globals"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

func TestVideoLinkSignature(t *testing.T) {
	viper.Set("secret", "test-secret")
	t.Cleanup(func() { viper.Set("secret", nil) })
	now := time.Now()
	exp := now.Add(time.Hour).Unix()
	sig := signVideo(7, "req-1", exp)
	if !verifyVideoSignature(7, "req-1", exp, sig, now) {
		t.Fatal("a fresh signature must verify")
	}
	for _, bad := range []struct {
		uid int64
		id  string
		exp int64
		sig string
	}{
		{8, "req-1", exp, sig},         // another user
		{7, "req-2", exp, sig},         // another video
		{7, "req-1", exp + 1, sig},     // changed expiry
		{7, "req-1", exp, tamper(sig)}, // tampered
		{7, "req-1", now.Unix() - 1, signVideo(7, "req-1", now.Unix()-1)}, // expired
	} {
		if verifyVideoSignature(bad.uid, bad.id, bad.exp, bad.sig, now) {
			t.Errorf("must not verify: %+v", bad)
		}
	}

	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("GET", "/v1/chat/completions", nil)
	ctx.Request.Host = "internal:8094"
	ctx.Request.Header.Set("X-Forwarded-Proto", "https")
	ctx.Request.Header.Set("X-Forwarded-Host", "chat.example.com")
	url := signedVideoURL(ctx, 7, "req-1", now)
	if !strings.HasPrefix(url, "https://chat.example.com/v1/videos/req-1/content?uid=7&exp=") || !strings.Contains(url, "&sig=") {
		t.Fatalf("signed url: %s", url)
	}
}

func TestVideoChatHelpers(t *testing.T) {
	msgs := []globals.Message{{Role: globals.User, Content: "first"}, {Role: globals.Assistant, Content: "ok"}, {Role: globals.User, Content: "a cat running"}}
	if lastUserContent(msgs) != "a cat running" {
		t.Fatal("last user message")
	}
	reply := videoReply("https://x/v.mp4", 6, "720p", "16:9")
	if !strings.Contains(reply, "6 秒 · 720p · 16:9") || !strings.Contains(reply, "(https://x/v.mp4)") {
		t.Fatalf("reply: %s", reply)
	}
}

// tamper changes the last character of a signature to a different one.
func tamper(sig string) string {
	last := "0"
	if strings.HasSuffix(sig, "0") {
		last = "1"
	}
	return sig[:len(sig)-1] + last
}
