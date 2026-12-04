package manager

import (
	"bytes"
	"chat/adapter/claude"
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
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Native Anthropic Messages API relay (/v1/messages), so that Claude Code
// and other Anthropic SDK clients can use this site as their base URL. The
// request body is forwarded to a Claude channel unchanged (except for model
// name mapping) and the response is streamed back unchanged; usage from the
// upstream response is billed with the same rules as every other request.

const maxMessagesBodyBytes = 32 << 20 // 32 MB

type messagesRequestMeta struct {
	Model     string          `json:"model"`
	MaxTokens *int            `json:"max_tokens"`
	Stream    bool            `json:"stream"`
	System    json.RawMessage `json:"system"`
	Messages  json.RawMessage `json:"messages"`
	Tools     json.RawMessage `json:"tools"`
}

// anthropicError writes an error in the Anthropic API shape.
func anthropicError(c *gin.Context, status int, errType, message string) {
	c.AbortWithStatusJSON(status, gin.H{
		"type":  "error",
		"error": gin.H{"type": errType, "message": message},
	})
}

// estimateImageMarker stands for one image in the text that is estimated;
// the token counter counts it as utils.EstimatedImageTokens.
const estimateImageMarker = "data:image/png;base64,iVBORw0K\n"

// encryptedCharsPerToken approximates how much a blob of encrypted reasoning
// (Responses API "encrypted_content") costs when it is sent back: the
// upstream bills the reasoning it stands for as input. Tokenizing the base64
// text itself would count several times too much, ignoring it far too little.
const encryptedCharsPerToken = 8

// collectText gathers the strings of a JSON value. It is only used to
// estimate the prompt size for the pre-request hold: text is counted as
// text, images as a fixed estimate, encrypted reasoning approximately.
func collectText(raw json.RawMessage, out *strings.Builder) {
	if len(raw) == 0 {
		return
	}
	var value interface{}
	if err := json.Unmarshal(raw, &value); err != nil {
		return
	}
	var walk func(v interface{})
	walk = func(v interface{}) {
		switch t := v.(type) {
		case string:
			if strings.HasPrefix(t, "data:image/") {
				out.WriteString(estimateImageMarker) // inline input image
				return
			}
			if strings.HasPrefix(t, "data:") {
				return // other base64 data URL
			}
			out.WriteString(t)
			out.WriteByte('\n')
		case []interface{}:
			for _, item := range t {
				walk(item)
			}
		case map[string]interface{}:
			for key, item := range t {
				switch key {
				case "data":
					// Anthropic base64 media ({"type":"base64","data":...})
					if t["type"] == "base64" {
						out.WriteString(estimateImageMarker)
					}
					continue
				case "signature":
					continue // thinking signatures are not billed as text
				case "encrypted_content":
					if s, ok := item.(string); ok {
						n := len(s) / encryptedCharsPerToken
						if n > 200000 {
							n = 200000
						}
						out.WriteString(strings.Repeat(" x", n)) // about one token each
						out.WriteByte('\n')
					}
					continue
				}
				walk(item)
			}
		}
	}
	walk(value)
}

// replaceModel rewrites only the "model" field, keeping every other field
// byte-for-byte.
func replaceModel(body []byte, model string) ([]byte, error) {
	return setJSONField(body, "model", model)
}

// setJSONField sets one top-level field of a JSON object, keeping every
// other field byte-for-byte.
func setJSONField(body []byte, key string, value interface{}) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	fields[key] = encoded
	return json.Marshal(fields)
}

// capAnthropicMaxTokens lowers max_tokens to what the balance can pay for
// (19.71). A fixed thinking budget must stay below max_tokens: it is
// lowered with it, or the cap is skipped when that is impossible (the
// balance still never goes below 0; the rest is the site's loss).
func capAnthropicMaxTokens(body []byte, current *int, limit int) []byte {
	if limit <= 0 || (current != nil && *current <= limit) {
		return body
	}
	var meta struct {
		Thinking *struct {
			Type         string `json:"type"`
			BudgetTokens int    `json:"budget_tokens"`
		} `json:"thinking"`
	}
	_ = json.Unmarshal(body, &meta)
	out := body
	if meta.Thinking != nil && meta.Thinking.Type == "enabled" && meta.Thinking.BudgetTokens >= limit {
		budget := limit - 1
		if budget < 1024 {
			return body
		}
		var thinking map[string]interface{}
		var fields map[string]json.RawMessage
		if json.Unmarshal(body, &fields) != nil || json.Unmarshal(fields["thinking"], &thinking) != nil {
			return body
		}
		thinking["budget_tokens"] = budget
		var err error
		if out, err = setJSONField(out, "thinking", thinking); err != nil {
			return body
		}
	}
	if capped, err := setJSONField(out, "max_tokens", limit); err == nil {
		return capped
	}
	return body
}

