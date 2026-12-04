package manager

import (
	"chat/adapter"
	adaptercommon "chat/adapter/common"
	"chat/addition/web"
	"chat/admin"
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/manager/conversation"
	"chat/memory"
	"chat/monitor"
	"chat/saving"
	"chat/utils"
	"context"
	"sync/atomic"
	"time"

	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"runtime/debug"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

const defaultMessage = "empty response"
const interruptMessage = "interrupted"

// Website messages for a reply without any text. Nothing is charged, except
// when the thinking used up the reply's length (19.72, as official billing:
// the thinking tokens were used).
const (
	emptyReasoningMessage = "这次模型思考得太久，用完了回答的长度上限，没来得及写出回答。思考用掉的部分按用量扣了 %s 点（和官方计费一致）。" +
		"可以把「思考强度」改成「省钱」（电脑：输入框下方的「思考」按钮；手机：输入框左边的 ＋）后重新发送，也可以把问题拆小一点。"
	emptyThinkingMessage = "模型这次思考后没有写出文字（本次没有扣点），请重新发送或换个问法。"
	emptyRefusedMessage  = "这次回答被服务商的安全检查拦下了，没有写出文字（本次没有扣点）。"
	// 19.98: the provider billed it, the user pays (user agreement)
	emptyRefusedChargedMessage = "这次请求被服务商的安全检查拦下了，没有写出文字。服务商对这次请求照样收费，按《用户协议》由你承担，扣了 %s 点。请修改内容后再试；24 小时内多次被拦会导致账号暂停。"
	emptyReplyMessage          = "模型没有返回内容，本次未扣点，请稍后重试。"
	stoppedEmptyMessage        = "已停止，本次没有扣点。"
	lowBalanceMessage          = "余额只够这次回答写很短一段，模型还没思考完就到上限了，没写出回答。思考用掉的部分按用量扣了 %s 点（和官方计费一致）。充值后再发一次即可。"
	lowBalanceFreeMessage      = "余额只够这次回答写很短一段，模型还没思考完就到上限了，没写出回答（本次没有扣点）。充值后再发一次即可。"
	lowBalanceNote             = "\n\n（余额只够写到这里。充值后可以发「继续」接着写。）"
	lowEffortNote              = "\n\n（余额不多，这次自动用了「省钱」思考强度，先保证写出回答；充值后恢复你选的强度。）"
)

// videoStopNote: a video cannot be cancelled once the provider has it.
const videoStopNote = "\n\n（视频已经交给服务商生成，无法取消，会在后台继续生成：约 1～3 分钟后自动保存到这个对话里（刷新页面就能看到），按价格扣点。这期间在这个对话里发的新消息，会等视频生成完再回答。）"

// lowBalanceThinkingTokens: when the balance pays for fewer output tokens
// than this, the website asks a thinking model to think less ("省钱"), so
// the answer gets written instead of the thinking using up the length
// (19.72, owner's choice).
const lowBalanceThinkingTokens = 16000

// thinkingUsedUpLength: the model used output tokens (its thinking) and
// stopped at the length limit before writing any text. This is charged
// like official billing (19.72, owner's choice); the length is what the
// balance pays for, so it never goes below 0. A refusal, or an answer that
// ended without text, stays free.
func thinkingUsedUpLength(buffer *utils.Buffer) bool {
	out := buffer.Usage.OutputTokens
	return buffer.IsEmpty() && buffer.FinishReason() == "length" && out != nil && *out > 0
}

// lowerEffortForBalance is "low" when a low balance limits a thinking
// model's reply below lowBalanceThinkingTokens (and the user had not chosen
// "省钱" already), nil otherwise.
func lowerEffortForBalance(model string, balanceCap int, chosen string) *string {
	if balanceCap <= 0 || balanceCap >= lowBalanceThinkingTokens || chosen == "saving" || !globals.IsReasoningModel(model) {
		return nil
	}
	low := "low"
	return &low
}

// CollectQuota charges the final cost of a request. When the request held a
// reservation, the reservation is settled with the real cost (or released
// when nothing is charged); otherwise the cost is deducted directly.
func CollectQuota(c *gin.Context, user *auth.User, buffer *utils.Buffer, uncountable bool, err error, reservation *auth.QuotaReservation) {
	db := utils.GetDBFromContext(c)
	// a request the provider's safeguards declined and still billed: the
	// user pays it, as the user agreement says (19.98, unless "被安全检查
	// 拦下的请求一律不扣点" is on)
	if user != nil && err == nil && violationBilled(buffer) && channel.SystemInstance.ViolationUserPays() {
		buffer.ChargePrompt()
		globals.Info(fmt.Sprintf("[billing] %s declined by the provider's safeguards (category %s) and billed by the provider: charged to the user, as the user agreement says",
			buffer.Model, refusalName(buffer.RefusalCategory())))
	}
	quota := buffer.GetQuota()

	nothing := buffer.IsEmpty() && !buffer.PromptCharged() // 19.94
	if user == nil || err != nil || (nothing && !thinkingUsedUpLength(buffer)) {
		reservation.Release(db)
		if uncountable && user != nil && nothing && c != nil {
			// nothing came back: like points, the subscription use is
			// given back ("没回答的请求不扣", 19.67)
			auth.RevertSubscriptionUsage(db, utils.GetCacheFromContext(c), user, buffer.Model, true)
		}
		if err == nil {
			// paid upstream, charged to nobody (margin report, 19.63)
			if out := buffer.Usage.OutputTokens; buffer.IsEmpty() && out != nil && *out > 0 {
				recordLoss(db, lossUserID(db, user), auth.LossEmpty, buffer)
			} else if user == nil && !buffer.IsEmpty() {
				recordLoss(db, 0, auth.LossAnonymous, buffer)
			}
		}
		return
	}

	if quota <= 0 {
		reservation.Release(db)
		recordUsage(c, db, user, buffer, 0, uncountable)
		return
	}

	longContext := ""
	if in, out := buffer.BillingMultipliers(); in != 1 || out != 1 {
		longContext = fmt.Sprintf(" long_context_multiplier=%g/%g", in, out)
	}
	if buffer.Usage.CacheReadTokens != nil || buffer.Usage.CacheWriteTokens != nil {
		longContext += fmt.Sprintf(" cache_read=%d cache_write=%d", derefInt(buffer.Usage.CacheReadTokens), derefInt(buffer.Usage.CacheWriteTokens))
		if buffer.Usage.CacheWrite1hTokens != nil {
			longContext += fmt.Sprintf(" cache_write_1h=%d", *buffer.Usage.CacheWrite1hTokens)
		}
	}
	globals.Info(fmt.Sprintf("[billing] model=%s usage_source=%s input_tokens=%d output_tokens=%d quota=%g subscription=%t%s",
		buffer.Model, buffer.UsageSource(), buffer.CountInputToken(), buffer.CountOutputToken(false), quota, uncountable, longContext))

	if uncountable {
		reservation.Release(db)
		recordUsage(c, db, user, buffer, 0, true)
		return
	}

	// at most the balance (19.70): the rest is the site's loss
	var charged float32
	settled := true
	if reservation != nil {
		if settled = reservation.Settle(db, quota); settled {
			charged = reservation.Charged()
		}
	} else {
		charged = user.UseQuotaUpTo(db, quota)
	}
	if settled {
		recordOverdraft(db, user.GetID(db), buffer.Model, quota, charged)
	}
	recordUsage(c, db, user, buffer, charged, false)
}

// recordUsage adds the request to the user's usage log (what was charged,
// for which model and key).
func recordUsage(c *gin.Context, db *sql.DB, user *auth.User, buffer *utils.Buffer, charged float32, subscription bool) {
	if c == nil {
		return
	}
	upstreamID, upstreamModel := buffer.Upstream()
	auth.RecordUsage(db, auth.UsageEntry{
		UpstreamID:       upstreamID,
		UpstreamModel:    upstreamModel,
		UserID:           user.GetID(db),
		TokenID:          auth.GetTokenID(c),
		Agent:            c.GetString("agent"),
		Model:            buffer.Model,
		InputTokens:      buffer.CountInputToken(),
		OutputTokens:     buffer.CountOutputToken(false),
		CacheReadTokens:  derefInt(buffer.Usage.CacheReadTokens),
		CacheWriteTokens: derefInt(buffer.Usage.CacheWriteTokens),
		Quota:            charged,
		UsageSource:      buffer.UsageSource(),
		Subscription:     subscription,
	})
}

type partialChunk struct {
	Chunk *globals.Chunk
	End   bool
	Hit   bool
	Error error
}

func createStopSignal(conn *Connection) chan bool {
	stopSignal := make(chan bool, 1)
	go func(conn *Connection, stopSignal chan bool) {
		ticker := time.NewTicker(100 * time.Millisecond)
		defer func() {
			ticker.Stop()
			if r := recover(); r != nil && !strings.Contains(fmt.Sprintf("%s", r), "closed channel") {
				stack := debug.Stack()
				globals.Warn(fmt.Sprintf("caught panic from stop signal: %s\n%s", r, stack))
			}
		}()

		for {
			select {
			case <-ticker.C:
				state := conn.PeekStop() != nil // check the stop state
				stopSignal <- state

				if state {
					break
				}
			}
		}
	}(conn, stopSignal)

	return stopSignal
}

func createChatTask(
	conn *Connection, user *auth.User, buffer *utils.Buffer, db *sql.DB, cache *redis.Client,
	model string, instance *conversation.Conversation, segment []globals.Message, plan bool, maxTokens *int,
	effort *string,
) (hit bool, err error) {
	if len(segment) == 0 {
		// 19.71: a "restart" on an empty conversation made the video branch
		// read segment[-1] and panic
		return false, errors.New("没有要回答的消息（nothing to answer）")
	}
	chunkChan := make(chan partialChunk, 24) // the channel to send the chunk data
	// a video cannot be cancelled once it is sent to the provider (it is
	// paid from then on): stopping it, or leaving the page, lets it finish
	// in the background; it is saved to the conversation and charged like
	// any delivered video (19.75: it was paid for and lost)
	isVideo := globals.IsVideoModel(model)
	interruptSignal := make(chan error, 1) // the signal to interrupt the chat task routine
	stopSignal := createStopSignal(conn)   // the signal to stop from the client
	// upstream is cut as soon as the answer is stopped (the model would
	// otherwise keep thinking, unpaid, until its answer was done)
	upstream, cancelUpstream := context.WithCancel(context.Background())
	conn.stopped.Store(false)

	defer func() {
		cancelUpstream()
		// close all channels
		close(interruptSignal)
		close(stopSignal)
		close(chunkChan)
	}()

	// create a new chat request routine
	go func() {
		defer func() {
			if r := recover(); r != nil && !strings.Contains(fmt.Sprintf("%s", r), "closed channel") {
				stack := debug.Stack()
				globals.Warn(fmt.Sprintf("caught panic from chat request: %s\n%s", r, stack))
				// the answer loop waits for the end: without it the answer
				// never ended and its hold and answer slot stayed taken
				// (19.71). The channel may already be closed.
				func() {
					defer func() { _ = recover() }()
					chunkChan <- partialChunk{End: true, Error: fmt.Errorf("internal error: %v", r)}
				}()
			}
		}()

		if globals.IsVideoModel(model) {
			prompt, image := videoPrompt(segment[len(segment)-1].Content)
			props := adaptercommon.CreateVideoProps(&adaptercommon.VideoProps{
				Model:          model,
				Prompt:         prompt,
				InputReference: image,
				Seconds:        videoSecondsString(instance.VideoSeconds),
				Resolution:     optionalString(instance.VideoResolution),
				AspectRatio:    optionalString(instance.VideoAspectRatio),
			})
			props.User = auth.GetUsernameString(db, user)
			props.OwnerID = lossUserID(db, user)
			var started atomic.Bool // the provider started it (paid even if not delivered)
			props.OnStarted = func(string) error { started.Store(true); return nil }

			var finalJobJson string
			hit, err := channel.NewVideoRequestWithCache(
				cache, buffer,
				auth.GetGroup(db, user),
				props,
				func(data *globals.Chunk) error {
					if data != nil && data.Content != "" {
						if strings.HasPrefix(data.Content, "{") && strings.Contains(data.Content, "\"id\"") && strings.Contains(data.Content, "\"status\"") {
							finalJobJson = data.Content

							job, err := utils.UnmarshalString[RelayVideoJob](data.Content)
							if err == nil && job.Id != "" && job.Status == "completed" {
								backendUrl := channel.SystemInstance.GetBackend()
								videoUrl := fmt.Sprintf("%s/v1/videos/%s/content", backendUrl, job.Id)
								videoMarkdown := utils.GetVideoMarkdown(videoUrl, "video")

								chunkChan <- partialChunk{Chunk: &globals.Chunk{Content: videoMarkdown, Cost: data.Cost, Seconds: data.Seconds}, End: false, Hit: false, Error: nil}
								return nil
							}
						}
					}
					// Send original content for progress updates and other messages
					chunkChan <- partialChunk{Chunk: data, End: false, Hit: false, Error: nil}
					return nil
				},
			)

			if instance != nil && finalJobJson != "" {
				job, err := utils.UnmarshalString[RelayVideoJob](finalJobJson)
				if err != nil {
					globals.Warn(fmt.Sprintf("[video] failed to parse job JSON: %s, finalJobJson: %s", err.Error(), finalJobJson))
				} else if job.Id == "" {
					globals.Warn(fmt.Sprintf("[video] job.Id is empty after parsing, finalJobJson: %s", finalJobJson))
				} else {
					globals.Debug(fmt.Sprintf("[video] saving task_id %s to conversation %d", job.Id, instance.GetId()))
					instance.SetTaskID(job.Id)
					if !instance.SaveConversation(db) {
						globals.Warn(fmt.Sprintf("[video] failed to save conversation with task_id %s", job.Id))
					} else {
						globals.Debug(fmt.Sprintf("[video] successfully saved task_id %s to conversation %d", job.Id, instance.GetId()))
					}
				}
			} else {
				if instance == nil {
					globals.Warn("[video] instance is nil, cannot save task_id")
				} else if finalJobJson == "" {
					globals.Warn("[video] finalJobJson is empty, cannot save task_id")
				}
			}

			if err != nil && !hit && started.Load() {
				auth.RecordLoss(db, auth.LossEntry{UserID: lossUserID(db, user), Model: model, Kind: auth.LossVideo,
					Points: utils.EstimateVideoQuota(model, channel.ChargeInstance.GetCharge(model),
						utils.VideoSeconds(instance.VideoSeconds), utils.VideoResolution(model, instance.VideoResolution))})
			}
			chunkChan <- partialChunk{Chunk: nil, End: true, Hit: hit, Error: err}
			return
		}

		hit, err := channel.NewChatRequestWithCache(
			cache, buffer,
			auth.GetGroup(db, user),
			adaptercommon.CreateChatProps(&adaptercommon.ChatProps{
				Model:             model,
				NoBackup:          auth.NoBackup(db, user),
				Message:           segment,
				MaxTokens:         maxTokens,
				Temperature:       instance.GetTemperature(),
				TopP:              instance.GetTopP(),
				TopK:              instance.GetTopK(),
				PresencePenalty:   instance.GetPresencePenalty(),
				FrequencyPenalty:  instance.GetFrequencyPenalty(),
				RepetitionPenalty: instance.GetRepetitionPenalty(),
				ReasoningEffort:   effort,
				LongCache:         saving.LongCache(db, lossUserID(db, user)),
				Knowledge:         instance.KnowledgeHit,
				Ctx:               upstream,
			}, buffer),

			// the function to handle the chunk data
			func(data *globals.Chunk) error {
				// if interrupt signal is received
				if len(interruptSignal) > 0 {
					return errors.New(interruptMessage)
				}

				// send the chunk data to the channel
				chunkChan <- partialChunk{
					Chunk: data,
					End:   false,
					Hit:   false,
					Error: nil,
				}
				return nil
			},
		)

		// chat request routine is done
		chunkChan <- partialChunk{
			Chunk: nil,
			End:   true,
			Hit:   hit,
			Error: err,
		}
	}()

	for {
		select {
		case data := <-chunkChan:
			if data.Error != nil && data.Error.Error() == interruptMessage {
				// skip the interrupt message
				continue
			}

			hit = data.Hit
			err = data.Error

			if data.End {
				return
			}

			if err := conn.SendClient(globals.ChatSegmentResponse{
				Message: buffer.WriteChunk(data.Chunk),
				Quota:   buffer.PreviewQuota(),
				End:     false,
				Plan:    plan,
			}); err != nil {
				if isVideo {
					// the page is gone: the video finishes and is saved
					conn.muted.Store(true)
					continue
				}
				globals.Warn(fmt.Sprintf("failed to send message to client: %s", err.Error()))
				interruptSignal <- err
				cancelUpstream()
				return hit, nil
			}

		case signal := <-stopSignal:
			if signal && isVideo {
				if !conn.muted.Load() {
					globals.Info(fmt.Sprintf("client stopped a video (model: %s); it finishes in the background", model))
					_ = conn.SendClient(globals.ChatSegmentResponse{
						Message: videoStopNote,
						End:     true,
						Plan:    plan,
					})
					conn.muted.Store(true)
				}
				continue
			}
			// if stop signal is received
			if signal {
				conn.stopped.Store(true)
				globals.Info(fmt.Sprintf("client stopped the chat request (model: %s, client: %s)", model, conn.GetCtx().ClientIP()))
				_ = conn.SendClient(globals.ChatSegmentResponse{
					Quota: buffer.GetQuota(),
					End:   true,
					Plan:  plan,
				})
				interruptSignal <- errors.New("signal")
				cancelUpstream()

				return
			}
		}
	}
}

func ChatHandler(conn *Connection, user *auth.User, instance *conversation.Conversation, restart bool) string {
	instance.SetAnswered(false)
	conn.muted.Store(false)
	defer conn.muted.Store(false) // the next answer is sent again
	defer func() {
		if err := recover(); err != nil {
			stack := debug.Stack()
			globals.Warn(fmt.Sprintf("caught panic from chat handler: %s (instance: %s, client: %s)\n%s",
				err, instance.GetModel(), conn.GetCtx().ClientIP(), stack,
			))
		}
	}()

	db := conn.GetDB()
	cache := conn.GetCache()

	// at most maxRunning answers at a time per account (or address): each
	// one holds only a part of what a long answer can cost
	runner := conn.GetCtx().ClientIP()
	if user != nil {
		runner = "user:" + user.Username
	}
	if !startRunning(runner) {
		message := fmt.Sprintf("同时进行的回答最多 %d 个，请等前面的回答写完再发（本次没有扣点）。", maxRunning)
		conn.Send(globals.ChatSegmentResponse{Conversation: instance.GetId()})
		conn.Send(globals.ChatSegmentResponse{Message: message, End: true})
		return message
	}
	defer stopRunning(runner)

	// an account suspended while the page was open (risk control)
	if user != nil && user.IsBanned(db) {
		message := auth.ErrAccountSuspended.Error()
		conn.Send(globals.ChatSegmentResponse{Conversation: instance.GetId()})
		conn.Send(globals.ChatSegmentResponse{Message: message, End: true})
		return message
	}

	// jailbreak prompts in the newest message or a preset's system prompt
	// (19.98: the website too; earlier messages were checked when sent)
	if request := instance.GetChatMessage(restart); len(request) > 0 {
		texts := []string{utils.PlainText(latestUserMessage(request))}
		for _, m := range request {
			if m.Role == globals.System {
				texts = append(texts, m.Content)
			}
		}
		if message, blocked := jailbreakBlockedFrom(db, user, "web", instance.GetModel(), texts); blocked {
			instance.HideLatestUserMessage()
			conn.Send(globals.ChatSegmentResponse{Conversation: instance.GetId()})
			conn.Send(globals.ChatSegmentResponse{Message: message, End: true})
			return message
		}
	}

	// every message is checked before it goes to a model (moderation.go)
	if latest := latestUserMessage(instance.GetChatMessage(restart)); latest != "" {
		typed := utils.PlainText(latest)
		if verdict := checkContent(typed, firstImage(latest)); verdict.Blocked {
			recordBlocked(db, auth.GetId(db, user), "web", instance.GetModel(), typed, verdict)
			// not kept in the conversation (19.71): it went to the providers
			// with the next turn's history and to the memory helpers
			instance.HideLatestUserMessage()
			message := verdict.Reason()
			conn.Send(globals.ChatSegmentResponse{Conversation: instance.GetId()})
			conn.Send(globals.ChatSegmentResponse{Message: message, End: true})
			return message
		}
	}

	model := instance.GetModel()
	// "自动选模型": pick the model for this message; the conversation keeps
	// "auto" (restored when the answer is done)
	marker := ""
	if model == AutoModel {
		request := instance.GetChatMessage(restart)
		withPDF := false
		for _, m := range request {
			if len(m.Files) > 0 {
				withPDF = true
			}
		}
		choice := chooseAutoModelFor(memory.LatestUserText(request), requestHistory(instance, restart), instance.AutoModels, withPDF)
		if choice.Model == "" {
			message := "自动选模型暂时不可用（没有可用的模型），请手动选择一个模型。"
			conn.Send(globals.ChatSegmentResponse{Conversation: instance.GetId()})
			conn.Send(globals.ChatSegmentResponse{Message: message, End: true})
			return message
		}
		model = choice.Model
		marker = autoMarkerLine(choice)
		instance.SetModel(model)
		defer instance.SetModel(AutoModel)
	}
	segment := stripAutoMarkers(adapter.ClearMessages(model, web.ToChatSearched(instance, restart)))

	if note, ok := imageModelQuestion(model, segment); ok {
		conn.Send(globals.ChatSegmentResponse{Conversation: instance.GetId()})
		conn.Send(globals.ChatSegmentResponse{Message: note, Quota: 0, End: true})
		return note
	}

	// the user's memory notes (read from the message as typed, before web
	// search results or carried images are added)
	// All of these are added to the latest message, not the system prompt,
	// so the earlier conversation stays cached (KnowledgeHit then tells the
	// adapter that the latest message will not be sent the same way again).
	instance.KnowledgeHit = false
	latestUserText := memory.LatestUserText(instance.GetChatMessage(restart))
	var notes []string
	// an incognito conversation neither uses nor updates memory (19.105)
	incognito := instance.Ephemeral()
	if prompt := webMemoryPrompt(db, user, model, latestUserText); prompt != "" && !incognito {
		notes = append(notes, prompt)
	}
	// long memory: the summary of messages that left the context window,
	// and related exchanges from other conversations (when turned on)
	history := requestHistory(instance, restart)
	if !incognito {
		if prompt := summaryPromptFor(db, user, model, instance.GetId(), history, summaryWindow(instance)); prompt != "" {
			notes = append(notes, prompt)
		}
		if prompt := recallPrompt(db, user, model, instance.GetId(), latestUserText); prompt != "" {
			notes = append(notes, prompt)
		}
	}
	// "使用知识库" switch: related passages of the user's documents
	if instance.Knowledge && knowledgeModel(model) {
		if prompt := knowledgePrompt(db, user, latestUserText); prompt != "" {
			segment = withKnowledge(segment, prompt)
			instance.KnowledgeHit = true
		}
	}
	if len(notes) > 0 {
		block := strings.Join(notes, "\n\n")
		if !instance.KnowledgeHit {
			// (the knowledge passages already end with this line)
			block += "\n\n[用户的问题]"
		}
		segment = memory.InjectLatest(segment, block)
		instance.KnowledgeHit = true
	}
	// "语音对话": the message was spoken and the answer will be read aloud
	if instance.Voice {
		segment = withVoiceNote(segment)
		instance.KnowledgeHit = true
	}
	// saving mode: long answers older than the last two are cut, and
	// pictures of older messages are not sent again (19.81)
	if instance.Slim {
		segment = slimOldAnswers(segment)
		if globals.IsVisionModel(model) {
			segment = slimOldImages(segment)
		}
	}

	// no output limit on the website (since 19.51): every model writes as
	// much as it needs, thinking included, up to its own maximum; usage is
	// billed and the hold before the request is capped separately
	var maxTokens *int

	var reservation *auth.QuotaReservation
	var plan bool
	var check error
	if globals.IsVideoModel(model) {
		reservation, check = auth.ReserveVideoQuota(db, user, 0, model, utils.VideoSeconds(instance.VideoSeconds), instance.VideoResolution, true)
	} else {
		reservation, plan, check = auth.ReserveModelQuotaWithSubscription(db, cache, user, 0, model, segment, maxTokens)
	}
	defer reservation.Release(db)
	conn.Send(globals.ChatSegmentResponse{
		Conversation: instance.GetId(),
		Frozen:       reservation.Amount(),
	})

	if check != nil {
		message := check.Error()
		conn.Send(globals.ChatSegmentResponse{
			Message: message,
			Quota:   0,
			End:     true,
		})
		return message
	}

	// a low balance limits how long this answer can be (it must not cost
	// more than the balance); a well-funded account is not limited
	balanceCap := 0
	if user != nil && reservation != nil && !globals.IsVideoModel(model) {
		if tokens := auth.AffordableOutputTokens(db, user, model, segment, reservation.Amount(), 0); tokens > 0 {
			balanceCap = tokens
			maxTokens = &balanceCap
		}
	}

	if marker != "" {
		conn.Send(globals.ChatSegmentResponse{Message: marker})
	}

	chosen := instance.Effort
	if chosen == "auto" {
		chosen = autoEffort(latestUserText, segment) // 19.81
	}
	effort := webReasoningEffort(chosen)
	lowered := lowerEffortForBalance(model, balanceCap, chosen)
	if lowered != nil {
		effort = lowered
	}

	buffer := utils.NewBuffer(model, segment, channel.ChargeInstance.GetCharge(model))
	started := time.Now()
	hit, err := createChatTask(conn, user, buffer, db, cache, model, instance, segment, plan, maxTokens, effort)
	stopped := conn.stopped.Load()
	if stopped && !hit && err == nil {
		// stopped before any answer: the prompt the model read is a loss
		// of the site, not charged on the website (19.94)
		promptRead(db, user, "web", buffer, started, false)
	}

	admin.AnalyseRequest(model, buffer, err)
	if adapter.IsPartialError(err) && !buffer.IsEmpty() {
		// the user has the part that was written: bill it (estimated from
		// the text when the upstream reported no usage) instead of nothing
		globals.Warn(fmt.Sprintf("answer cut after part was sent: %s (model: %s, client: %s)", err, model, conn.GetCtx().ClientIP()))
		if !hit {
			CollectQuota(conn.GetCtx(), user, buffer, plan, nil, reservation)
		}
		instance.SetAnswered(true)
		note := "\n\n（回答写到一半中断了：" + utils.LogSafe(err.Error(), 120) + "。已按写出的部分扣点，可以发「继续」接着写。）"
		conn.Send(globals.ChatSegmentResponse{
			Message: note,
			Quota:   buffer.GetQuota(),
			End:     true,
			Plan:    plan,
		})
		return marker + buffer.Read() + note
	}
	if adapter.IsAvailableError(err) {
		globals.Warn(fmt.Sprintf("%s (model: %s, client: %s)", err, model, conn.GetCtx().ClientIP()))

		auth.RevertSubscriptionUsage(db, cache, user, model, plan)
		message := "请求失败，本次未扣点。原因：" + err.Error()
		conn.Send(globals.ChatSegmentResponse{
			Message:    message,
			End:        true,
			Retry:      offerOtherModels(model, err),
			Regenerate: adapter.IsVideoStartedError(err),
		})
		return marker + message
	}

	if !hit {
		if err == nil && buffer.IsEmpty() && buffer.FinishReason() == "content_filter" {
			// declined by the provider's safeguards: a strike (19.98)
			noteSafeguardRefusalFrom(db, user, "web", model, buffer.RefusalCategory(), utils.PlainText(latestUserMessage(segment)))
		}
		CollectQuota(conn.GetCtx(), user, buffer, plan, err, reservation)
	}

	if buffer.IsEmpty() {
		// Not charged (CollectQuota releases the hold), except thinking that
		// used up the length (19.72). Quota replaces the preview shown while
		// the model was working.
		message := emptyReplyMessage
		if stopped {
			message = stoppedEmptyMessage
		}
		var quota float32
		if buffer.PromptCharged() && !hit && !plan && user != nil {
			// declined by the provider's safeguards and billed (19.98)
			quota = buffer.GetQuota()
			message = fmt.Sprintf(emptyRefusedChargedMessage, strconv.FormatFloat(float64(quota), 'f', 2, 32))
		} else if out := buffer.Usage.OutputTokens; out != nil && *out > 0 {
			charged := thinkingUsedUpLength(buffer) && !hit && !plan && user != nil
			switch {
			case charged:
				quota = buffer.GetQuota()
				points := strconv.FormatFloat(float64(quota), 'f', 2, 32)
				message = fmt.Sprintf(emptyReasoningMessage, points)
				if balanceCap > 0 {
					message = fmt.Sprintf(lowBalanceMessage, points)
				}
			case buffer.FinishReason() == "content_filter":
				message = emptyRefusedMessage
			case balanceCap > 0 && buffer.FinishReason() == "length":
				message = lowBalanceFreeMessage
			default:
				message = emptyThinkingMessage
			}
		}
		conn.Send(globals.ChatSegmentResponse{
			Message: message,
			Quota:   quota,
			End:     true,
			Plan:    plan,
		})
		return marker + message
	}

	instance.SetAnswered(true)
	note := ""
	if balanceCap > 0 && buffer.CountOutputToken(false) >= balanceCap*95/100 {
		note = lowBalanceNote // stopped by the balance limit, not finished
	}
	if lowered != nil {
		note += lowEffortNote
	}
	if note != "" {
		conn.Send(globals.ChatSegmentResponse{
			Message: note,
			End:     true,
			Quota:   buffer.GetQuota(),
			Plan:    plan,
		})
		return marker + buffer.ReadWithDefault(defaultMessage) + note
	}

	conn.Send(globals.ChatSegmentResponse{
		End:   true,
		Quota: buffer.GetQuota(),
		Plan:  plan,
	})

	return marker + buffer.ReadWithDefault(defaultMessage)
}

// offerOtherModels: a Claude request that failed on the provider's side
// (overloaded, down, timed out; not a bad request, moderation or balance)
// gets buttons to answer again with a GPT or a Gemini model (19.65).
func offerOtherModels(model string, err error) bool {
	return strings.HasPrefix(strings.ToLower(model), "claude-") && monitor.CountsAsFailure(err)
}

func derefInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// requestHistory is the whole conversation a request continues (for a
// regenerated answer, without the answers being replaced).
func requestHistory(instance *conversation.Conversation, restart bool) []globals.Message {
	history := conversation.CopyMessage(instance.Message)
	if restart {
		for len(history) > 0 && history[len(history)-1].Role == globals.Assistant {
			history = history[:len(history)-1]
		}
	}
	return history
}

// startMemoryWork runs the background memory work for the turn just saved.
func startMemoryWork(db *sql.DB, user *auth.User, instance *conversation.Conversation) {
	// only after a real answer (19.71): a turn refused for the balance, a
	// suspended account, the content check or an upstream error saved its
	// error text as the answer, and the site paid the helpers anyway
	if user == nil || instance == nil || instance.GetId() <= 0 || !instance.Answered() {
		return
	}
	history := conversation.CopyMessage(instance.Message)
	if len(history) == 0 || history[len(history)-1].Role != globals.Assistant {
		return
	}
	go afterWebTurn(db, user, instance.GetModel(), instance.GetId(), history, summaryWindow(instance))
}

// Saving mode keeps the last slimKeep answers whole and cuts older answers
// longer than slimRunes to their start: long code or articles from earlier
// turns are what makes a chat's input grow fastest.
const (
	slimKeep  = 2
	slimRunes = 800
)

func slimOldAnswers(messages []globals.Message) []globals.Message {
	kept := 0
	out := append([]globals.Message{}, messages...)
	for i := len(out) - 1; i >= 0; i-- {
		if out[i].Role != globals.Assistant {
			continue
		}
		if kept < slimKeep {
			kept++
			continue
		}
		runes := []rune(out[i].Content)
		if len(runes) > slimRunes {
			out[i].Content = string(runes[:slimRunes]) + fmt.Sprintf("\n…（较早的长回答，为节省 Token 只保留开头，原文共 %d 字）", len(runes))
		}
	}
	return out
}

// Saving mode also leaves out the pictures of messages older than the last
// slimImageTurns questions (19.81): a vision model got every photo of the
// last few turns again with each question (about 1,000-1,500 input tokens
// a picture), also when the talk had moved on. They are sent as before when
// the latest question speaks of a picture.
const slimImageTurns = 2

var imageMention = regexp.MustCompile(`(?i)图|照片|相片|截图|截屏|画面|image|picture|photo|screenshot`)

func slimOldImages(messages []globals.Message) []globals.Message {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role != globals.User {
			continue
		}
		text, _ := utils.ExtractImages(messages[i].Content, true)
		if imageMention.MatchString(strings.ReplaceAll(text, globals.CarriedImageNote, "")) {
			return messages // "上面那张图…": the pictures are needed
		}
		break
	}
	out := append([]globals.Message{}, messages...)
	turns := 0
	for i := len(out) - 1; i >= 0; i-- {
		if out[i].Role != globals.User {
			continue
		}
		turns++
		if turns <= slimImageTurns {
			continue
		}
		text, images := utils.ExtractImages(out[i].Content, true)
		if len(images) == 0 {
			continue
		}
		text = strings.TrimSpace(strings.ReplaceAll(text, globals.CarriedImageNote, ""))
		out[i].Content = strings.TrimSpace(text + fmt.Sprintf("\n[这条消息原有 %d 张图片，为节省 Token 本轮没有再发送]", len(images)))
	}
	return out
}

