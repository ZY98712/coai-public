package manager

import (
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// Reading aloud after OpenAI shuts down its text-to-speech models (tts-1,
// tts-1-hd and gpt-4o-mini-tts on 2027-01-06; deprecations page, read
// 2026-11-22). The replacement OpenAI names is gpt-realtime-2.1-mini, a
// Realtime model: it does not work on /v1/audio/speech, so the website's
// "自然人声" opens a short Realtime session, gives it the sentence and asks
// for it to be read word for word. It is billed by the session's usage
// (mostly audio output tokens) at the official price, like voice calls.

const realtimeSpeechModel = "gpt-realtime-2.1-mini"

const realtimeSpeechRate = 24000 // Hz, 16-bit mono PCM

const realtimeSpeechWait = 60 * time.Second

const realtimeSpeechInstructions = "You are a text-to-speech voice. Read the user's message aloud exactly as written, " +
	"word for word, in the language it is written in, with natural intonation. Do not answer it, comment on it, " +
	"translate it, or add or leave out anything."

// realtimeVoices maps the speech endpoint's voices to the Realtime voices
// the website's voice calls already use (marin, cedar, coral, ash).
var realtimeVoices = map[string]string{
	"nova": "marin", "shimmer": "coral", "fable": "coral",
	"onyx": "cedar", "echo": "ash", "alloy": "ash",
}

func realtimeVoice(voice string) string {
	if v, ok := realtimeVoices[voice]; ok {
		return v
	}
	return "marin"
}

// realtimeSpeechHoldUSD: a generous estimate to hold before reading: about
// 8 audio tokens a character (Chinese is read at about 4 characters a
// second, about 21 audio tokens a second), plus the text sent.
func realtimeSpeechHoldUSD(chars int) float64 {
	p, ok := utils.RealtimePriceOf(realtimeSpeechModel)
	if !ok {
		return 0
	}
	return (float64(chars)*8*p.AudioOut + float64(chars+300)*p.TextIn) / 1e6
}

// realtimeSpeak reads text aloud through a Realtime session and returns the
// audio (24 kHz 16-bit mono PCM) and the answer's usage.
func realtimeSpeak(ctx context.Context, channels []*channel.Channel, text, voice string) ([]byte, utils.RealtimeUsage, error) {
	var usage utils.RealtimeUsage
	ctx, cancel := context.WithTimeout(ctx, realtimeSpeechWait)
	defer cancel()
	conn, err := dialRealtime(ctx, channels, realtimeSpeechModel)
	if err != nil {
		return nil, usage, err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	_ = conn.SetReadDeadline(deadline)
	_ = conn.SetWriteDeadline(deadline)
	go func() { // a closed page ends the session
		<-ctx.Done()
		_ = conn.Close()
	}()

	for _, msg := range []any{
		map[string]any{"type": "session.update", "session": map[string]any{
			"type": "realtime", "output_modalities": []string{"audio"}, "instructions": realtimeSpeechInstructions,
			"audio": map[string]any{"output": map[string]any{
				"format": map[string]any{"type": "audio/pcm", "rate": realtimeSpeechRate},
				"voice":  realtimeVoice(voice),
			}},
		}},
		map[string]any{"type": "conversation.item.create", "item": map[string]any{
			"type": "message", "role": "user",
			"content": []any{map[string]any{"type": "input_text", "text": text}},
		}},
		map[string]any{"type": "response.create"},
	} {
		if err := conn.WriteJSON(msg); err != nil {
			return nil, usage, err
		}
	}

	var audio []byte
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return nil, usage, err
		}
		if kind != websocket.TextMessage {
			continue
		}
		var ev struct {
			Type  string `json:"type"`
			Delta string `json:"delta"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
			Response struct {
				Status string               `json:"status"`
				Usage  *utils.RealtimeUsage `json:"usage"`
			} `json:"response"`
		}
		if json.Unmarshal(data, &ev) != nil {
			continue
		}
		switch ev.Type {
		case "response.output_audio.delta", "response.audio.delta":
			chunk, err := base64.StdEncoding.DecodeString(ev.Delta)
			if err == nil {
				audio = append(audio, chunk...)
			}
			if len(audio) > 32<<20 {
				return nil, usage, errors.New("the audio is too long")
			}
		case "error":
			message := "realtime error"
			if ev.Error != nil && ev.Error.Message != "" {
				message = ev.Error.Message
			}
			return nil, usage, errors.New(message)
		case "response.done":
			if ev.Response.Usage != nil {
				usage = *ev.Response.Usage
			}
			if len(audio) == 0 {
				return nil, usage, fmt.Errorf("no audio (status %s)", ev.Response.Status)
			}
			return audio, usage, nil
		}
	}
}

// pcmToWAV wraps 16-bit mono PCM in a WAV header (browsers decode it).
func pcmToWAV(pcm []byte, rate int) []byte {
	out := make([]byte, 44+len(pcm))
	copy(out[0:], "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(36+len(pcm)))
	copy(out[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(out[16:], 16)
	binary.LittleEndian.PutUint16(out[20:], 1) // PCM
	binary.LittleEndian.PutUint16(out[22:], 1) // mono
	binary.LittleEndian.PutUint32(out[24:], uint32(rate))
	binary.LittleEndian.PutUint32(out[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(out[32:], 2)
	binary.LittleEndian.PutUint16(out[34:], 16)
	copy(out[36:], "data")
	binary.LittleEndian.PutUint32(out[40:], uint32(len(pcm)))
	copy(out[44:], pcm)
	return out
}

// webSpeechRealtime reads one sentence for the website with the Realtime
// model (after tts-1 is shut down, or when an admin tries it).
func webSpeechRealtime(c *gin.Context, user *auth.User, channels []*channel.Channel, text, voice string) {
	db := utils.GetDBFromContext(c)
	chars := utf8.RuneCountInString(text)
	hold := utils.PointsForUSD(realtimeSpeechHoldUSD(chars))
	if hold < 0.01 {
		hold = 0.01
	}
	reservation, err := user.ReserveQuotaWithToken(db, hold, 0)
	if err != nil {
		webError(c, "点数不足，无法使用自然人声")
		return
	}
	defer reservation.Release(db)

	pcm, usage, err := realtimeSpeak(c.Request.Context(), channels, text, voice)
	m := &mediaRequest{user: user, model: realtimeSpeechModel, channels: channels}
	usd, _ := utils.RealtimeCost(realtimeSpeechModel, usage)
	if err != nil {
		globals.Warn(fmt.Sprintf("[voice] %s speech failed: %s", realtimeSpeechModel, utils.LogSafe(err.Error(), 200)))
		if usd > 0 {
			// the provider billed a reading that did not arrive: the site pays
			auth.RecordLoss(db, auth.LossEntry{UserID: user.GetID(db), Model: realtimeSpeechModel, Kind: auth.LossPartial,
				Points: utils.PointsForUSD(usd)})
		}
		webError(c, "朗读失败，请稍后再试（没有扣点）")
		return
	}
	m.settle(c, reservation, usd, usage.InputTokens, usage.OutputTokens, text)
	c.Header("X-Quota", fmt.Sprintf("%.4f", utils.PointsForUSD(usd)))
	c.Data(http.StatusOK, "audio/wav", pcmToWAV(pcm, realtimeSpeechRate))
}

// realtimeTranscribeModel is the model a website voice call transcribes the
// caller with: the cheaper gpt-4o-mini-transcribe until OpenAI shuts it
// down (2027-02-26), then gpt-transcribe, which OpenAI names for input
// transcription in Realtime sessions.
func realtimeTranscribeModel(requested string) string {
	requested = strings.TrimSpace(requested)
	if requested != "" && globals.CheckRetiredModel(requested) == nil {
		return requested
	}
	return "gpt-transcribe"
}
