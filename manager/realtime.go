package manager

import (
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/monitor"
	"chat/utils"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"golang.org/x/net/proxy"
)

// Realtime voice calls (OpenAI Realtime API, speech to speech): the model
// hears the user's voice and answers with its own, and can be interrupted.
//
//   - the website's "实时语音通话": GET /realtime, signed in with the website
//     token in the first message ({"type":"coai.auth","token":...,"model":...})
//   - the API for apps: GET /v1/realtime?model=..., an API key in the
//     Authorization header or, from browsers, in the WebSocket sub-protocol
//     "openai-insecure-api-key.<key>" (as with OpenAI)
//
// The site stays in the middle of the WebSocket: messages pass through both
// ways unchanged (except that a session cannot switch to another model),
// every answer (response.done) is charged by its usage at the official price
// (utils/realtime_price.go), and the call ends when the balance runs out.
// Billing is rolling: a hold of about a minute of talk is taken, each answer
// settles it and takes the next one.

const (
	realtimeWebMaxCall = 30 * time.Minute
	realtimeAPIMaxCall = 60 * time.Minute // OpenAI's limit for a session
	realtimeIdle       = 5 * time.Minute  // nothing from the caller
	realtimeMaxMessage = 16 << 20         // an audio chunk may be up to 15 MB
	realtimeDialWait   = 15 * time.Second
	realtimeAuthWait   = 15 * time.Second
)

// realtimeHoldUSD is about a minute of talk: 2000 audio tokens in, 1500 out.
func realtimeHoldUSD(model string) float64 {
	p, ok := utils.RealtimePriceOf(model)
	if !ok {
		return 0.2
	}
	return (2000*p.AudioIn + 1500*p.AudioOut) / 1e6
}

// realtimeDialer connects to the channel's realtime endpoint, through the
// channel's proxy when it has one.
func realtimeDialer(ch *channel.Channel) *websocket.Dialer {
	d := &websocket.Dialer{HandshakeTimeout: realtimeDialWait, ReadBufferSize: 32 << 10, WriteBufferSize: 32 << 10}
	conf := ch.GetProxy()
	switch conf.ProxyType {
	case globals.HttpProxyType, globals.HttpsProxyType:
		if u, err := url.Parse(conf.Proxy); err == nil {
			if conf.Username != "" || conf.Password != "" {
				u.User = url.UserPassword(conf.Username, conf.Password)
			}
			d.Proxy = http.ProxyURL(u)
		}
	case globals.Socks5ProxyType:
		var a *proxy.Auth
		if conf.Username != "" || conf.Password != "" {
			a = &proxy.Auth{User: conf.Username, Password: conf.Password}
		}
		if s, err := proxy.SOCKS5("tcp", conf.Proxy, a, proxy.Direct); err == nil {
			d.NetDialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				return s.Dial(network, addr)
			}
		}
	}
	return d
}

func realtimeURL(ch *channel.Channel, model string) (string, error) {
	endpoint := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(ch.GetEndpoint()), "/"), "/v1")
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("bad channel endpoint")
	}
	switch u.Scheme {
	case "http", "ws":
		u.Scheme = "ws"
	default:
		u.Scheme = "wss"
	}
	u.Path = strings.TrimSuffix(u.Path, "/") + "/v1/realtime"
	u.RawQuery = url.Values{"model": {ch.GetModelReflect(model)}}.Encode()
	return u.String(), nil
}

// dialRealtime tries the channels in order.
func dialRealtime(ctx context.Context, channels []*channel.Channel, model string) (*websocket.Conn, error) {
	var lastErr error
	for _, ch := range channels {
		target, err := realtimeURL(ch, model)
		if err != nil {
			lastErr = err
			continue
		}
		header := http.Header{"Authorization": {"Bearer " + ch.GetRandomSecret()}}
		conn, resp, err := realtimeDialer(ch).DialContext(ctx, target, header)
		if err == nil {
			conn.SetReadLimit(realtimeMaxMessage)
			// opened: counted for the alerts and the "故障中" mark (19.77)
			monitor.RecordChannel(ch.GetName(), nil)
			monitor.RecordModel(model, nil)
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err() // the caller hung up: nobody's failure
		}
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		globals.Warn(fmt.Sprintf("[realtime] channel %s cannot open %s (status %d): %s", ch.GetName(), model, status, err.Error()))
		lastErr = ch.ProcessError(fmt.Errorf("realtime status %d: %w", status, err))
		monitor.RecordChannel(ch.GetName(), lastErr)
	}
	if lastErr == nil {
		lastErr = errors.New("no channel")
	} else {
		monitor.RecordModel(model, lastErr)
	}
	return nil, lastErr
}

