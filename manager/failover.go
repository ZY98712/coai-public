package manager

import (
	"bytes"
	"chat/channel"
	"chat/globals"
	"chat/monitor"
	"chat/utils"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// One rule for trying the channels of the relays that call the upstream
// themselves: /v1/messages, /v1/responses, /v1/embeddings,
// /v1/audio/speech, /v1/audio/transcriptions and the website's voice
// buttons (19.77). Each used to have its own list of statuses that moved to
// the next channel (429 and 5xx, plus 401 on one, 404 on another), so a
// backup line refusing the model (403) or not having it in its region (404)
// ended the request with that line's error — hiding the real cause (the
// first channel overloaded) and leaving the other lines untried. Every try
// is also recorded for the owner's alerts and the "故障中" mark, which used
// to count website chat only.

// switchStatus tells whether an upstream answer moves to the next channel.
//
//   - 408, 429, 5xx (529 overloaded included): the channel is busy or broken
//   - 401 its key, 402 its account's balance, 403 no access to the model or
//     the server's region, 404 the model or endpoint is not offered there:
//     the channel itself is refused, another one may serve the request
//
// Anything else (400, 413, 422 ...) is a mistake in the request, which every
// channel would refuse: it is passed on to the client at once.
func switchStatus(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooManyRequests,
		http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusNotFound:
		return true
	}
	return status >= 500
}

// busyStatus: the channel is busy or broken (clients retry these), as
// opposed to refused.
func busyStatus(status int) bool {
	return status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500
}

// skipChannel: build leaves this channel out without trying it (a backup
// line that lacks something the request uses).
type skipChannel struct{ why string }

func (s *skipChannel) Error() string { return s.why + " is not offered on this line" }

// badRequest: build found the request itself unusable; the client gets 400.
type badRequest struct{ message string }

func (b *badRequest) Error() string { return b.message }

// relayResult is the outcome of trying the channels.
type relayResult struct {
	model   string
	Channel *channel.Channel // the channel that answered (Resp is its answer)
	// Resp: 200 to relay, a mistake in the request (4xx) to pass on as is,
	// or, when every channel failed, the first busy answer (429 / 5xx) so
	// clients retry as they would against the provider
	Resp *http.Response
	// when Resp is nil: the error to answer with
	Status  int
	Type    string // anthropic / openai error type
	Message string
	// the client went away: nothing to answer
	Canceled bool
	recorded bool
}

// ok: Resp is a 200 answer to relay.
func (r *relayResult) ok() bool { return r.Resp != nil && r.Resp.StatusCode == http.StatusOK }

// done records how the relayed answer ended: nil when it arrived whole.
// The client hanging up is nobody's failure and is not recorded.
func (r *relayResult) done(err error) {
	if r == nil || r.recorded || r.Channel == nil || !r.ok() {
		return
	}
	r.recorded = true
	if err != nil && errorsIsCanceled(err) {
		return
	}
	monitor.RecordChannel(r.Channel.GetName(), err)
	monitor.RecordModel(r.model, err)
}

