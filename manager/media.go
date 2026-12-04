package manager

import (
	"bytes"
	"chat/admin"
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

// Embeddings (knowledge bases in Cherry Studio, AnythingLLM, Dify, Open
// WebUI ...), speech to text (microphone buttons) and text to speech
// ("read aloud"), relayed to the OpenAI channels and charged at the
// official price (utils/audio_price.go) times the site's rate. Each request
// holds an estimate first and settles the real cost after.

const (
	maxEmbeddingBody = 16 << 20
	maxAudioUpload   = 25 << 20 // OpenAI's limit
)

// mediaRequest is what the three endpoints check before calling upstream.
type mediaRequest struct {
	user     *auth.User
	model    string
	channels []*channel.Channel
}

// startMediaRequest checks the key, the model and that an OpenAI channel
// serves it; it writes the error and returns false otherwise.
func startMediaRequest(c *gin.Context, model, kind, kindCN string, supported func(string) bool, offered string) (*mediaRequest, bool) {
	if globals.CloseRelay {
		openAIRelayError(c, http.StatusForbidden, "access_denied_error", "relay api is disabled")
		return nil, false
	}
	username := utils.GetUserFromContext(c)
	if username == "" || utils.GetAgentFromContext(c) != "api" {
		openAIRelayError(c, http.StatusUnauthorized, "invalid_request_error", "invalid api key")
		return nil, false
	}
	model = strings.TrimSpace(model)
	if model == "" {
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", "model is required")
		return nil, false
	}
	if err := auth.CheckTokenModel(c, model); err != nil {
		openAIRelayError(c, http.StatusForbidden, "permission_error", err.Error())
		return nil, false
	}
	if err := globals.CheckRetiredModel(model); err != nil {
		openAIRelayError(c, http.StatusNotFound, "invalid_request_error", err.Error())
		return nil, false
	}
	if !supported(model) {
		openAIRelayError(c, http.StatusNotFound, "invalid_request_error",
			fmt.Sprintf("model %s is not available for %s on this site; use %s (本站%s不支持模型 %s，请改用 %s)", model, kind, offered, kindCN, model, offered))
		return nil, false
	}
	db := utils.GetDBFromContext(c)
	user := &auth.User{Username: username}
	channels := channelsOfType(model, auth.GetGroup(db, user), globals.OpenAIChannelType)
	if len(channels) == 0 {
		openAIRelayError(c, http.StatusNotFound, "invalid_request_error",
			fmt.Sprintf("no channel serves %s (暂时没有可用的渠道提供模型 %s，请联系管理员)", model, model))
		return nil, false
	}
	return &mediaRequest{user: user, model: model, channels: channels}, true
}

// hold reserves the estimated cost; it writes 403 and returns nil when the
// balance is too low.
func (m *mediaRequest) hold(c *gin.Context, usd float64) (*auth.QuotaReservation, bool) {
	points := utils.PointsForUSD(usd)
	if points < 0.01 {
		points = 0.01
	}
	reservation, err := m.user.ReserveQuotaWithToken(utils.GetDBFromContext(c), points, auth.GetTokenID(c))
	if err != nil {
		openAIRelayError(c, http.StatusForbidden, "insufficient_quota",
			fmt.Sprintf("点数不足（需要约 %.2f 点）: %s", points, err.Error()))
		return nil, false
	}
	return reservation, true
}

// settle charges the real cost and records the request.
func (m *mediaRequest) settle(c *gin.Context, reservation *auth.QuotaReservation, usd float64, inputTokens, outputTokens int, note string) {
	if strings.TrimSpace(note) == "" {
		note = " " // an empty buffer (a silent recording) would not be charged
	}
	buffer := utils.NewBuffer(m.model, []globals.Message{{Role: globals.User, Content: note}}, channel.ChargeInstance.GetCharge(m.model))
	buffer.SetTokenName(globals.ApiTokenType)
	buffer.Write(note)
	if usd <= 0 {
		usd = 1e-9 // a zero cost would release the hold without a record
	}
	usage := &globals.TokenUsage{InputTokens: &inputTokens, OutputTokens: &outputTokens}
	buffer.WriteChunk(&globals.Chunk{Usage: usage, Cost: &usd})
	admin.AnalyseRequest(m.model, buffer, nil)
	CollectQuota(c, m.user, buffer, false, nil, reservation)
}

// send posts to the OpenAI channels in order, moving to the next one by the
// relays' common rule (failover.go). body builds the payload for the
// channel's model name. A non-200 answer is a mistake in the request or,
// when every channel failed, the error to pass on.
func (m *mediaRequest) send(c *gin.Context, path, contentType string, body func(upstreamModel string) ([]byte, string, error)) (*http.Response, error) {
	ctx := c.Request.Context()
	result := sendWithFailover(ctx, "media", m.model, m.channels, func(ch *channel.Channel) (*http.Request, error) {
		payload, ct, err := body(ch.GetModelReflect(m.model))
		if err != nil {
			return nil, &badRequest{err.Error()}
		}
		if ct == "" {
			ct = contentType
		}
		endpoint := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(ch.GetEndpoint()), "/"), "/v1")
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/v1"+path, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", ct)
		req.Header.Set("Authorization", "Bearer "+ch.GetRandomSecret())
		return req, nil
	})
	if result.Canceled {
		return nil, context.Canceled
	}
	if result.Resp == nil {
		return openAIErrorResponse(result.Status, result.Type, result.Message), nil
	}
	if result.ok() {
		result.done(nil) // the media answers are whole once accepted
	}
	return result.Resp, nil
}

