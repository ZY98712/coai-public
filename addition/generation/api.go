package generation

import (
	"chat/auth"
	"chat/globals"
	"chat/manager"
	"chat/utils"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type WebsocketGenerationForm struct {
	Token  string `json:"token" binding:"required"`
	Prompt string `json:"prompt" binding:"required"`
	Model  string `json:"model" binding:"required"`
}

func ProjectTarDownloadAPI(c *gin.Context) {
	hash := strings.TrimSpace(c.Query("hash"))
	if !utils.IsDownloadHash(hash) {
		c.Status(http.StatusNotFound)
		return
	}
	c.Writer.Header().Add("Content-Disposition", "attachment; filename=code.tar.gz")
	c.File(fmt.Sprintf("storage/generation/%s.tar.gz", hash))
}

func ProjectZipDownloadAPI(c *gin.Context) {
	hash := strings.TrimSpace(c.Query("hash"))
	if !utils.IsDownloadHash(hash) {
		c.Status(http.StatusNotFound)
		return
	}
	c.Writer.Header().Add("Content-Disposition", "attachment; filename=code.zip")
	c.File(fmt.Sprintf("storage/generation/%s.zip", hash))
}

func GenerateAPI(c *gin.Context) {
	var conn *utils.WebSocket
	if conn = utils.NewWebsocket(c, false); conn == nil {
		return
	}
	defer conn.DeferClose()

	form, err := utils.ReadForm[WebsocketGenerationForm](conn)
	if err != nil {
		return
	}

	user := auth.ParseToken(c, form.Token)

	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)

	if !auth.HitGroups(db, user, globals.GenerationPermissionGroup) {
		conn.Send(globals.GenerationSegmentResponse{
			Message: "permission denied",
			Quota:   0,
			End:     true,
		})
		return
	}

	// the typed request is checked like a chat message (19.71)
	if blocked, ok := manager.ContentBlocked(db, user, "web", form.Model, []globals.Message{{Role: globals.User, Content: form.Prompt}}); ok {
		conn.Send(globals.GenerationSegmentResponse{Message: blocked, Quota: 0, End: true})
		return
	}

	reservation, plan, check := auth.ReserveModelQuotaWithSubscription(db, cache, user, 0, form.Model, []globals.Message{}, nil)
	defer reservation.Release(db)
	if check != nil {
		conn.Send(globals.GenerationSegmentResponse{
			Message: check.Error(),
			Quota:   0,
			End:     true,
		})
		return
	}

	var instance *utils.Buffer
	hash, err := CreateGenerationWithCache(
		auth.GetGroup(db, user),
		form.Model,
		form.Prompt,
		func(buffer *utils.Buffer, data string) {
			instance = buffer
			conn.Send(globals.GenerationSegmentResponse{
				End:     false,
				Message: data,
				Quota:   buffer.GetQuota(),
			})
		},
	)

	quota := float32(0)
	if instance != nil {
		quota = instance.GetQuota()
	}
	if instance != nil && !plan && quota > 0 && user != nil {
		// at most the balance (19.70)
		if reservation != nil {
			if reservation.Settle(db, quota) {
				quota = reservation.Charged()
			} else {
				quota = 0
			}
		} else {
			quota = user.UseQuotaUpTo(db, quota)
		}
		// listed in the user's usage like any other answer
		auth.RecordUsage(db, auth.UsageEntry{
			UserID: user.GetID(db), Agent: "web", Model: form.Model,
			InputTokens: instance.CountInputToken(), OutputTokens: instance.CountOutputToken(false),
			Quota: quota, UsageSource: instance.UsageSource(),
		})
	}

	if err != nil {
		auth.RevertSubscriptionUsage(db, cache, user, form.Model, plan)
		conn.Send(globals.GenerationSegmentResponse{
			End:   true,
			Error: err.Error(),
			Quota: quota,
		})
		return
	}

	conn.Send(globals.GenerationSegmentResponse{
		End:   true,
		Hash:  hash,
		Quota: quota,
	})
}