// claudeChannels returns the channels that serve model through the Claude
// Messages API for the user's group, in the usual priority / weight order:
// the Claude API and the backup lines (Bedrock, Vertex; 19.64), which are
// left out when the user turned them off.
func claudeChannels(model, group string, backup bool) []*channel.Channel {
	ticker := channel.ConduitInstance.GetTicker(model, group)
	if ticker == nil || ticker.IsEmpty() {
		return nil
	}
	var result []*channel.Channel
	for !ticker.IsDone() {
		ch := ticker.Next()
		if ch == nil {
			continue
		}
		if t := ch.GetType(); t == globals.ClaudeChannelType || (backup && claude.IsBackupPlatform(t)) {
			result = append(result, ch)
		}
	}
	return result
}

// channelSecret: the key a channel signs in with (a Vertex service account
// key is one secret even across lines).
func channelSecret(ch *channel.Channel) string {
	if ch.GetType() == globals.VertexChannelType {
		return ch.GetSecret()
	}
	return ch.GetRandomSecret()
}

// streamUsage accumulates usage and visible text from Anthropic SSE events.
type streamUsage struct {
	usage claude.ResponseUsage
	text  strings.Builder
	seen  bool
	// final: message_delta (the real output count) arrived. message_start
	// already says output_tokens 1, so a stream cut before the end must
	// not be billed as one token.
	final bool
	// shown: text or tool input reached the client (thinking does not
	// count); stop: why the model stopped, a safeguard refusal (19.96)
	shown bool
	stop  messagesStop
	// id / model: what Anthropic answered with (19.104)
	id, model string
}

// messagesStop is a refusal by Anthropic's safeguards (19.96): stop_reason
// "refusal", with stop_details.category ("" when null).
type messagesStop struct {
	Refused  bool
	Category string
}

type stopDetails struct {
	Category *string `json:"category"`
}

func stopOf(reason string, details ...*stopDetails) messagesStop {
	stop := messagesStop{Refused: reason == "refusal"}
	for _, d := range details {
		if d != nil && d.Category != nil {
			stop.Category = *d.Category
		}
	}
	return stop
}

// refusalBilledCategories: the refusals Anthropic bills even when they come
// before any output ("How refusals are billed", platform.claude.com, read
// 2026-11-26); the others before any output are free.
var refusalBilledCategories = map[string]bool{"bio": true, "frontier_llm": true, "reasoning_extraction": true}

// refusalKey: the gin context key of a refusal before anything was shown.
const refusalKey = "messages_refusal"

func (s *streamUsage) consume(data []byte) {
	var event struct {
		Type    string `json:"type"`
		Message *struct {
			Id    string                `json:"id"`
			Model string                `json:"model"`
			Usage *claude.ResponseUsage `json:"usage"`
		} `json:"message"`
		Usage *claude.ResponseUsage `json:"usage"`
		Delta *struct {
			Type        string       `json:"type"`
			Text        string       `json:"text"`
			Thinking    string       `json:"thinking"`
			PartialJSON string       `json:"partial_json"`
			StopReason  string       `json:"stop_reason"`
			StopDetails *stopDetails `json:"stop_details"`
		} `json:"delta"`
		StopDetails *stopDetails `json:"stop_details"`
	}
	if err := json.Unmarshal(data, &event); err != nil {
		return
	}
	switch event.Type {
	case "message_start":
		if event.Message != nil {
			s.id, s.model = event.Message.Id, event.Message.Model
		}
		if event.Message != nil && event.Message.Usage != nil {
			s.usage.Merge(event.Message.Usage)
			s.seen = true
		}
	case "message_delta":
		if event.Usage != nil {
			s.usage.Merge(event.Usage)
			s.seen = true
			s.final = true
		}
		if event.Delta != nil && event.Delta.StopReason != "" {
			s.stop = stopOf(event.Delta.StopReason, event.Delta.StopDetails, event.StopDetails)
		}
	case "content_block_delta":
		if event.Delta != nil {
			s.text.WriteString(event.Delta.Text)
			s.text.WriteString(event.Delta.Thinking)
			s.text.WriteString(event.Delta.PartialJSON)
			if event.Delta.Text != "" || event.Delta.PartialJSON != "" {
				s.shown = true
			}
		}
	}
}