type realtimeCall struct {
	c        *gin.Context
	m        *mediaRequest
	web      bool
	client   *websocket.Conn
	upstream *websocket.Conn
	maxCall  time.Duration

	writeMu sync.Mutex // the client connection
	done    chan struct{}
	once    sync.Once
	reason  string

	billMu     sync.Mutex
	hold       *auth.QuotaReservation
	holdUSD    float64
	pendingUSD float64 // input transcription, charged with the next answer
	pendingIn  int
	totalUSD   float64
	answers    int
	transcribe string // the session's input transcription model
	started    time.Time
	finished   bool // the call is over: no new holds
}

func headLen(data []byte, n int) int {
	if len(data) < n {
		return len(data)
	}
	return n
}

func (r *realtimeCall) stop(reason string) {
	r.once.Do(func() {
		r.reason = reason
		close(r.done)
	})
}

func (r *realtimeCall) sendClient(messageType int, data []byte) error {
	r.writeMu.Lock()
	defer r.writeMu.Unlock()
	_ = r.client.SetWriteDeadline(time.Now().Add(20 * time.Second))
	return r.client.WriteMessage(messageType, data)
}

func (r *realtimeCall) sendJSON(v any) {
	data, err := json.Marshal(v)
	if err == nil {
		_ = r.sendClient(websocket.TextMessage, data)
	}
}

// sendError is an OpenAI-shaped error event (apps understand it).
func (r *realtimeCall) sendError(code, message string) {
	r.sendJSON(gin.H{"type": "error", "error": gin.H{"type": code, "code": code, "message": message}})
}

// sanitizeClient keeps a session on the model it was opened (and billed)
// with: session.update may not change the model or the session type.
func (r *realtimeCall) sanitizeClient(data []byte) []byte {
	var head struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(data, &head) != nil || head.Type != "session.update" {
		return data
	}
	var msg map[string]any
	if json.Unmarshal(data, &msg) != nil {
		return data
	}
	session, _ := msg["session"].(map[string]any)
	if session == nil {
		return data
	}
	delete(session, "model")
	if t, ok := session["type"]; ok && t != "realtime" {
		session["type"] = "realtime"
	}
	if r.web {
		// the website asks for gpt-4o-mini-transcribe; after OpenAI shuts
		// it down (2027-02-26) the call transcribes with gpt-transcribe
		if audio, _ := session["audio"].(map[string]any); audio != nil {
			if input, _ := audio["input"].(map[string]any); input != nil {
				if t, _ := input["transcription"].(map[string]any); t != nil {
					requested, _ := t["model"].(string)
					t["model"] = realtimeTranscribeModel(requested)
				}
			}
		}
	}
	if out, err := json.Marshal(msg); err == nil {
		return out
	}
	return data
}

// fromClient passes the caller's messages upstream.
func (r *realtimeCall) fromClient() {
	defer r.stop("caller left")
	for {
		_ = r.client.SetReadDeadline(time.Now().Add(realtimeIdle))
		kind, data, err := r.client.ReadMessage()
		if err != nil {
			return
		}
		if kind == websocket.TextMessage {
			if r.web && strings.Contains(string(data[:headLen(data, 64)]), `"coai.`) {
				continue // the website's own messages stay here
			}
			data = r.sanitizeClient(data)
		}
		if err := r.upstream.WriteMessage(kind, data); err != nil {
			return
		}
	}
}

// fromUpstream passes the model's messages to the caller and charges each
// answer.
func (r *realtimeCall) fromUpstream() {
	defer r.stop("upstream closed")
	for {
		kind, data, err := r.upstream.ReadMessage()
		if err != nil {
			return
		}
		if err := r.sendClient(kind, data); err != nil {
			return
		}
		if kind != websocket.TextMessage {
			continue
		}
		// the event type is read from the parsed message: JSON keys may come
		// in any order, so "type" is not always at the start
		var head struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(data, &head) != nil {
			continue
		}
		switch head.Type {
		case "response.done":
			if !r.chargeAnswer(data) {
				r.sendError("insufficient_quota", "点数不足，通话已结束，请充值后再打（insufficient balance, the call has ended）")
				r.stop("balance")
				return
			}
		case "conversation.item.input_audio_transcription.completed":
			r.noteTranscription(data)
		case "session.created", "session.updated":
			r.noteSession(data)
		}
	}
}

