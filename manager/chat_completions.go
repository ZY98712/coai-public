package manager

import (
	"chat/adapter"
	adaptercommon "chat/adapter/common"
	"chat/addition/web"
	"chat/admin"
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/memory"
	"chat/saving"
	"chat/utils"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

const (
	ReasonStop      = "stop"
	ReasonToolCalls = "tool_calls"
)

func supportRelayPlan() bool {
	return channel.SystemInstance.SupportRelayPlan()
}

// checkEnableState checks access and holds the estimated cost. The caller
// must pass the reservation to CollectQuota or release it.
func checkEnableState(db *sql.DB, cache *redis.Client, user *auth.User, tokenID int64, model string, messages []globals.Message, maxTokens *int) (state error, plan bool, reservation *auth.QuotaReservation) {
	if supportRelayPlan() {
		reservation, plan, state = auth.ReserveModelQuotaWithSubscription(db, cache, user, tokenID, model, messages, maxTokens)
		return state, plan, reservation
	}

	reservation, state = auth.ReserveModelQuota(db, user, tokenID, model, messages, maxTokens)
	return state, false, reservation
}

func ChatRelayAPI(c *gin.Context) {
	if globals.CloseRelay {
		abortWithErrorResponse(c, fmt.Errorf("API 接口已关闭（relay api is denied of access）"), "access_denied_error")
		return
	}

	username := utils.GetUserFromContext(c)
	if username == "" {
		abortWithErrorResponse(c, fmt.Errorf("API Key 无效，请检查是否填写正确（access denied for invalid api key）"), "authentication_error")
		return
	}

	if utils.GetAgentFromContext(c) != "api" {
		abortWithErrorResponse(c, fmt.Errorf("access denied for invalid agent"), "authentication_error")
		return
	}

	var form RelayForm
	if err := c.ShouldBindJSON(&form); err != nil {
		abortWithErrorResponse(c, fmt.Errorf("invalid request body: %s", err.Error()), "invalid_request_error")
		return
	}
	if form.MaxTokens == nil && form.MaxCompletionTokens != nil {
		form.MaxTokens = form.MaxCompletionTokens
	}

	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)
	user := &auth.User{
		Username: username,
	}
	form.LongCache = saving.LongCache(db, user.GetID(db))
	id := utils.Md5Encrypt(username + form.Model + time.Now().String())
	created := time.Now().Unix()

	converted, err := transformChecked(form.Messages)
	if err != nil {
		sendErrorResponse(c, err, "invalid_request_error")
		return
	}
	messages := stripBillingNotes(converted)
	latestUserText := memory.LatestUserText(messages)
	if strings.HasPrefix(form.Model, "web-") {
		suffix := strings.TrimPrefix(form.Model, "web-")

		form.Model = suffix
		messages = web.ToSearched(true, messages)
	}

	if strings.HasSuffix(form.Model, "-official") {
		form.Model = strings.TrimSuffix(form.Model, "-official")
		form.Official = true
	}

	// Clients send earlier generated images back as base64 text inside
	// assistant messages. Clean the history as the web chat does: the data
	// becomes an "[image]" marker, and models that can see images get the
	// latest ones attached as real images.
	messages = adapter.ClearMessages(form.Model, messages)

	if err := auth.CheckTokenModel(c, form.Model); err != nil {
		sendErrorResponse(c, err, "permission_error")
		return
	}

	// a model shut down by its vendor or delisted by the site (404, with the
	// model to use instead)
	if err := globals.CheckRetiredModel(form.Model); err != nil {
		sendErrorResponse(c, err, "invalid_request_error")
		return
	}

	// jailbreak prompts, plugins and fake system messages (19.97)
	if message, blocked := jailbreakBlocked(db, user, form.Model, chatPromptTexts(messages, form.Tools)); blocked {
		c.JSON(http.StatusForbidden, RelayErrorResponse{Error: TranshipmentError{Message: message, Type: "permission_error"}})
		return
	}

	// every message is checked before it goes to a model (moderation.go)
	// the newest message with its first picture, and the system prompt
	// (19.98)
	if message, blocked := apiContentBlocked(db, user, form.Model, latestUserText,
		firstImage(latestUserMessage(messages)), chatSystemText(messages)); blocked {
		sendErrorResponse(c, errors.New(message), "invalid_request_error")
		return
	}
	// distillation watch: alerts only (19.100)
	watchDistillation(db, utils.GetCacheFromContext(c), user, chatSystemText(messages), latestUserText, chatUserTurns(messages))

	if globals.IsVideoModel(form.Model) {
		sendVideoChatResponse(c, form, messages, id, created, user)
		return
	}

	if prompt := apiMemoryPrompt(c, db, user, form.Model, latestUserText); prompt != "" {
		messages = memory.InjectMessages(messages, prompt)
	}
	// the key's "使用我的知识库" switch: plain chat turns only (no tools)
	if apiKnowledgeOn(c) && plainChatTurn(messages, form.Tools) && knowledgeModel(form.Model) {
		if prompt := knowledgePrompt(db, user, latestUserText); prompt != "" {
			messages = withKnowledge(messages, prompt)
			form.Knowledge = true
		}
	}

	check, plan, reservation := checkEnableState(db, cache, user, auth.GetTokenID(c), form.Model, withFilesForEstimate(withToolsForEstimate(messages, form.Tools)), form.MaxTokens)
	if check != nil {
		sendErrorResponse(c, check, "quota_exceeded_error")
		return
	}
	defer reservation.Release(db)

	// a low balance (or a sub-key's quota) limits the reply: it must not
	// cost more than what is left (19.71: a client's own larger limit is
	// lowered too; the balance never goes below 0)
	if reservation != nil && !globals.IsVideoModel(form.Model) {
		if tokens := auth.AffordableOutputTokens(db, user, form.Model, messages, reservation.Amount(), auth.GetTokenID(c)); tokens > 0 &&
			(form.MaxTokens == nil || *form.MaxTokens > tokens) {
			form.MaxTokens = &tokens
		}
	}

	if form.Stream {
		sendStreamTranshipmentResponse(c, form, messages, id, created, user, plan, reservation)
	} else {
		sendTranshipmentResponse(c, form, messages, id, created, user, plan, reservation)
	}
}

