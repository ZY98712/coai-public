package manager

import (
	"chat/adapter/openai"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
)

// Signed video links let chat clients open a generated video without an API
// key: /v1/videos/{id}/content?uid=&exp=&sig=, valid for 30 days.

const videoLinkLifetime = 30 * 24 * time.Hour

func videoLinkKey() []byte {
	sum := sha256.Sum256([]byte("coai-video-link:" + viper.GetString("secret")))
	return sum[:]
}

func signVideo(uid int64, id string, exp int64) string {
	mac := hmac.New(sha256.New, videoLinkKey())
	fmt.Fprintf(mac, "%d:%s:%d", uid, id, exp)
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

func verifyVideoSignature(uid int64, id string, exp int64, sig string, now time.Time) bool {
	return now.Unix() <= exp && hmac.Equal([]byte(signVideo(uid, id, exp)), []byte(sig))
}

// requestBaseURL is the site address the client used (behind Caddy).
func requestBaseURL(c *gin.Context) string {
	scheme := c.GetHeader("X-Forwarded-Proto")
	if scheme == "" {
		scheme = "http"
		if c.Request.TLS != nil {
			scheme = "https"
		}
	}
	host := c.GetHeader("X-Forwarded-Host")
	if host == "" {
		host = c.Request.Host
	}
	return scheme + "://" + strings.Split(host, ",")[0]
}

func signedVideoURL(c *gin.Context, uid int64, id string, now time.Time) string {
	exp := now.Add(videoLinkLifetime).Unix()
	return fmt.Sprintf("%s/v1/videos/%s/content?uid=%d&exp=%d&sig=%s", requestBaseURL(c), id, uid, exp, signVideo(uid, id, exp))
}

// serveSignedVideo serves a video for a signed link; it reports whether the
// request carried a signature (answered either way).
func serveSignedVideo(c *gin.Context, id string) bool {
	sig := c.Query("sig")
	if sig == "" {
		return false
	}
	uid, _ := strconv.ParseInt(c.Query("uid"), 10, 64)
	exp, _ := strconv.ParseInt(c.Query("exp"), 10, 64)
	if !verifyVideoSignature(uid, id, exp, sig, time.Now()) {
		sendErrorResponse(c, fmt.Errorf("this video link is invalid or has expired"), "permission_error")
		return true
	}
	path, err := openai.VideoStoragePath(uid, id)
	if err == nil {
		if info, statErr := os.Stat(path); statErr == nil && !info.IsDir() {
			c.Header("Content-Type", "video/mp4")
			c.File(path)
			return true
		}
	}
	sendErrorResponse(c, fmt.Errorf("video not found"), "invalid_request_error")
	return true
}
