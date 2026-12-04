package manager

import (
	"bytes"
	"chat/admin"
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/memory"
	"chat/utils"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// OpenAI Responses API relay (/v1/responses), used by Codex and other newer
// OpenAI clients. Like the Messages relay, the request body is forwarded to
// an OpenAI-type channel unchanged (except for model name mapping) and the
// response is streamed back unchanged, so tools, reasoning and streaming
// work as they do against OpenAI. Usage from the upstream response is billed
// with the same rules as every other request.

type responsesRequestMeta struct {
	Model           string          `json:"model"`
	Stream          bool            `json:"stream"`
	MaxOutputTokens *int            `json:"max_output_tokens"`
	Instructions    json.RawMessage `json:"instructions"`
	Input           json.RawMessage `json:"input"`
	Tools           json.RawMessage `json:"tools"`
	// Background: a queued job that runs after the request returns, with
	// no usage in the response: it cannot be billed, so it is refused.
	Background bool `json:"background"`
}

// responsesUsage is the usage object of the Responses API.
type responsesUsage struct {
	InputTokens  *int `json:"input_tokens"`
	OutputTokens *int `json:"output_tokens"`
	TotalTokens  *int `json:"total_tokens"`
	InputDetails struct {
		CachedTokens     *int `json:"cached_tokens"`
		CacheWriteTokens *int `json:"cache_write_tokens"`
		// The 30-minute and 12-hour parts of cache_write_tokens.
		CacheWriteDetails struct {
			TTL12hTokens *int `json:"ttl_12h_tokens"`
		} `json:"cache_write_tokens_details"`
	} `json:"input_tokens_details"`
	OutputDetails struct {
		ReasoningTokens *int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
}

// tokenUsage converts to the billing usage. Input includes cached tokens.
// OpenAI includes reasoning in output_tokens; if a compatible upstream
// reports it outside (total > input + output), total - input is billed so
// reasoning is charged once either way.
func (u *responsesUsage) tokenUsage() *globals.TokenUsage {
	if u == nil {
		return nil
	}
	output := u.OutputTokens
	if u.OutputTokens != nil && u.TotalTokens != nil && u.InputTokens != nil {
		if rest := *u.TotalTokens - *u.InputTokens; rest > *u.OutputTokens {
			output = &rest
		}
	}
	return &globals.TokenUsage{
		InputTokens:        u.InputTokens,
		OutputTokens:       output,
		CacheReadTokens:    u.InputDetails.CachedTokens,
		CacheWriteTokens:   u.InputDetails.CacheWriteTokens,
		CacheWrite1hTokens: u.InputDetails.CacheWriteDetails.TTL12hTokens,
		ReasoningTokens:    u.OutputDetails.ReasoningTokens,
	}
}

// openAIRelayError writes an error in the OpenAI API shape.
func openAIRelayError(c *gin.Context, status int, errType, message string) {
	c.AbortWithStatusJSON(status, gin.H{
		"error": gin.H{"message": message, "type": errType, "code": nil, "param": nil},
	})
}

// upstreamResponsesURL builds the Responses endpoint for a channel endpoint.
func upstreamResponsesURL(endpoint, suffix string) string {
	endpoint = strings.TrimSuffix(strings.TrimSpace(endpoint), "/")
	endpoint = strings.TrimSuffix(endpoint, "/v1")
	return endpoint + "/v1/responses" + suffix
}

// channelsOfType returns the channels of one type that serve model for the
// user's group, in the usual priority / weight order.
func channelsOfType(model, group, channelType string) []*channel.Channel {
	ticker := channel.ConduitInstance.GetTicker(model, group)
	if ticker == nil || ticker.IsEmpty() {
		return nil
	}
	var result []*channel.Channel
	for !ticker.IsDone() {
		if ch := ticker.Next(); ch != nil && ch.GetType() == channelType {
			result = append(result, ch)
		}
	}
	return result
}

// responsesStream accumulates usage and visible text from Responses SSE
// events.
type responsesStream struct {
	usage    *responsesUsage
	text     strings.Builder
	searches int // web_search_call items in the finished response
	// id / model: what OpenAI answered with (19.104)
	id, model string
}

// webSearchCalls counts the web searches of a Responses output ($10 per
// 1,000 calls on top of the tokens, per the OpenAI pricing page).
func webSearchCalls(output []json.RawMessage) int {
	n := 0
	for _, item := range output {
		var head struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(item, &head) == nil && head.Type == "web_search_call" {
			n++
		}
	}
	return n
}

const webSearchUSDPerCall = 10.0 / 1000

func (s *responsesStream) consume(data []byte) {
	var event struct {
		Type     string `json:"type"`
		Delta    string `json:"delta"`
		Response *struct {
			Id     string            `json:"id"`
			Model  string            `json:"model"`
			Usage  *responsesUsage   `json:"usage"`
			Output []json.RawMessage `json:"output"`
		} `json:"response"`
	}
	if err := json.Unmarshal(data, &event); err != nil {
		return
	}
	if event.Response != nil && event.Response.Id != "" && s.id == "" {
		s.id, s.model = event.Response.Id, event.Response.Model
	}
	switch event.Type {
	case "response.completed", "response.incomplete", "response.failed":
		if event.Response != nil && event.Response.Usage != nil {
			s.usage = event.Response.Usage
			s.searches = webSearchCalls(event.Response.Output)
		}
	default:
		// output_text, reasoning summary and function-call argument deltas
		if strings.HasSuffix(event.Type, ".delta") {
			s.text.WriteString(event.Delta)
		}
	}
}

func ResponsesRelayAPI(c *gin.Context) {
	relayResponses(c, "")
}

// ResponsesCompactRelayAPI forwards /v1/responses/compact (Codex's remote
// conversation compaction).
func ResponsesCompactRelayAPI(c *gin.Context) {
	relayResponses(c, "/compact")
}

func relayResponses(c *gin.Context, suffix string) {
	if globals.CloseRelay {
		openAIRelayError(c, http.StatusForbidden, "access_denied_error", "relay api is disabled")
		return
	}

	username := utils.GetUserFromContext(c)
	if username == "" || utils.GetAgentFromContext(c) != "api" {
		openAIRelayError(c, http.StatusUnauthorized, "invalid_request_error", "invalid api key")
		return
	}

	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxMessagesBodyBytes+1))
	if err != nil {
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", "cannot read request body")
		return
	}
	if len(body) > maxMessagesBodyBytes {
		openAIRelayError(c, http.StatusRequestEntityTooLarge, "invalid_request_error", "request body is too large")
		return
	}

	var meta responsesRequestMeta
	if err := json.Unmarshal(body, &meta); err != nil || strings.TrimSpace(meta.Model) == "" {
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", "invalid request body: model is required")
		return
	}
	model := strings.TrimSpace(meta.Model)
	if meta.Background {
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error",
			"background responses are not supported on this site; send the request without \"background\" (本站不支持后台任务，请去掉 background 参数)")
		return
	}

	if err := auth.CheckTokenModel(c, model); err != nil {
		openAIRelayError(c, http.StatusForbidden, "permission_error", err.Error())
		return
	}

	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)
	user := &auth.User{Username: username}
	group := auth.GetGroup(db, user)

	if err := globals.CheckRetiredModel(model); err != nil {
		openAIRelayError(c, http.StatusNotFound, "invalid_request_error", err.Error())
		return
	}

	channels := channelsOfType(model, group, globals.OpenAIChannelType)
	if len(channels) == 0 {
		hint := ""
		if strings.HasPrefix(strings.ToLower(model), "claude") {
			hint = "; use /v1/messages (Anthropic format) or /v1/chat/completions for Claude models"
		}
		openAIRelayError(c, http.StatusNotFound, "invalid_request_error",
			fmt.Sprintf("model %s is not available on the Responses API%s", model, hint))
		return
	}

	// jailbreak prompts, plugins and fake system messages (19.97)
	if message, blocked := jailbreakBlocked(db, user, model, responsesPromptTexts(body)); blocked {
		openAIRelayError(c, http.StatusForbidden, "permission_error", message)
		return
	}

	// every message is checked before it goes to a model (moderation.go)
	if suffix == "" {
		// the newest message with its first picture, and the instructions
		// (19.98)
		if message, blocked := apiContentBlocked(db, user, model, memory.LatestResponsesUserText(body),
			latestResponsesImage(body), responsesInstructions(body)); blocked {
			openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", message)
			return
		}
		// distillation watch: alerts only (19.100)
		watchDistillation(db, utils.GetCacheFromContext(c), user, responsesInstructions(body),
			memory.LatestResponsesUserText(body), responsesUserTurns(body))
	}

	// the user's memory notes, appended to "instructions" (billed as input);
	// /compact only summarizes the conversation, so it gets none
	if suffix == "" {
		if prompt := apiMemoryPrompt(c, db, user, model, memory.LatestResponsesUserText(body)); prompt != "" {
			if updated, err := memory.InjectResponsesBody(body, prompt); err == nil {
				body = updated
				_ = json.Unmarshal(body, &meta)
			}
		}
	}

	// Estimate the prompt for the pre-request hold; the final charge uses
	// the usage reported upstream.
	var promptText strings.Builder
	collectText(meta.Instructions, &promptText)
	collectText(meta.Input, &promptText)
	collectText(meta.Tools, &promptText) // tool definitions are billed as input too
	messages := []globals.Message{{Role: globals.User, Content: promptText.String()}}

	check, plan, reservation := checkEnableState(db, cache, user, auth.GetTokenID(c), model, messages, meta.MaxOutputTokens)
	if check != nil {
		openAIRelayError(c, http.StatusForbidden, "insufficient_quota", check.Error())
		return
	}
	defer reservation.Release(db)
	// the reply (reasoning included) may not cost more than the balance or
	// the sub-key's quota (19.71; the balance never goes below 0)
	if reservation != nil {
		if limit := auth.AffordableOutputTokens(db, user, model, messages, reservation.Amount(), auth.GetTokenID(c)); limit > 0 &&
			(meta.MaxOutputTokens == nil || *meta.MaxOutputTokens > limit) {
			if limit < 16 {
				limit = 16 // the smallest value OpenAI accepts
			}
			if capped, err := setJSONField(body, "max_output_tokens", limit); err == nil {
				body = capped
			}
		}
	}
	// a subscription use is given back when the request ends unsettled (19.67)
	settled := false
	defer func() {
		if !settled {
			auth.RevertSubscriptionUsage(db, cache, user, model, plan)
		}
	}()

	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()

	build := func(ch *channel.Channel) (*http.Request, error) {
		upstreamModel := ch.GetModelReflect(model)
		payload := body
		if upstreamModel != model {
			var err error
			if payload, err = replaceModel(body, upstreamModel); err != nil {
				return nil, &badRequest{"invalid request body"}
			}
		}
		if suffix == "" && isOfficialOpenAI(ch.GetEndpoint()) {
			payload = addResponsesCacheKey(payload)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, upstreamResponsesURL(ch.GetEndpoint(), suffix), bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+ch.GetRandomSecret())
		if beta := c.GetHeader("OpenAI-Beta"); beta != "" {
			req.Header.Set("OpenAI-Beta", beta)
		}
		if meta.Stream {
			req.Header.Set("Accept", "text/event-stream")
		}
		return req, nil
	}
	started := time.Now()
	var result *relayResult
	committed := false
	if meta.Stream {
		result = sendWithFailover(ctx, "responses", model, channels, build)
	} else {
		// without streaming: the connection is kept open while the whole
		// answer is made and read (19.94, see waitWhole)
		committed = waitWhole(c, cancel, func() {
			result = sendWithFailover(ctx, "responses", model, channels, build)
			if result.Resp != nil {
				result.Resp.Body = readWholeBody(result.Resp.Body)
			}
		})
	}
	if result.Resp == nil {
		if !result.Canceled {
			globals.Warn(fmt.Sprintf("[responses] %s (user %s) answered %d: %s", model, username, result.Status, utils.LogSafe(result.Message, 300)))
		} else {
			lost := utils.NewBuffer(model, messages, channel.ChargeInstance.GetCharge(model))
			lost.SetTokenName(globals.ApiTokenType)
			if onDisconnect(c, db, user, "responses", lost, started) { // 19.94
				settled = true
				CollectQuota(c, user, lost, plan, nil, reservation)
			}
		}
		if committed {
			writeWholeJSON(c, true, result.Status, gin.H{"error": gin.H{"message": result.Message, "type": openAIErrorType(result.Type)}})
			return
		}
		openAIRelayError(c, result.Status, openAIErrorType(result.Type), result.Message)
		return
	}
	resp := result.Resp
	defer resp.Body.Close()

	// Upstream error (a mistake in the request, or 429 / 5xx after every
	// channel): passed on as it is.
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		globals.Warn(fmt.Sprintf("[responses] upstream returned %d for %s (user %s): %s",
			resp.StatusCode, model, username, utils.LogSafe(strings.TrimSpace(string(data)), 300)))
		contentType := resp.Header.Get("Content-Type")
		if contentType == "" {
			contentType = "application/json"
		}
		writeWhole(c, committed, resp.StatusCode, contentType, data)
		return
	}

	buffer := utils.NewBuffer(model, messages, channel.ChargeInstance.GetCharge(model))
	buffer.SetTokenName(globals.ApiTokenType)

	var relayErr error
	if meta.Stream {
		relayErr = relayResponsesStream(c, resp, buffer, cancel)
	} else {
		relayErr = relayResponsesJSON(c, resp, buffer, committed)
	}

	if c.Request.Context().Err() != nil {
		// the client hung up (Esc in Claude Code, a closed tab): billed
		// normally, and not an error of the site
		relayErr = nil
		onDisconnect(c, db, user, "responses", buffer, started) // 19.94
	}
	result.done(relayErr)
	admin.AnalyseRequest(model, buffer, relayErr)
	settled = true
	CollectQuota(c, user, buffer, plan, nil, reservation)
}