func (r *realtimeCall) noteSession(data []byte) {
	var ev struct {
		Session struct {
			Audio struct {
				Input struct {
					Transcription *struct {
						Model string `json:"model"`
					} `json:"transcription"`
				} `json:"input"`
			} `json:"audio"`
		} `json:"session"`
	}
	if json.Unmarshal(data, &ev) == nil {
		r.billMu.Lock()
		if t := ev.Session.Audio.Input.Transcription; t != nil {
			r.transcribe = t.Model
		} else {
			r.transcribe = ""
		}
		r.billMu.Unlock()
	}
}

// noteTranscription adds the transcription of what the caller said (billed
// at the transcription model's price) to the next answer's charge.
func (r *realtimeCall) noteTranscription(data []byte) {
	var ev struct {
		Usage *struct {
			Type         string  `json:"type"`
			Seconds      float64 `json:"seconds"`
			InputTokens  int     `json:"input_tokens"`
			OutputTokens int     `json:"output_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Usage == nil {
		return
	}
	r.billMu.Lock()
	defer r.billMu.Unlock()
	model := r.transcribe
	if model == "" {
		model = "gpt-4o-mini-transcribe"
	}
	usd, _, ok := utils.TranscriptionCost(model, ev.Usage.Seconds, ev.Usage.InputTokens, ev.Usage.OutputTokens)
	if !ok {
		// a transcription model without a known price: the dearest per-minute
		// rate on a guessed duration would be wrong either way; use tokens at
		// gpt-4o-transcribe's price
		usd = float64(ev.Usage.InputTokens)*6/1e6 + float64(ev.Usage.OutputTokens)*10/1e6
	}
	r.pendingUSD += usd
	r.pendingIn += ev.Usage.InputTokens
}

// chargeAnswer settles one answer and takes the hold for the next; false
// when the balance cannot cover the next one.
func (r *realtimeCall) chargeAnswer(data []byte) bool {
	var ev struct {
		Response struct {
			Status string               `json:"status"`
			Usage  *utils.RealtimeUsage `json:"usage"`
		} `json:"response"`
	}
	if json.Unmarshal(data, &ev) != nil || ev.Response.Usage == nil {
		return true // nothing to charge (cancelled before any output)
	}
	r.billMu.Lock()
	defer r.billMu.Unlock()
	usd, ok := utils.RealtimeCost(r.m.model, *ev.Response.Usage)
	if !ok {
		usd = r.holdUSD
	}
	usd += r.pendingUSD
	in := ev.Response.Usage.InputTokens + r.pendingIn
	r.pendingUSD, r.pendingIn = 0, 0
	r.answers++
	r.totalUSD += usd
	note := fmt.Sprintf("实时语音通话 · 第 %d 段回答（%s）", r.answers, r.m.model)
	r.m.settle(r.c, r.hold, usd, in, ev.Response.Usage.OutputTokens, note)
	r.hold = nil
	if r.finished {
		return false // the last answer of a call that has ended
	}

	if r.web {
		r.sendJSON(gin.H{
			"type":    "coai.usage",
			"points":  utils.PointsForUSD(usd),
			"total":   utils.PointsForUSD(r.totalUSD),
			"answers": r.answers,
			"balance": r.m.user.GetQuota(utils.GetDBFromContext(r.c)),
		})
	}
	hold, err := r.m.user.ReserveQuotaWithToken(utils.GetDBFromContext(r.c), utils.PointsForUSD(r.holdUSD), auth.GetTokenID(r.c))
	if err != nil {
		return false
	}
	r.hold = hold
	return true
}

// finish settles what is left (a transcription without an answer) or gives
// the hold back.
func (r *realtimeCall) finish() {
	r.billMu.Lock()
	defer r.billMu.Unlock()
	r.finished = true
	if r.pendingUSD > 0 {
		r.totalUSD += r.pendingUSD
		r.m.settle(r.c, r.hold, r.pendingUSD, r.pendingIn, 0, "实时语音通话 · 语音转写")
		r.hold = nil
	}
	if r.hold != nil {
		r.hold.Release(utils.GetDBFromContext(r.c))
		r.hold = nil
	}
	globals.Info(fmt.Sprintf("[realtime] user %s, %s, %s, %d answers, %.2f points (%s)",
		r.m.user.Username, r.m.model, time.Since(r.started).Round(time.Second), r.answers, utils.PointsForUSD(r.totalUSD), r.reason))
}

// run relays until either side leaves, the call is too long or the balance
// runs out.
func (r *realtimeCall) run() {
	r.done = make(chan struct{})
	r.started = time.Now()
	go r.fromClient()
	go r.fromUpstream()
	timer := time.NewTimer(r.maxCall)
	defer timer.Stop()
	select {
	case <-r.done:
	case <-timer.C:
		r.sendError("session_expired", fmt.Sprintf("通话已到 %d 分钟上限，请重新开始（the call reached its time limit）", int(r.maxCall.Minutes())))
		r.stop("time limit")
	}
	r.writeMu.Lock()
	_ = r.client.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	r.writeMu.Unlock()
	_ = r.upstream.Close()
	_ = r.client.Close()
	r.finish()
}

// realtimeChannels finds the OpenAI channels that serve a voice-call model.
func realtimeChannels(c *gin.Context, user *auth.User, model string) []*channel.Channel {
	if !utils.IsRealtimeModel(model) || globals.CheckRetiredModel(model) != nil {
		return nil
	}
	return channelsOfType(model, auth.GetGroup(utils.GetDBFromContext(c), user), globals.OpenAIChannelType)
}

var realtimeUpgrader = websocket.Upgrader{
	CheckOrigin:     func(r *http.Request) bool { return true },
	Subprotocols:    []string{"realtime"},
	ReadBufferSize:  32 << 10,
	WriteBufferSize: 32 << 10,
}

// RealtimeRelayAPI is /v1/realtime for apps (an API key).
func RealtimeRelayAPI(c *gin.Context) {
	model := strings.TrimSpace(c.Query("model"))
	if model == "" {
		model = utils.RealtimeModels[0]
	}
	m, ok := startMediaRequest(c, model, "realtime voice", "实时语音", utils.IsRealtimeModel, strings.Join(utils.RealtimeModels, ", "))
	if !ok {
		return
	}
	holdUSD := realtimeHoldUSD(model)
	hold, ok := m.hold(c, holdUSD)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), realtimeDialWait)
	upstream, err := dialRealtime(ctx, m.channels, model)
	cancel()
	if err != nil {
		hold.Release(utils.GetDBFromContext(c))
		openAIRelayError(c, http.StatusBadGateway, "upstream_error", "实时语音暂时连不上，请稍后再试（the realtime service is unavailable, no charge）")
		return
	}
	client, err := realtimeUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		hold.Release(utils.GetDBFromContext(c))
		_ = upstream.Close()
		return
	}
	client.SetReadLimit(realtimeMaxMessage)
	// c.Copy(): an answer finished after run() returned is still charged
	// through it, when gin may have reused c for another request (19.71)
	call := &realtimeCall{c: c.Copy(), m: m, client: client, upstream: upstream, hold: hold, holdUSD: holdUSD, maxCall: realtimeAPIMaxCall}
	call.run()
}

type realtimeAuthForm struct {
	Type  string `json:"type"`
	Token string `json:"token"`
	Model string `json:"model"`
}

// RealtimeWebAPI is /realtime for the website's voice calls.
func RealtimeWebAPI(c *gin.Context) {
	client, err := realtimeUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer client.Close()
	client.SetReadLimit(realtimeMaxMessage)
	fail := func(code, message string) {
		data, _ := json.Marshal(gin.H{"type": "error", "error": gin.H{"type": code, "code": code, "message": message}})
		_ = client.WriteMessage(websocket.TextMessage, data)
		_ = client.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	}

	_ = client.SetReadDeadline(time.Now().Add(realtimeAuthWait))
	var form realtimeAuthForm
	if _, data, err := client.ReadMessage(); err != nil || json.Unmarshal(data, &form) != nil || form.Type != "coai.auth" {
		fail("invalid_request_error", "连接异常，请重新打开通话")
		return
	}
	user := ParseAuth(c, form.Token)
	if user == nil {
		fail("authentication_error", "请先登录")
		return
	}
	model := strings.TrimSpace(form.Model)
	channels := realtimeChannels(c, user, model)
	if len(channels) == 0 {
		fail("model_not_available", "实时语音通话暂未开通（管理员需要在 OpenAI 渠道里加上 "+model+"）")
		return
	}
	m := &mediaRequest{user: user, model: model, channels: channels}
	holdUSD := realtimeHoldUSD(model)
	db := utils.GetDBFromContext(c)
	hold, err := user.ReserveQuotaWithToken(db, utils.PointsForUSD(holdUSD), 0)
	if err != nil {
		fail("insufficient_quota", fmt.Sprintf("点数不足：开始通话需要至少约 %.1f 点（约一分钟的费用），请先充值", utils.PointsForUSD(holdUSD)))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), realtimeDialWait)
	upstream, err := dialRealtime(ctx, channels, model)
	cancel()
	if err != nil {
		hold.Release(db)
		fail("upstream_error", "实时语音暂时连不上，请稍后再试（没有扣点）")
		return
	}
	data, _ := json.Marshal(gin.H{"type": "coai.ready", "model": model, "balance": user.GetQuota(db), "hold": utils.PointsForUSD(holdUSD)})
	if err := client.WriteMessage(websocket.TextMessage, data); err != nil {
		hold.Release(db)
		_ = upstream.Close()
		return
	}
	call := &realtimeCall{c: c.Copy(), m: m, web: true, client: client, upstream: upstream, hold: hold, holdUSD: holdUSD, maxCall: realtimeWebMaxCall}
	call.run()
}

// RealtimeModelsAPI lists the voice-call models the signed-in user can use,
// with an estimate of the cost of a minute of talk.
func RealtimeModelsAPI(c *gin.Context) {
	user := auth.GetUserByCtx(c)
	type item struct {
		ID        string  `json:"id"`
		Available bool    `json:"available"`
		PerMinute float32 `json:"per_minute"` // points, a typical minute
	}
	var list []item
	for _, model := range utils.RealtimeModels {
		available := user != nil && len(realtimeChannels(c, user, model)) > 0
		list = append(list, item{ID: model, Available: available, PerMinute: utils.PointsForUSD(realtimeMinuteUSD(model))})
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": list})
}

// realtimeMinuteUSD is a typical minute of a call: about 30 seconds of each
// side talking (OpenAI counts about 10 audio tokens a second for the caller
// and 20 for the model), with the earlier talk read again from the cache.
func realtimeMinuteUSD(model string) float64 {
	p, ok := utils.RealtimePriceOf(model)
	if !ok {
		return 0
	}
	return (300*p.AudioIn + 1500*p.AudioCached + 600*p.AudioOut + 400*p.TextIn) / 1e6
}

// VoiceCheckAPI (admin): which voice features have a channel. The admin
// pages warn when voice input has none (it once lost its model when a
// channel's model list was replaced) and say how to turn on voice calls.
func VoiceCheckAPI(c *gin.Context) {
	user := auth.GetUserByCtx(c)
	transcribe := ""
	if user != nil {
		group := auth.GetGroup(utils.GetDBFromContext(c), user)
		for _, model := range webTranscribeModels {
			if len(channelsOfType(model, group, globals.OpenAIChannelType)) > 0 {
				transcribe = model
				break
			}
		}
	}
	realtime := []string{}
	for _, model := range utils.RealtimeModels {
		if user != nil && len(realtimeChannels(c, user, model)) > 0 {
			realtime = append(realtime, model)
		}
	}
	// what OpenAI's shutdowns need (19.75): gpt-transcribe for voice input
	// after 2027-02-26, gpt-realtime-2.1-mini for the natural voice after
	// 2027-01-06
	transcribeNext, speechNext := false, false
	if user != nil {
		group := auth.GetGroup(utils.GetDBFromContext(c), user)
		transcribeNext = len(channelsOfType("gpt-transcribe", group, globals.OpenAIChannelType)) > 0
		speechNext = len(realtimeChannels(c, user, realtimeSpeechModel)) > 0
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "transcribe": transcribe, "realtime": realtime,
		"transcribe_next": transcribeNext, "speech_next": speechNext})
}