func MessagesRelayAPI(c *gin.Context) {
	relayMessages(c, false)
}

// CountTokensRelayAPI forwards /v1/messages/count_tokens (free upstream, so
// nothing is charged).
func CountTokensRelayAPI(c *gin.Context) {
	relayMessages(c, true)
}

func relayMessages(c *gin.Context, countTokens bool) {
	if globals.CloseRelay {
		anthropicError(c, http.StatusForbidden, "permission_error", "relay api is disabled")
		return
	}

	username := utils.GetUserFromContext(c)
	if username == "" || utils.GetAgentFromContext(c) != "api" {
		anthropicError(c, http.StatusUnauthorized, "authentication_error", "invalid api key")
		return
	}

	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxMessagesBodyBytes+1))
	if err != nil {
		anthropicError(c, http.StatusBadRequest, "invalid_request_error", "cannot read request body")
		return
	}
	if len(body) > maxMessagesBodyBytes {
		anthropicError(c, http.StatusRequestEntityTooLarge, "request_too_large", "request body is too large")
		return
	}

	var meta messagesRequestMeta
	if err := json.Unmarshal(body, &meta); err != nil || strings.TrimSpace(meta.Model) == "" {
		anthropicError(c, http.StatusBadRequest, "invalid_request_error", "invalid request body: model is required")
		return
	}
	model := strings.TrimSpace(meta.Model)

	if err := auth.CheckTokenModel(c, model); err != nil {
		anthropicError(c, http.StatusForbidden, "permission_error", err.Error())
		return
	}

	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)
	user := &auth.User{Username: username}
	group := auth.GetGroup(db, user)

	// a model shut down by Anthropic or delisted by the site: say which
	// model to use instead
	if err := globals.CheckRetiredModel(model); err != nil {
		anthropicError(c, http.StatusNotFound, "not_found_error", err.Error())
		return
	}

	channels := claudeChannels(model, group, !auth.NoBackup(db, user))
	if len(channels) == 0 {
		anthropicError(c, http.StatusNotFound, "not_found_error",
			fmt.Sprintf("model %s is not available on the Claude Messages API; /v1/messages serves Claude models only", model))
		return
	}

	// every message is checked before it goes to a model (moderation.go);
	// counting tokens sends nothing to the model
	if !countTokens {
		// jailbreak prompts, plugins and fake system messages (19.97)
		if message, blocked := jailbreakBlocked(db, user, model, anthropicPromptTexts(body)); blocked {
			anthropicError(c, http.StatusForbidden, "permission_error", message)
			return
		}
		// the newest message with its first picture, and the system prompt
		// (19.98)
		if message, blocked := apiContentBlocked(db, user, model, memory.LatestAnthropicUserText(body),
			latestAnthropicImage(body), anthropicSystemText(body)); blocked {
			anthropicError(c, http.StatusBadRequest, "invalid_request_error", message)
			return
		}
		// distillation watch: alerts only (19.100)
		watchDistillation(db, utils.GetCacheFromContext(c), user, anthropicSystemText(body),
			memory.LatestAnthropicUserText(body), anthropicUserTurns(body))
	}

	// the user's memory notes, appended to "system" (billed as input)
	if prompt := apiMemoryPrompt(c, db, user, model, memory.LatestAnthropicUserText(body)); prompt != "" {
		if updated, err := memory.InjectAnthropicBody(body, prompt); err == nil {
			body = updated
			_ = json.Unmarshal(body, &meta)
		}
	}

	// the key's "使用我的知识库" switch: plain chat turns only (no tools)
	knowledgeHit := false
	if !countTokens && apiKnowledgeOn(c) && anthropicPlainTurn(body) {
		if prompt := knowledgePrompt(db, user, memory.LatestAnthropicUserText(body)); prompt != "" {
			if updated, ok := anthropicKnowledge(body, prompt); ok {
				body, knowledgeHit = updated, true
				_ = json.Unmarshal(body, &meta)
			}
		}
	}

	// Estimate the prompt for the pre-request hold; the final charge uses
	// the usage reported by Anthropic.
	var promptText strings.Builder
	collectText(meta.System, &promptText)
	collectText(meta.Messages, &promptText)
	collectText(meta.Tools, &promptText) // tool definitions are billed as input too
	messages := []globals.Message{{Role: globals.User, Content: promptText.String()}}

	var reservation *auth.QuotaReservation
	plan := false
	if !countTokens {
		var check error
		check, plan, reservation = checkEnableState(db, cache, user, auth.GetTokenID(c), model, messages, meta.MaxTokens)
		if check != nil {
			status, errType := http.StatusForbidden, "permission_error"
			if auth.IsQuotaError(check) {
				// Anthropic reports balance problems as 402 billing_error.
				// A 403 makes clients such as the Claude desktop app tell
				// the user that the API key itself was rejected.
				status, errType = http.StatusPaymentRequired, "billing_error"
			}
			globals.Info(fmt.Sprintf("[messages] refused %s (user %s) with %d: %s",
				model, username, status, utils.LogSafe(check.Error(), 300)))
			anthropicError(c, status, errType, check.Error())
			return
		}
		defer reservation.Release(db)
		// the reply may not cost more than the balance or the sub-key's
		// quota (19.71; the balance never goes below 0)
		if reservation != nil {
			if limit := auth.AffordableOutputTokens(db, user, model, messages, reservation.Amount(), auth.GetTokenID(c)); limit > 0 {
				body = capAnthropicMaxTokens(body, meta.MaxTokens, limit)
			}
		}
	}
	// a subscription use taken above is given back when the request ends
	// without being settled (every channel failed, an upstream error was
	// passed on): 19.67
	settled := false
	defer func() {
		if !settled {
			auth.RevertSubscriptionUsage(db, cache, user, model, plan)
		}
	}()

	suffix := ""
	if countTokens {
		suffix = "/count_tokens"
	}

	if !countTokens {
		body = addPromptCache(body, saving.LongCache(db, user.GetID(db)), knowledgeHit)
	}

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()

	stream := meta.Stream && !countTokens
	build := func(ch *channel.Channel) (*http.Request, error) {
		upstreamModel := ch.GetModelReflect(model)
		payload := body
		if upstreamModel != model {
			var err error
			if payload, err = replaceModel(body, upstreamModel); err != nil {
				return nil, &badRequest{"invalid request body"}
			}
		}
		// a backup line that lacks something the request uses is skipped
		if why := claude.Unsupported(ch.GetType(), payload); why != "" {
			return nil, &skipChannel{why}
		}
		line := claude.Upstream{Platform: ch.GetType(), Endpoint: ch.GetEndpoint(), Secret: channelSecret(ch)}
		prepared, err := line.Prepare(ctx, upstreamModel, payload, stream, suffix,
			c.GetHeader("anthropic-version"), c.GetHeader("anthropic-beta"))
		if err == claude.ErrUnsupportedOnPlatform {
			return nil, &skipChannel{"token counting"}
		} else if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, prepared.URL, bytes.NewReader(prepared.Body))
		if err != nil {
			return nil, err
		}
		for k, v := range prepared.Headers {
			req.Header.Set(k, v)
		}
		if stream {
			req.Header.Set("Accept", "text/event-stream")
		}
		return req, nil
	}
	started := time.Now()
	var result *relayResult
	committed := false
	if stream || countTokens {
		result = sendWithFailover(ctx, "messages", model, channels, build)
	} else {
		// without streaming the answer comes all at once, possibly after
		// minutes: the connection is kept open meanwhile, and the whole
		// answer is read before anything else is sent (19.94)
		committed = waitWhole(c, cancel, func() {
			result = sendWithFailover(ctx, "messages", model, channels, build)
			if result.Resp != nil {
				result.Resp.Body = readWholeBody(result.Resp.Body)
			}
		})
	}
	if result.Resp == nil {
		if !result.Canceled {
			globals.Warn(fmt.Sprintf("[messages] %s (user %s) answered %d: %s", model, username, result.Status, utils.LogSafe(result.Message, 300)))
		} else if !countTokens {
			// the client gave up before the answer came: the model may
			// have read the whole prompt, which the provider bills (19.94)
			lost := utils.NewBuffer(model, messages, channel.ChargeInstance.GetCharge(model))
			lost.SetTokenName(globals.ApiTokenType)
			if onDisconnect(c, db, user, "messages", lost, started) {
				settled = true
				CollectQuota(c, user, lost, plan, nil, reservation)
			}
		}
		if committed {
			writeWholeJSON(c, true, result.Status, gin.H{"type": "error", "error": gin.H{"type": result.Type, "message": result.Message}})
			return
		}
		anthropicError(c, result.Status, result.Type, result.Message)
		return
	}
	resp := result.Resp
	defer resp.Body.Close()

	// Upstream error (a mistake in the request, or overloaded / 5xx after
	// every channel): passed on as it is.
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		globals.Warn(fmt.Sprintf("[messages] upstream returned %d for %s (user %s): %s",
			resp.StatusCode, model, username, utils.LogSafe(strings.TrimSpace(string(data)), 300)))
		contentType := resp.Header.Get("Content-Type")
		if contentType == "" {
			contentType = "application/json"
		}
		writeWhole(c, committed, resp.StatusCode, contentType, data)
		return
	}

	if countTokens {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		result.done(nil)
		c.Data(http.StatusOK, "application/json", data)
		return
	}

	buffer := utils.NewBuffer(model, messages, channel.ChargeInstance.GetCharge(model))
	buffer.SetTokenName(globals.ApiTokenType)

	var relayErr error
	if meta.Stream {
		relayErr = relayMessagesStream(c, resp, buffer, cancel)
	} else {
		relayErr = relayMessagesJSON(c, resp, buffer, committed)
	}

	if c.Request.Context().Err() != nil {
		// the client hung up (Esc in Claude Code, a closed tab): billed
		// normally, and not an error of the site
		relayErr = nil
		// nothing came back before it did, not even the usage: the prompt
		// read so far is charged (or noted as a loss), 19.94
		onDisconnect(c, db, user, "messages", buffer, started)
	}
	result.done(relayErr)
	admin.AnalyseRequest(model, buffer, relayErr)
	if v, ok := c.Get(refusalKey); ok {
		if stop, ok := v.(messagesStop); ok {
			noteRefusal(db, user, buffer, stop)
			// a strike towards the suspension, like a jailbreak (19.97)
			noteSafeguardRefusal(db, user, model, stop.Category, utils.PlainText(memory.LatestAnthropicUserText(body)))
		}
	}
	settled = true
	CollectQuota(c, user, buffer, plan, nil, reservation)
}