// sendWithFailover tries the channels in order until one answers. build
// makes the request for a channel (a *skipChannel leaves it out, a
// *badRequest ends with 400). tag names the endpoint in the log.
func sendWithFailover(ctx context.Context, tag, model string, channels []*channel.Channel,
	build func(ch *channel.Channel) (*http.Request, error)) *relayResult {
	res := &relayResult{model: model}
	var busy *http.Response // the first busy answer, passed on when all fail
	var busyErr, lastErr error
	tried, refused, notFound := 0, 0, 0
	var skipped []string

	for _, ch := range channels {
		if ctx.Err() != nil {
			break
		}
		req, err := build(ch)
		if err != nil {
			var skip *skipChannel
			var bad *badRequest
			switch {
			case errors.As(err, &skip):
				globals.Info(fmt.Sprintf("[%s] channel %s skipped: %s", tag, ch.GetName(), err.Error()))
				skipped = append(skipped, skip.why)
			case errors.As(err, &bad):
				res.Status, res.Type, res.Message = http.StatusBadRequest, "invalid_request_error", bad.message
				return res
			default:
				// the channel could not even be set up (a cloud sign-in failed)
				tried++
				lastErr = ch.ProcessError(err) // no channel address or key for the client (19.67)
				monitor.RecordChannel(ch.GetName(), lastErr)
				globals.Warn(fmt.Sprintf("[%s] channel %s: %s", tag, ch.GetName(), utils.LogSafe(lastErr.Error(), 300)))
			}
			continue
		}
		tried++
		r, err := utils.NewHTTPClient(ch.GetProxy()).Do(req)
		if err != nil {
			if ctx.Err() != nil || errorsIsCanceled(err) {
				break // the client went away: no point trying the other channels (19.67)
			}
			lastErr = ch.ProcessError(err)
			monitor.RecordChannel(ch.GetName(), lastErr)
			globals.Warn(fmt.Sprintf("[%s] channel %s request error: %s", tag, ch.GetName(), utils.LogSafe(lastErr.Error(), 300)))
			continue
		}
		if r.StatusCode == http.StatusOK || !switchStatus(r.StatusCode) {
			// an answer, or the request's own mistake (recorded nowhere:
			// not the provider's fault)
			res.Channel, res.Resp = ch, r
			return res
		}

		data, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		_ = r.Body.Close()
		text := ch.ProcessError(errors.New(strings.TrimSpace(string(data)))).Error()
		lastErr = fmt.Errorf("upstream status %d: %s", r.StatusCode, text)
		monitor.RecordChannel(ch.GetName(), lastErr)
		globals.Warn(fmt.Sprintf("[%s] channel %s returned %d for %s, trying the next channel: %s",
			tag, ch.GetName(), r.StatusCode, model, utils.LogSafe(text, 300)))
		if busyStatus(r.StatusCode) {
			if busy == nil {
				busy = &http.Response{StatusCode: r.StatusCode, Header: r.Header, Body: io.NopCloser(strings.NewReader(text))}
				busyErr = lastErr
			}
		} else {
			refused++
			if r.StatusCode == http.StatusNotFound {
				notFound++
			}
		}
	}

	if ctx.Err() != nil {
		res.Canceled = true
		res.Status, res.Type, res.Message = 499, "api_error", "client closed request"
		return res
	}
	if tried == 0 && len(skipped) > 0 {
		res.Status, res.Type = http.StatusBadRequest, "invalid_request_error"
		res.Message = fmt.Sprintf("%s is not offered by the channels serving %s (这个请求用到的功能，提供 %s 的渠道都不支持)",
			strings.Join(unique(skipped), ", "), model, model)
		return res
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no channel answered for model %s", model)
	}
	if busyErr != nil {
		monitor.RecordModel(model, busyErr) // the real cause, not a backup line's refusal
	} else {
		monitor.RecordModel(model, lastErr)
	}
	globals.Info(fmt.Sprintf("[%s] every channel failed for %s", tag, model))

	switch {
	case busy != nil:
		res.Resp = busy
	case refused > 0 && notFound == refused:
		res.Status, res.Type = http.StatusNotFound, "not_found_error"
		res.Message = fmt.Sprintf("model %s is not offered by any channel of this site right now; please contact the site administrator "+
			"(本站暂时没有渠道能提供模型 %s，请联系管理员)", model, model)
	case refused > 0:
		// every channel's own key or account was refused: the site's
		// problem — a 401/403 would tell the client its API key is wrong
		res.Status, res.Type = http.StatusBadGateway, "api_error"
		res.Message = "上游渠道认证失败，这不是你的 API Key 的问题，请联系管理员（upstream channel authentication failed）"
	default:
		res.Status, res.Type, res.Message = http.StatusBadGateway, "api_error", lastErr.Error()
	}
	return res
}

func unique(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// openAIErrorType: OpenAI names a missing model invalid_request_error.
func openAIErrorType(t string) string {
	if t == "not_found_error" {
		return "invalid_request_error"
	}
	return t
}

// openAIErrorResponse makes an OpenAI-shaped error answer for the media
// endpoints, which pass non-200 answers on as they are.
func openAIErrorResponse(status int, errType, message string) *http.Response {
	body := utils.Marshal(map[string]any{
		"error": map[string]any{"message": message, "type": openAIErrorType(errType), "code": nil, "param": nil},
	})
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(bytes.NewReader([]byte(body))),
	}
}
