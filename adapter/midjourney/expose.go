package midjourney

import (
	"chat/globals"
	"chat/utils"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"net/http"
	"strings"
)

var whiteList []string

func SaveWhiteList(raw string) {
	arr := utils.Filter(strings.Split(raw, ","), func(s string) bool {
		return len(strings.TrimSpace(s)) > 0
	})

	for _, ip := range arr {
		if !utils.Contains(ip, whiteList) {
			whiteList = append(whiteList, ip)
		}
	}
}

func InWhiteList(ip string) bool {
	if len(whiteList) == 0 {
		return true
	}
	return utils.Contains(ip, whiteList)
}

func notifySign() string {
	key := sha256.Sum256([]byte("coai-mj-notify:" + viper.GetString("secret")))
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte("mj-notify"))
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// notifyAllowed: a callback from an allowed IP, or one that carries the
// signature of the link this site gave the proxy (19.101: with no allow list
// every callback was accepted).
func notifyAllowed(ip, sign string) bool {
	if len(whiteList) > 0 && utils.Contains(ip, whiteList) {
		return true
	}
	return hmac.Equal([]byte(sign), []byte(notifySign()))
}

func NotifyAPI(c *gin.Context) {
	if !notifyAllowed(c.ClientIP(), c.Query("sign")) {
		globals.Info(fmt.Sprintf("[midjourney] notify api: banned request from %s", c.ClientIP()))
		c.AbortWithStatus(http.StatusForbidden)
		return
	}

	var form NotifyForm
	if err := c.ShouldBindJSON(&form); err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	globals.Debug(fmt.Sprintf("[midjourney] notify api: get notify: %s (from: %s)", utils.Marshal(form), c.ClientIP()))

	if !utils.Contains(form.Status, []string{InProgress, Success, Failure}) {
		// ignore
		return
	}

	reason, ok := form.FailReason.(string)
	if !ok {
		reason = "unknown"
	}

	err := setStorage(form.Id, StorageForm{
		Task:       form.Id,
		Action:     form.Action,
		Url:        form.ImageUrl,
		FailReason: reason,
		Progress:   form.Progress,
		Status:     form.Status,
	})

	c.JSON(http.StatusOK, gin.H{
		"status": err == nil,
	})
}