// noteRefusal logs a request Anthropic's safeguards declined before
// anything was shown (19.96); it is not charged. Declined before any
// output, Anthropic bills it only in refusalBilledCategories: that cost is
// noted as a loss here. Declined after thinking (output tokens, nothing
// shown), Anthropic bills it and CollectQuota notes the loss.
func noteRefusal(db *sql.DB, user *auth.User, buffer *utils.Buffer, stop messagesStop) {
	username := ""
	if user != nil {
		username = user.Username
	}
	category := stop.Category
	if category == "" {
		category = "null"
	}
	out := 0
	if buffer.Usage.OutputTokens != nil {
		out = *buffer.Usage.OutputTokens
	}
	billed := out > 0 || refusalBilledCategories[stop.Category]
	// the user pays what the provider bills (19.98, CollectQuota); with
	// "violation_free" on, the site does
	userPays := billed && user != nil && channel.SystemInstance.ViolationUserPays()
	globals.Info(fmt.Sprintf("[messages] %s (user %s) declined by Anthropic's safeguards before anything was shown (category %s, %d input, %d output tokens); provider bills it: %t, charged to the user: %t",
		buffer.Model, username, category, buffer.CountInputToken(), out, billed, userPays))
	if out == 0 && billed && !userPays {
		recordLoss(db, lossUserID(db, user), auth.LossEmpty, buffer)
	}
}

