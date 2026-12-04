package manager

import (
	"chat/adapter"
	adaptercommon "chat/adapter/common"
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

// recordLoss notes an upstream call nobody was charged for (19.63), priced
// as the buffer would have charged a user.
func recordLoss(db *sql.DB, userID int64, kind string, buffer *utils.Buffer) {
	if buffer == nil {
		return
	}
	auth.RecordLoss(db, auth.LossEntry{
		UserID: userID, Model: buffer.Model, Kind: kind,
		InputTokens: buffer.CountInputToken(), OutputTokens: buffer.CountOutputToken(false),
		Points: buffer.GetQuota(), Reason: buffer.FinishReason(),
	})
}

// recordOverdraft notes the part of a cost the user's balance could not
// cover: a balance never goes below 0 (19.70), the site pays the rest.
func recordOverdraft(db *sql.DB, userID int64, model string, cost, charged float32) {
	if excess := cost - charged; excess > 0.0001 {
		auth.RecordLoss(db, auth.LossEntry{UserID: userID, Model: model, Kind: auth.LossOverdraft, Points: excess})
	}
}

// disconnectAfter: a request the client gave up sooner than this most
// likely never reached the model, so it is neither charged nor noted.
var disconnectAfter = 5 * time.Second

// onDisconnect handles a request the client gave up before any answer came
// back (19.94): the provider bills the prompt it had already read, while
// nothing was charged or recorded here. By default the user pays for that prompt, as
// the provider does: the buffer is marked so that CollectQuota charges the
// prompt's estimated price, and true is returned. With "客户中途断开时不收
// 费" on in the admin settings the site pays, noted as a loss. Nothing
// happens while the client is still there, when it hung up within
// disconnectAfter, when part of the answer came back (billed as usual), or
// for a model priced per request.
func onDisconnect(c *gin.Context, db *sql.DB, user *auth.User, tag string, buffer *utils.Buffer, started time.Time) bool {
	if c == nil || c.Request == nil || c.Request.Context().Err() == nil {
		return false
	}
	return promptRead(db, user, tag, buffer, started, true)
}

// promptRead is onDisconnect once the client is known to be gone. A web
// chat the user stopped passes chargeable false: it is only noted as a
// loss (the website caches conversations, and with nothing back the cache
// hits are unknown, so the full input price would charge too much).
func promptRead(db *sql.DB, user *auth.User, tag string, buffer *utils.Buffer, started time.Time, chargeable bool) bool {
	if buffer == nil || !buffer.IsEmpty() || buffer.Charge == nil || !buffer.Charge.IsBillingType(globals.TokenBilling) {
		return false
	}
	waited := time.Since(started)
	if waited < disconnectAfter {
		return false
	}
	username := ""
	if user != nil {
		username = user.Username
	}
	if !chargeable || user == nil || channel.SystemInstance.DisconnectFree() {
		recordLoss(db, lossUserID(db, user), auth.LossDisconnect, buffer)
		globals.Info(fmt.Sprintf("[%s] %s (user %s) hung up after %s before any answer; about %d input tokens noted as a loss",
			tag, buffer.Model, username, waited.Round(time.Second), buffer.CountInputToken()))
		return false
	}
	buffer.ChargePrompt()
	globals.Info(fmt.Sprintf("[%s] %s (user %s) hung up after %s before any answer; charging the prompt read (about %d input tokens)",
		tag, buffer.Model, username, waited.Round(time.Second), buffer.CountInputToken()))
	return true
}

func lossUserID(db *sql.DB, user *auth.User) int64 {
	if user == nil {
		return 0
	}
	return user.GetID(db)
}

// partialRetries: an answer returned all at once (API without streaming,
// PPT and articles) that broke off before anything reached the client is
// asked again up to this many times (19.66). The broken attempts are the
// site's loss; the answer that arrives is billed once.
const partialRetries = 2

// requestWhole sends a request whose answer is returned all at once and
// asks again (up to partialRetries times) when it broke off before anything
// reached the client. Each broken attempt is recorded as the site's loss
// (lossUser); the last attempt is returned for the caller to settle. One
// place for every caller (API without streaming, PPT, articles): 19.66/19.67.
func requestWhole(ctx context.Context, db *sql.DB, cache *redis.Client, group string, lossUser int64, model string,
	messages []globals.Message, props func(*utils.Buffer) *adaptercommon.ChatProps) (*utils.Buffer, bool, error) {
	charge := channel.ChargeInstance.GetCharge(model)
	for attempt := 0; ; attempt++ {
		buffer := utils.NewBuffer(model, messages, charge)
		hit, err := channel.NewChatRequestWithCache(cache, buffer, group, props(buffer), func(data *globals.Chunk) error {
			buffer.WriteChunk(data)
			return nil
		})
		if attempt >= partialRetries || !retryPartial(ctx, err, hit, buffer) {
			return buffer, hit, err
		}
		recordLoss(db, lossUser, auth.LossPartial, buffer)
		globals.Warn(fmt.Sprintf("answer broke off before reaching the client (%s), asking again (model: %s)", err, model))
	}
}

// retryPartial: the request broke off after part of the answer was written,
// nothing came from the cache and the client is still waiting.
func retryPartial(ctx context.Context, err error, hit bool, buffer *utils.Buffer) bool {
	if err == nil || hit || buffer.IsEmpty() || !adapter.IsPartialError(err) {
		return false
	}
	return ctx == nil || ctx.Err() == nil
}