func errorsIsCanceled(err error) bool {
	return err == context.Canceled || strings.Contains(err.Error(), "context canceled")
}

// passUpstreamError copies a non-200 upstream answer to the client.
func passUpstreamError(c *gin.Context, resp *http.Response) {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/json"
	}
	globals.Warn(fmt.Sprintf("[media] upstream returned %d: %s", resp.StatusCode, utils.LogSafe(string(data), 300)))
	c.Data(resp.StatusCode, ct, data)
}

// ---- /v1/embeddings ----

func EmbeddingsRelayAPI(c *gin.Context) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxEmbeddingBody+1))
	if err != nil || len(body) > maxEmbeddingBody {
		openAIRelayError(c, http.StatusRequestEntityTooLarge, "invalid_request_error", "request body is too large or unreadable")
		return
	}
	var form struct {
		Model string      `json:"model"`
		Input interface{} `json:"input"`
	}
	if err := json.Unmarshal(body, &form); err != nil {
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", "invalid request body")
		return
	}
	m, ok := startMediaRequest(c, form.Model, "embeddings", "知识库向量（Embedding）", func(model string) bool {
		_, ok := utils.EmbeddingUSDPerMillion(model)
		return ok
	}, "text-embedding-3-small / text-embedding-3-large")
	if !ok {
		return
	}
	price, _ := utils.EmbeddingUSDPerMillion(m.model)
	estimate := estimateEmbeddingTokens(form.Input)
	reservation, ok := m.hold(c, float64(estimate)*price/1e6)
	if !ok {
		return
	}
	defer reservation.Release(utils.GetDBFromContext(c))

	resp, err := m.send(c, "/embeddings", "application/json", func(upstream string) ([]byte, string, error) {
		if upstream == m.model {
			return body, "", nil
		}
		out, err := replaceModel(body, upstream)
		return out, "", err
	})
	if err != nil {
		openAIRelayError(c, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		passUpstreamError(c, resp)
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		openAIRelayError(c, http.StatusBadGateway, "api_error", "cannot read upstream response")
		return
	}
	var result struct {
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
			TotalTokens  int `json:"total_tokens"`
		} `json:"usage"`
	}
	_ = json.Unmarshal(data, &result)
	tokens := result.Usage.PromptTokens
	if tokens == 0 {
		tokens = result.Usage.TotalTokens
	}
	if tokens == 0 {
		tokens = estimate // no usage reported: charge the estimate
	}
	m.settle(c, reservation, float64(tokens)*price/1e6, tokens, 0, "embeddings")
	c.Data(http.StatusOK, "application/json", data)
}

// estimateEmbeddingTokens is generous: about 3 bytes per token for text
// (Chinese is about one character, 3 bytes, per token), or the token ids.
func estimateEmbeddingTokens(input interface{}) int {
	switch v := input.(type) {
	case string:
		return len(v)/3 + 1
	case []interface{}:
		total := 0
		for _, item := range v {
			switch x := item.(type) {
			case string:
				total += len(x)/3 + 1
			case float64:
				total++
			case []interface{}:
				total += len(x)
			}
		}
		return total
	}
	return 1
}