// withToolsForEstimate adds the tool definitions to the messages used to
// estimate the hold (upstreams bill them as input). The request itself is
// sent with the original messages.
func withToolsForEstimate(messages []globals.Message, tools *globals.FunctionTools) []globals.Message {
	if tools == nil || len(*tools) == 0 {
		return messages
	}
	encoded, err := json.Marshal(tools)
	if err != nil {
		return messages
	}
	out := make([]globals.Message, 0, len(messages)+1)
	out = append(out, messages...)
	return append(out, globals.Message{Role: globals.System, Content: string(encoded)})
}

func getChatProps(ctx context.Context, form RelayForm, messages []globals.Message, buffer *utils.Buffer, noBackup bool) *adaptercommon.ChatProps {
	return adaptercommon.CreateChatProps(&adaptercommon.ChatProps{
		Ctx:               ctx,
		Model:             form.Model,
		NoBackup:          noBackup,
		Message:           messages,
		MaxTokens:         form.MaxTokens,
		PresencePenalty:   form.PresencePenalty,
		FrequencyPenalty:  form.FrequencyPenalty,
		RepetitionPenalty: form.RepetitionPenalty,
		Temperature:       form.Temperature,
		TopP:              form.TopP,
		TopK:              form.TopK,
		Tools:             form.Tools,
		ToolChoice:        form.ToolChoice,
		Stop:              stopList(form.Stop),
		ResponseFormat:    form.ResponseFormat,
		ReasoningEffort:   form.ReasoningEffort,
		ParallelToolCalls: form.ParallelToolCalls,
		LongCache:         form.LongCache,
		Knowledge:         form.Knowledge,
	}, buffer)
}