// relayResponsesJSON copies a non-streaming response and records its usage;
// committed: waitWhole already sent the status and spaces (19.94).
func relayResponsesJSON(c *gin.Context, resp *http.Response, buffer *utils.Buffer, committed bool) error {
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}

	var parsed struct {
		Id     string            `json:"id"`
		Model  string            `json:"model"`
		Usage  *responsesUsage   `json:"usage"`
		Output []json.RawMessage `json:"output"`
	}
	if json.Unmarshal(data, &parsed) == nil {
		buffer.SetUpstream(parsed.Id, parsed.Model)
		var text strings.Builder
		for _, item := range parsed.Output {
			collectText(item, &text)
		}
		writeResponsesResult(buffer, parsed.Usage, text.String())
		buffer.AddExtraUSD(float64(webSearchCalls(parsed.Output)) * webSearchUSDPerCall)
	}

	writeWhole(c, committed, http.StatusOK, "application/json", data)
	return nil
}

// relayResponsesStream copies SSE events to the client as they arrive and
// reads usage from response.completed, with keep-alive comments while the
// upstream is silent. If the client disconnects, the upstream request is
// cancelled and the output is estimated from the text received so far.
func relayResponsesStream(c *gin.Context, resp *http.Response, buffer *utils.Buffer, cancel context.CancelFunc) error {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	state := &responsesStream{}
	streamErr := copySSE(c, resp.Body, cancel, state.consume)
	buffer.SetUpstream(state.id, state.model)

	writeResponsesResult(buffer, state.usage, state.text.String())
	buffer.AddExtraUSD(float64(state.searches) * webSearchUSDPerCall)
	return streamErr
}

// writeResponsesResult feeds the response into the billing buffer. When the
// upstream never reported usage (for example the client hung up), the output
// is estimated from the text that was received.
func writeResponsesResult(buffer *utils.Buffer, usage *responsesUsage, text string) {
	if text == "" && usage == nil {
		// nothing came back: not charged (19.67)
		return
	}
	if text == "" {
		// tool calls and empty replies still cost tokens; keep the buffer
		// non-empty so the request is settled
		text = " "
	}
	buffer.Write(text)
	if usage != nil {
		buffer.WriteChunk(&globals.Chunk{Usage: usage.tokenUsage()})
	}
}
