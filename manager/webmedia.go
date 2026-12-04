package manager

import (
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

// Voice input on the website: the microphone button records in the
// browser and posts the audio here; the text goes back into the input box.
// It is charged to the user at the official price of the transcription
// model (gpt-4o-mini-transcribe: $0.003 a minute, about 0.4 points).

var webTranscribeModels = []string{"gpt-4o-mini-transcribe", "gpt-transcribe", "gpt-4o-transcribe", "whisper-1"}

const maxWebRecording = 10 << 20 // about 10 minutes of webm / opus

func webError(c *gin.Context, message string) {
	c.JSON(http.StatusOK, gin.H{"status": false, "error": message})
}

// webTranscribeModel is the first transcription model a channel serves.
func webTranscribeModel(c *gin.Context, user *auth.User) *mediaRequest {
	db := utils.GetDBFromContext(c)
	group := auth.GetGroup(db, user)
	for _, model := range webTranscribeModels {
		if globals.CheckRetiredModel(model) != nil {
			continue
		}
		if channels := channelsOfType(model, group, globals.OpenAIChannelType); len(channels) > 0 {
			return &mediaRequest{user: user, model: model, channels: channels}
		}
	}
	return nil
}

func WebTranscribeAPI(c *gin.Context) {
	user, userID := websiteUser(c)
	if userID == 0 {
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxWebRecording+1<<20)
	if err := c.Request.ParseMultipartForm(4 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			webError(c, "录音太长了，请分段说（每段最多约 10 分钟）")
		} else {
			webError(c, "录音上传失败，请再试一次")
		}
		return
	}
	form := c.Request.MultipartForm
	defer func() { _ = form.RemoveAll() }()
	files := form.File["file"]
	if len(files) == 0 || files[0].Size == 0 {
		webError(c, "没有收到录音")
		return
	}
	// only the recording goes upstream; the language hint is optional
	for key := range form.Value {
		if key != "language" {
			delete(form.Value, key)
		}
	}
	if lang := form.Value["language"]; len(lang) > 0 && (len(lang[0]) != 2 || strings.ToLower(lang[0]) != lang[0]) {
		delete(form.Value, "language")
	}

	m := webTranscribeModel(c, user)
	if m == nil {
		webError(c, "语音输入暂时不可用（没有可用的语音转文字渠道），请联系管理员")
		return
	}
	db := utils.GetDBFromContext(c)
	hold := utils.TranscriptionHoldUSD(m.model, files[0].Size)
	reservation, err := m.user.ReserveQuotaWithToken(db, utils.PointsForUSD(hold), 0)
	if err != nil {
		webError(c, fmt.Sprintf("点数不足，语音输入需要约 %.2f 点", utils.PointsForUSD(hold)))
		return
	}
	defer reservation.Release(db)

	format := "json"
	if utils.IsWhisperModel(m.model) {
		format = "verbose_json" // carries the duration for the charge
	}
	resp, err := m.send(c, "/audio/transcriptions", "", func(upstream string) ([]byte, string, error) {
		return transcriptionBody(form, upstream, format)
	})
	if err != nil {
		webError(c, "语音识别失败，请稍后再试")
		return
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK {
		globals.Warn(fmt.Sprintf("[voice] %s returned %d: %s", m.model, resp.StatusCode, utils.LogSafe(string(data), 300)))
		webError(c, "语音识别失败，请稍后再试（没有扣点）")
		return
	}
	var result transcriptionResult
	if err := json.Unmarshal(data, &result); err != nil {
		webError(c, "语音识别失败，请稍后再试（没有扣点）")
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
	usd, _, ok := utils.TranscriptionCost(m.model, seconds, in, out)
	if !ok {
		usd = hold
	}
	m.settle(c, reservation, usd, in, out, result.Text)
	c.JSON(http.StatusOK, gin.H{"status": true, "text": strings.TrimSpace(result.Text), "model": m.model, "quota": utils.PointsForUSD(usd)})
}

// Read aloud in the Claude voice call ("自然人声", chosen by the user; the
// free choice is the device's own voice and never reaches the server): one
// sentence at a time with OpenAI tts-1 at the official price per character
// ($15 per million, about 0.19 points per 100 characters) until OpenAI
// shuts it down on 2027-01-06; then with gpt-realtime-2.1-mini, billed by
// its usage (webspeech_realtime.go).

var webSpeechModels = []string{"tts-1", "tts-1-hd"}

var webSpeechVoices = map[string]bool{"alloy": true, "echo": true, "fable": true, "onyx": true, "nova": true, "shimmer": true}

const maxWebSpeechChars = 600

func webSpeechModel(c *gin.Context, user *auth.User) *mediaRequest {
	db := utils.GetDBFromContext(c)
	group := auth.GetGroup(db, user)
	for _, model := range webSpeechModels {
		if globals.CheckRetiredModel(model) != nil {
			continue
		}
		if channels := channelsOfType(model, group, globals.OpenAIChannelType); len(channels) > 0 {
			return &mediaRequest{user: user, model: model, channels: channels}
		}
	}
	return nil
}

func WebSpeechAPI(c *gin.Context) {
	user, userID := websiteUser(c)
	if userID == 0 {
		return
	}
	var form struct {
		Input  string `json:"input"`
		Voice  string `json:"voice"`
		Engine string `json:"engine"` // "realtime": an admin tries the reading used after tts-1
	}
	if err := json.NewDecoder(io.LimitReader(c.Request.Body, 64<<10)).Decode(&form); err != nil {
		webError(c, "朗读请求有误")
		return
	}
	text := strings.TrimSpace(form.Input)
	chars := utf8.RuneCountInString(text)
	if chars == 0 || chars > maxWebSpeechChars {
		webError(c, fmt.Sprintf("每次朗读 1～%d 个字", maxWebSpeechChars))
		return
	}
	voice := strings.ToLower(strings.TrimSpace(form.Voice))
	if !webSpeechVoices[voice] {
		voice = "nova"
	}
	db := utils.GetDBFromContext(c)
	var m *mediaRequest
	if !(form.Engine == "realtime" && user.IsAdmin(db)) {
		m = webSpeechModel(c, user)
	}
	if m == nil {
		// tts-1 is shut down (2027-01-06), or an admin tries what replaces it
		if channels := realtimeChannels(c, user, realtimeSpeechModel); len(channels) > 0 {
			webSpeechRealtime(c, user, channels, text, voice)
			return
		}
		webError(c, "自然人声暂时不可用（没有可用的朗读渠道），请改用免费的设备声音")
		return
	}
	price, _ := utils.SpeechUSDPerMillionChars(m.model)
	usd := float64(chars) * price / 1e6
	hold := utils.PointsForUSD(usd)
	if hold < 0.01 {
		hold = 0.01
	}
	reservation, err := m.user.ReserveQuotaWithToken(db, hold, 0)
	if err != nil {
		webError(c, "点数不足，无法使用自然人声")
		return
	}
	defer reservation.Release(db)

	body, _ := json.Marshal(map[string]interface{}{"model": m.model, "input": text, "voice": voice, "response_format": "mp3"})
	resp, err := m.send(c, "/audio/speech", "application/json", func(upstream string) ([]byte, string, error) {
		if upstream == m.model {
			return body, "", nil
		}
		out, err := replaceModel(body, upstream)
		return out, "", err
	})
	if err != nil {
		webError(c, "朗读失败，请稍后再试（没有扣点）")
		return
	}
	defer resp.Body.Close()
	audio, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK || err != nil || len(audio) == 0 {
		globals.Warn(fmt.Sprintf("[voice] %s speech returned %d: %s", m.model, resp.StatusCode, utils.LogSafe(string(audio), 200)))
		webError(c, "朗读失败，请稍后再试（没有扣点）")
		return
	}
	m.settle(c, reservation, usd, chars, 0, text)
	c.Header("X-Quota", fmt.Sprintf("%.4f", utils.PointsForUSD(usd)))
	c.Data(http.StatusOK, "audio/mpeg", audio)
}