func sendTranshipmentResponse(c *gin.Context, form RelayForm, messages []globals.Message, id string, created int64, user *auth.User, plan bool, reservation *auth.QuotaReservation) {
	started := time.Now()
	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)

	// the request ends when the client goes away (e.g. Cloudflare closes it
	// after 100 seconds): the model stops at once and what it wrote until
	// then is billed (it used to run to the end and be billed in full, and
	// the client, who got nothing, usually sent the request again)
	ctx := c.Request.Context()
	noBackup := auth.NoBackup(db, user)
	group, userID := auth.GetGroup(db, user), user.GetID(db)
	var buffer *utils.Buffer
	var hit bool
	var err error
	// the answer comes all at once, possibly after minutes: the connection
	// is kept open meanwhile so Cloudflare does not cut it at 100 s (19.94)
	committed := waitWhole(c, nil, func() {
		buffer, hit, err = requestWhole(ctx, db, cache, group, userID, form.Model, messages,
			func(b *utils.Buffer) *adaptercommon.ChatProps { return getChatProps(ctx, form, messages, b, noBackup) })
	})

	if ctx.Err() != nil {
		globals.Info(fmt.Sprintf("client closed the request (model: %s, client: %s); billing the reply written so far", form.Model, c.ClientIP()))
		admin.AnalyseRequest(form.Model, buffer, nil)
		// nothing written yet: the prompt the model read is charged (or
		// noted as a loss), 19.94
		if !hit && (onDisconnect(c, db, user, "chat", buffer, started) || !buffer.IsEmpty()) {
			CollectQuota(c, user, buffer, plan, nil, reservation)
		} else {
			auth.RevertSubscriptionUsage(db, cache, user, form.Model, plan)
		}
		return
	}

	admin.AnalyseRequest(form.Model, buffer, err)
	if err != nil {
		auth.RevertSubscriptionUsage(db, cache, user, form.Model, plan)
		if adapter.IsPartialError(err) && !hit && !buffer.IsEmpty() {
			recordLoss(db, user.GetID(db), auth.LossPartial, buffer) // part written, not charged
		}
		globals.Warn(fmt.Sprintf("error from chat request api: %s (instance: %s, user: %s, client: %s)", err, form.Model, user.Username, c.ClientIP()))

		if committed {
			writeWholeJSON(c, true, http.StatusOK, RelayErrorResponse{Error: TranshipmentError{Message: err.Error(), Type: "chatnio_api_error"}})
			return
		}
		sendErrorResponse(c, err)
		return
	}

	if !hit {
		noteEmptyRefusal(db, user, form.Model, buffer, messages) // 19.97
		CollectQuota(c, user, buffer, plan, err, reservation)
	}

	tools := buffer.GetToolCalls()
	content := buffer.Read()
	if wantsBillingNote(c, form) && !hit && content != "" && tools == nil && !buffer.IsFunctionCalling() {
		content += billingNote(reservation.Amount(), buffer.GetQuota(), user.GetQuota(db))
	}

	writeWholeJSON(c, committed, http.StatusOK, RelayResponse{
		Id:      fmt.Sprintf("chatcmpl-%s", id),
		Object:  "chat.completion",
		Created: created,
		Model:   form.Model,
		Choices: []Choice{
			{
				Index: 0,
				Message: globals.Message{
					Role:         globals.Assistant,
					Content:      content,
					ToolCalls:    tools,
					FunctionCall: buffer.GetFunctionCall(),
				},
				FinishReason: finishReasonOf(buffer, tools != nil),
			},
		},
		Usage: Usage{
			Source:           buffer.UsageSource(),
			PromptTokens:     buffer.CountInputToken(),
			CompletionTokens: buffer.CountOutputToken(false),
			TotalTokens:      buffer.CountToken(),
		},
		Quota: utils.Multi[*float32](form.Official, nil, utils.ToPtr(buffer.GetQuota())),
	})
}