// relayMessagesJSON copies a non-streaming response and records its usage;
// committed: waitWhole already sent the status and spaces (19.94).
func relayMessagesJSON(c *gin.Context, resp *http.Response, buffer *utils.Buffer, committed bool) error {
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}

	var parsed struct {
		Id      string                `json:"id"`
		Model   string                `json:"model"`
		Usage   *claude.ResponseUsage `json:"usage"`
		Content []struct {
			Type     string          `json:"type"`
			Text     string          `json:"text"`
			Thinking string          `json:"thinking"`
			Input    json.RawMessage `json:"input"`
		} `json:"content"`
		StopReason  string       `json:"stop_reason"`
		StopDetails *stopDetails `json:"stop_details"`
	}
	if json.Unmarshal(data, &parsed) == nil {
		var text strings.Builder
		shown := false
		for _, block := range parsed.Content {
			text.WriteString(block.Text)
			text.WriteString(block.Thinking)
			text.Write(block.Input)
			if block.Text != "" || block.Type == "tool_use" || block.Type == "server_tool_use" {
				shown = true
			}
		}
		stop := stopOf(parsed.StopReason, parsed.StopDetails)
		buffer.SetUpstream(parsed.Id, parsed.Model)
		if writeMessagesOutcome(buffer, parsed.Usage, text.String(), shown, stop) {
			c.Set(refusalKey, stop)
		}
	}

	writeWhole(c, committed, http.StatusOK, "application/json", data)
	return nil
}