// ---- /v1/audio/transcriptions ----

func TranscriptionsRelayAPI(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxAudioUpload+1<<20)
	if err := c.Request.ParseMultipartForm(8 << 20); err != nil {
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", "expected multipart/form-data with a file of at most 25 MB: "+err.Error())
		return
	}
	form := c.Request.MultipartForm
	defer func() { _ = form.RemoveAll() }()
	value := func(key string) string {
		if v := form.Value[key]; len(v) > 0 {
			return strings.TrimSpace(v[0])
		}
		return ""
	}
	files := form.File["file"]
	if len(files) == 0 {
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", "file is required")
		return
	}
	file := files[0]

	m, ok := startMediaRequest(c, value("model"), "speech to text", "语音转文字", func(model string) bool {
		_, ok := utils.TranscriptionPriceOf(model)
		return ok
	}, "gpt-4o-mini-transcribe / gpt-4o-transcribe / gpt-transcribe / whisper-1")
	if !ok {
		return
	}
	if value("stream") == "true" {
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", "streaming transcription is not supported here; send stream=false")
		return
	}

	requested := value("response_format")
	if requested == "" {
		requested = "json"
	}
	upstreamFormat := "json"
	whisper := utils.IsWhisperModel(m.model)
	switch {
	case whisper:
		// verbose_json carries the duration (for the charge) and the
		// segments (for srt / vtt)
		upstreamFormat = "verbose_json"
	case requested == "diarized_json":
		upstreamFormat = "diarized_json"
	case requested != "json" && requested != "text":
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error",
			fmt.Sprintf("response_format %s is only available with whisper-1; %s returns json or text", requested, m.model))
		return
	}
	switch requested {
	case "json", "text", "srt", "vtt", "verbose_json", "diarized_json":
	default:
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", "unknown response_format "+requested)
		return
	}

	reservation, ok := m.hold(c, utils.TranscriptionHoldUSD(m.model, file.Size))
	if !ok {
		return
	}
	defer reservation.Release(utils.GetDBFromContext(c))

	resp, err := m.send(c, "/audio/transcriptions", "", func(upstream string) ([]byte, string, error) {
		return transcriptionBody(form, upstream, upstreamFormat)
	})
	if err != nil {
		openAIRelayError(c, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		passUpstreamError(c, resp)
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		openAIRelayError(c, http.StatusBadGateway, "api_error", "cannot read upstream response")
		return
	}

	var result transcriptionResult
	if err := json.Unmarshal(data, &result); err != nil {
		openAIRelayError(c, http.StatusBadGateway, "api_error", "unexpected upstream response")
		return
	}
	seconds := result.Duration
	in, out := 0, 0
	if result.Usage != nil {
		switch result.Usage.Type {
		case "duration":
			seconds = result.Usage.Seconds
		case "tokens":
			in, out = result.Usage.InputTokens, result.Usage.OutputTokens
		}
	}
	usd, estimated, ok := utils.TranscriptionCost(m.model, seconds, in, out)
	if !ok {
		usd = utils.TranscriptionHoldUSD(m.model, file.Size) // no usage reported: charge the estimate
		globals.Warn(fmt.Sprintf("[media] %s reported no usage; charged the estimate from the file size", m.model))
	} else if estimated {
		globals.Warn(fmt.Sprintf("[media] %s reported tokens without published token prices; charged at gpt-4o-transcribe token prices", m.model))
	}
	m.settle(c, reservation, usd, in, out, result.Text)

	switch requested {
	case "text":
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(result.Text+"\n"))
	case "srt":
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(subtitles(result.Segments, result.Text, false)))
	case "vtt":
		c.Data(http.StatusOK, "text/vtt; charset=utf-8", []byte(subtitles(result.Segments, result.Text, true)))
	case "json":
		if whisper {
			reply := gin.H{"text": result.Text}
			if seconds > 0 {
				reply["usage"] = gin.H{"type": "duration", "seconds": seconds}
			}
			c.JSON(http.StatusOK, reply)
			return
		}
		c.Data(http.StatusOK, "application/json", data)
	default: // verbose_json, diarized_json
		c.Data(http.StatusOK, "application/json", data)
	}
}