func getFinishReason(buffer *utils.Buffer, end bool) interface{} {
	if !end {
		return nil
	}

	return finishReasonOf(buffer, buffer.IsFunctionCalling())
}

// finishReasonOf is the finish_reason of a chat completion: tool calls, or
// "length" / "content_filter" when the upstream said the answer was cut
// off or filtered (it used to be "stop" whatever happened, so clients could
// not tell a cut-off answer from a finished one).
func finishReasonOf(buffer *utils.Buffer, tools bool) string {
	if tools {
		return ReasonToolCalls
	}
	switch buffer.FinishReason() {
	case "length", "max_tokens":
		return "length"
	case "content_filter":
		return "content_filter"
	}
	return ReasonStop
}

// getRole is the delta role: tool and function calls are made by the
// assistant too (OpenAI streams them with role "assistant").
func getRole(data *globals.Chunk) string {
	if data.Content != "" || data.ToolCall != nil || data.FunctionCall != nil {
		return globals.Assistant
	}

	return ""
}

func getStreamTranshipmentForm(id string, created int64, form RelayForm, data *globals.Chunk, buffer *utils.Buffer, end bool, err error) RelayStreamResponse {
	outputTokens := buffer.CountOutputToken(!end)
	quota := buffer.PreviewQuota()
	if end {
		quota = buffer.GetQuota()
	}
	return RelayStreamResponse{
		Id:      fmt.Sprintf("chatcmpl-%s", id),
		Object:  "chat.completion.chunk",
		Created: created,
		Model:   form.Model,
		Choices: []ChoiceDelta{
			{
				Index: 0,
				Delta: Message{
					Role:         getRole(data),
					Content:      data.Content,
					ToolCalls:    data.ToolCall,
					FunctionCall: data.FunctionCall,
				},
				FinishReason: getFinishReason(buffer, end),
			},
		},
		Usage: Usage{
			Source:           buffer.UsageSource(),
			PromptTokens:     buffer.CountInputToken(),
			CompletionTokens: outputTokens,
			TotalTokens:      buffer.CountInputToken() + outputTokens,
		},
		Quota: utils.Multi[*float32](form.Official, nil, utils.ToPtr(quota)),
		Error: err,
	}
}

// errClientGone stops the upstream stream once the API client has hung up.
var errClientGone = errors.New("the client closed the connection")