// relayMessagesStream copies SSE events to the client as they arrive and
// reads usage from message_start / message_delta, with keep-alive comments
// while the upstream is silent. If the client disconnects, the upstream
// request is cancelled and the output is estimated from the text received
// so far.
func relayMessagesStream(c *gin.Context, resp *http.Response, buffer *utils.Buffer, cancel context.CancelFunc) error {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	state := &streamUsage{}
	streamErr := copySSE(c, resp.Body, cancel, state.consume)
	buffer.SetUpstream(state.id, state.model)

	var usage *claude.ResponseUsage
	if state.seen {
		usage = &state.usage
		if !state.final {
			// cut before the end: at least what was received
			received := utils.NumTokensFromResponse(state.text.String(), buffer.GetModel())
			if usage.OutputTokens == nil || *usage.OutputTokens < received {
				usage.OutputTokens = &received
			}
		}
	}
	if writeMessagesOutcome(buffer, usage, state.text.String(), state.shown, state.stop) {
		c.Set(refusalKey, state.stop)
	}
	return streamErr
}

// writeMessagesResult feeds the response into the billing buffer. When the
// upstream never reported output tokens (for example the client hung up),
// the output is estimated from the text that was received.
func writeMessagesResult(buffer *utils.Buffer, usage *claude.ResponseUsage, text string) {
	writeMessagesOutcome(buffer, usage, text, text != "", messagesStop{})
}

// writeMessagesOutcome is writeMessagesResult knowing whether anything was
// shown and why the model stopped. A refusal by Anthropic's safeguards that
// showed nothing (no text, no tool call) is not charged, like every request
// refused (19.96, the pricing page: "请求被拒绝不扣点"; it used to be charged
// at the prompt's price, cache write included: 26.5 points for "你好" in
// Claude Code on Opus 5.5). The buffer keeps the usage, empty, with the
// finish reason content_filter, and true is returned: the caller notes it
// (relayMessages, noteRefusal).
func writeMessagesOutcome(buffer *utils.Buffer, usage *claude.ResponseUsage, text string, shown bool, stop messagesStop) bool {
	if stop.Refused && !shown {
		chunk := &globals.Chunk{Finish: "content_filter", Refusal: "null"}
		if stop.Category != "" {
			chunk.Refusal = stop.Category
		}
		if usage != nil {
			chunk.Usage = usage.TokenUsage()
		}
		buffer.WriteChunk(chunk)
		return true
	}
	if text == "" && usage == nil {
		// nothing came back (an error event before the answer started, or
		// the client hung up first): not charged, like everywhere else (19.67)
		return false
	}
	if text == "" {
		// tool calls and empty replies still cost tokens; keep the buffer
		// non-empty so the request is settled
		text = " "
	}
	buffer.Write(text)
	if usage != nil {
		buffer.WriteChunk(&globals.Chunk{Usage: usage.TokenUsage()})
		buffer.AddExtraUSD(usage.WebSearchFeeUSD()) // e.g. Claude Code's WebSearch
	}
	return false
}
