package manager

import (
	"chat/adapter"
	adaptercommon "chat/adapter/common"
	"chat/addition/web"
	"chat/admin"
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"fmt"
	"runtime/debug"

	"github.com/gin-gonic/gin"
)

func NativeChatHandler(c *gin.Context, user *auth.User, model string, message []globals.Message, enableWeb bool) (string, float32) {
	defer func() {
		if err := recover(); err != nil {
			stack := debug.Stack()
			globals.Warn(fmt.Sprintf("caught panic from chat handler: %s (instance: %s, client: %s)\n%s",
				err, model, c.ClientIP(), stack,
			))
		}
	}()

	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)
	// PPT outlines and articles are checked like chat messages (19.71: the
	// typed topic and requirements went to the model unchecked)
	if blocked, ok := ContentBlocked(db, user, "web", model, message); ok {
		return blocked, 0
	}

	segment := web.ToSearched(enableWeb, message)
	reservation, plan, check := auth.ReserveModelQuotaWithSubscription(db, cache, user, 0, model, segment, nil)
	defer reservation.Release(db)

	if check != nil {
		return check.Error(), 0
	}

	noBackup := auth.NoBackup(db, user)
	// the outline or article may not cost more than the balance (19.71)
	var maxTokens *int
	if reservation != nil {
		if tokens := auth.AffordableOutputTokens(db, user, model, segment, reservation.Amount(), 0); tokens > 0 {
			maxTokens = &tokens
		}
	}
	buffer, hit, err := requestWhole(nil, db, cache, auth.GetGroup(db, user), lossUserID(db, user), model, segment,
		func(b *utils.Buffer) *adaptercommon.ChatProps {
			return adaptercommon.CreateChatProps(&adaptercommon.ChatProps{Model: model, Message: segment, NoBackup: noBackup, MaxTokens: maxTokens}, b)
		})

	admin.AnalyseRequest(model, buffer, err)
	if err != nil {
		auth.RevertSubscriptionUsage(db, cache, user, model, plan)
		if adapter.IsPartialError(err) && !hit && !buffer.IsEmpty() {
			recordLoss(db, lossUserID(db, user), auth.LossPartial, buffer) // part written, not charged
		}
		return err.Error(), 0
	}

	if !hit {
		CollectQuota(c, user, buffer, plan, err, reservation)
	}

	return buffer.ReadWithDefault(defaultMessage), buffer.GetQuota()
}