type transcriptionResult struct {
	Text     string  `json:"text"`
	Duration float64 `json:"duration"`
	Segments []struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
	} `json:"segments"`
	Usage *struct {
		Type         string  `json:"type"`
		Seconds      float64 `json:"seconds"`
		InputTokens  int     `json:"input_tokens"`
		OutputTokens int     `json:"output_tokens"`
	} `json:"usage"`
}

// transcriptionBody rebuilds the form for the upstream: the same fields and
// file, the channel's model name, the upstream response format, no stream.
func transcriptionBody(form *multipart.Form, model, format string) ([]byte, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for key, values := range form.Value {
		switch key {
		case "model", "response_format", "stream":
			continue
		}
		for _, v := range values {
			if err := w.WriteField(key, v); err != nil {
				return nil, "", err
			}
		}
	}
	_ = w.WriteField("model", model)
	_ = w.WriteField("response_format", format)
	for _, fh := range form.File["file"][:1] {
		src, err := fh.Open()
		if err != nil {
			return nil, "", err
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, fh.Filename))
		ct := fh.Header.Get("Content-Type")
		if ct == "" {
			ct = "application/octet-stream"
		}
		header.Set("Content-Type", ct)
		part, err := w.CreatePart(header)
		if err == nil {
			_, err = io.Copy(part, src)
		}
		_ = src.Close()
		if err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

// subtitles writes SRT or WebVTT from whisper's segments.
func subtitles(segments []struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}, text string, vtt bool) string {
	stamp := func(s float64) string {
		ms := int64(s*1000 + 0.5)
		h, m, sec, rest := ms/3600000, ms/60000%60, ms/1000%60, ms%1000
		sep := ","
		if vtt {
			sep = "."
		}
		return fmt.Sprintf("%02d:%02d:%02d%s%03d", h, m, sec, sep, rest)
	}
	var b strings.Builder
	if vtt {
		b.WriteString("WEBVTT\n\n")
	}
	if len(segments) == 0 && text != "" {
		segments = append(segments, struct {
			Start float64 `json:"start"`
			End   float64 `json:"end"`
			Text  string  `json:"text"`
		}{0, 0, text})
	}
	for i, s := range segments {
		if !vtt {
			fmt.Fprintf(&b, "%d\n", i+1)
		}
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", stamp(s.Start), stamp(s.End), strings.TrimSpace(s.Text))
	}
	return b.String()
}

// ---- /v1/audio/speech ----

func SpeechRelayAPI(c *gin.Context) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1<<20))
	if err != nil {
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", "cannot read request body")
		return
	}
	var form struct {
		Model string `json:"model"`
		Input string `json:"input"`
	}
	if err := json.Unmarshal(body, &form); err != nil {
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", "invalid request body")
		return
	}
	m, ok := startMediaRequest(c, form.Model, "text to speech", "朗读（文字转语音）", func(model string) bool {
		_, ok := utils.SpeechUSDPerMillionChars(model)
		return ok
	}, "tts-1 / tts-1-hd")
	if !ok {
		return
	}
	chars := utf8.RuneCountInString(form.Input)
	if chars == 0 || chars > 4096 {
		openAIRelayError(c, http.StatusBadRequest, "invalid_request_error", "input must be 1 to 4096 characters")
		return
	}
	price, _ := utils.SpeechUSDPerMillionChars(m.model)
	usd := float64(chars) * price / 1e6
	reservation, ok := m.hold(c, usd)
	if !ok {
		return
	}
	defer reservation.Release(utils.GetDBFromContext(c))

	resp, err := m.send(c, "/audio/speech", "application/json", func(upstream string) ([]byte, string, error) {
		if upstream == m.model {
			return body, "", nil
		}
		out, err := replaceModel(body, upstream)
		return out, "", err
	})
	if err != nil {
		openAIRelayError(c, http.StatusBadGateway, "api_error", err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		passUpstreamError(c, resp)
		return
	}

	// OpenAI charges by the characters once it accepted the request.
	m.settle(c, reservation, usd, chars, 0, form.Input)

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "audio/mpeg"
	}
	c.Header("Content-Type", ct)
	c.Status(http.StatusOK)
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := c.Writer.Write(buf[:n]); werr != nil {
				return
			}
			c.Writer.Flush()
		}
		if err != nil {
			return
		}
	}
}