func sendStreamTranshipmentResponse(c *gin.Context, form RelayForm, messages []globals.Message, id string, created int64, user *auth.User, plan bool, reservation *auth.QuotaReservation) {
	started := time.Now()
	partial := make(chan RelayStreamResponse)
	gone := make(chan struct{}) // closed once nothing more is written to the client
	done := make(chan struct{}) // closed once the request is billed
	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)

	group := auth.GetGroup(db, user)
	charge := channel.ChargeInstance.GetCharge(form.Model)

	// send hands a chunk to the writer below; false means the client is gone.
	// Only the first delta names the role, as OpenAI streams do (clients that
	// add the deltas up would otherwise get "assistantassistant...").
	roleSent := false
	send := func(resp RelayStreamResponse) bool {
		if len(resp.Choices) > 0 {
			if roleSent {
				resp.Choices[0].Delta.Role = ""
			} else if resp.Choices[0].Delta.Role != "" {
				roleSent = true
			}
		}
		select {
		case partial <- resp:
			return true
		case <-gone:
			return false
		}
	}
	hungUp := func() bool {
		select {
		case <-gone:
			return true
		default:
			return false
		}
	}

	// cancelled when the client hangs up: the upstream stops at once, not at
	// its next chunk (a thinking model can be silent for minutes)
	upstream, cancelUpstream := context.WithCancel(c.Request.Context())
	defer cancelUpstream()

	go func() {
		defer close(done)
		defer close(partial)
		defer reservation.Release(db)
		buffer := utils.NewBuffer(form.Model, messages, charge)
		hit, err := channel.NewChatRequestWithCache(
			cache, buffer, group, getChatProps(upstream, form, messages, buffer, auth.NoBackup(db, user)),
			func(data *globals.Chunk) error {
				buffer.WriteChunk(data)

				if !data.IsEmpty() && !send(getStreamTranshipmentForm(id, created, form, data, buffer, false, nil)) {
					return errClientGone // stop the upstream; what was received is billed below
				}
				return nil
			},
		)

		// When the client hung up (cancelled, or timed out), the upstream is
		// stopped at the next chunk and the reply received so far is billed,
		// as on /v1/messages and /v1/responses. An empty reply costs nothing.
		gave := hungUp()
		if gave {
			globals.Info(fmt.Sprintf("client closed the stream (model: %s, client: %s); billing the reply received so far", form.Model, c.ClientIP()))
			err = nil
			if !hit {
				onDisconnect(c, db, user, "chat", buffer, started) // nothing received yet: the prompt (19.94)
			}
		}
		if err != nil && adapter.IsPartialError(err) && !buffer.IsEmpty() {
			// the client received part of the answer: bill that part
			globals.Warn(fmt.Sprintf("stream cut after part was sent: %s (model: %s, client: %s); billing the part sent", err.Error(), form.Model, c.ClientIP()))
			err = nil
		}

		admin.AnalyseRequest(form.Model, buffer, err)
		if err != nil {
			auth.RevertSubscriptionUsage(db, cache, user, form.Model, plan)
			globals.Warn(fmt.Sprintf("error from chat request api: %s (instance: %s, user: %s, client: %s)", err.Error(), form.Model, user.Username, c.ClientIP()))
			send(getStreamTranshipmentForm(id, created, form, &globals.Chunk{Content: err.Error()}, buffer, true, err))
			return
		}

		if !hit {
			noteEmptyRefusal(db, user, form.Model, buffer, messages) // 19.97
			CollectQuota(c, user, buffer, plan, err, reservation)
			if !gave && wantsBillingNote(c, form) && !buffer.IsEmpty() && !buffer.IsFunctionCalling() {
				note := billingNote(reservation.Amount(), buffer.GetQuota(), user.GetQuota(db))
				send(getStreamTranshipmentForm(id, created, form, &globals.Chunk{Content: note}, buffer, false, nil))
			}
		}

		send(getStreamTranshipmentForm(id, created, form, &globals.Chunk{Content: ""}, buffer, true, nil))
	}()

	writeChatStream(c, partial)
	close(gone)
	cancelUpstream()
	// Wait for the request to be billed, even when the client is gone: the
	// hold is released when this handler returns, and the gin context is
	// reused after that.
	<-done
}

// writeChatStream writes the chunks as server-sent events until the reply
// ends or the client goes away, with keep-alive comments while the model
// is silent.
func writeChatStream(c *gin.Context, partial <-chan RelayStreamResponse) {
	interval := keepAliveInterval()
	idle := time.NewTimer(interval)
	defer idle.Stop()
	gone := clientGone(c)

	for {
		select {
		case resp, ok := <-partial:
			if !ok {
				c.Render(-1, utils.NewEndEvent())
				c.Writer.Flush()
				return
			}
			if resp.Error != nil {
				if c.Writer.Written() {
					// the stream has started (200 is sent): report the error
					// as an event, the way OpenAI does
					c.Render(-1, utils.NewEvent(RelayErrorResponse{Error: TranshipmentError{
						Message: resp.Error.Error(),
						Type:    "chatnio_api_error",
					}}))
					c.Writer.Flush()
				} else {
					sendErrorResponse(c, resp.Error)
				}
				return
			}

			c.Render(-1, utils.NewEvent(resp))
			c.Writer.Flush()
			if !idle.Stop() {
				select {
				case <-idle.C:
				default:
				}
			}
			idle.Reset(interval)
		case <-idle.C:
			if writeKeepAlive(c) != nil {
				return
			}
			idle.Reset(interval)
		case <-gone:
			return
		}
	}
}