// "自动" thinking strength (19.81, chosen by the user): a short everyday
// message (a greeting, a one-line question) is answered with little
// thinking ("省钱"); anything longer, with code, a file or a picture, or that
// asks to explain, reason, calculate or write is left at the model's
// default ("标准"). Thinking tokens are billed as output, the dearest part.
const autoSimpleRunes = 40

var autoComplex = regexp.MustCompile(`(?i)为什么|为何|怎么|如何|怎样|证明|推导|分析|比较|对比|区别|解释|原理|设计|优化|代码|程序|函数|报错|bug|算法|计算|数学|方程|公式|写一|写个|写篇|帮我写|翻译|总结|概括|方案|计划|论文|报告|步骤|why|how|prove|explain|analy|compare|code|debug|error|calculat|write|translate|summar|plan`)

func autoEffort(latest string, segment []globals.Message) string {
	text := strings.TrimSpace(latest)
	if text == "" || utf8.RuneCountInString(text) > autoSimpleRunes || strings.Contains(text, "```") || autoComplex.MatchString(text) {
		return ""
	}
	// a picture or file in the question: not a small talk
	for i := len(segment) - 1; i >= 0; i-- {
		if segment[i].Role != globals.User {
			continue
		}
		if len(segment[i].Files) > 0 || strings.Contains(segment[i].Content, "data:image/") {
			return ""
		}
		break
	}
	return "saving"
}

// webReasoningEffort maps the chat page's thinking strength to
// reasoning_effort (applied to OpenAI reasoning models): "saving" thinks
// less, "deep" more, anything else leaves the model's default.
func webReasoningEffort(effort string) *string {
	var value string
	switch effort {
	case "saving":
		value = "low"
	case "deep":
		value = "high"
	default:
		return nil
	}
	return &value
}
