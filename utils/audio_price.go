package utils

import (
	"regexp"
	"strings"
)

// Official OpenAI prices in US dollars (pricing page, read 2026-11-19,
// standard tier) for the embedding, speech-to-text and text-to-speech
// models. They are charged at UpstreamPointsPerUSD like every other model,
// so the margin is the same.

var embeddingUSDPerMillion = map[string]float64{
	"text-embedding-3-small": 0.02,
	"text-embedding-3-large": 0.13,
	"text-embedding-ada-002": 0.10,
}

// TranscriptionPrice: the upstream reports either the audio length
// (whisper-1, diarize; billed per minute) or tokens (gpt-4o transcribe
// models; input and output per 1M tokens).
type TranscriptionPrice struct {
	PerMinute     float64
	Input, Output float64 // 0 when OpenAI publishes no token prices
}

var transcriptionPrices = map[string]TranscriptionPrice{
	"whisper-1":                 {PerMinute: 0.006},
	"gpt-4o-transcribe":         {PerMinute: 0.006, Input: 2.50, Output: 10.00},
	"gpt-4o-mini-transcribe":    {PerMinute: 0.003, Input: 1.25, Output: 5.00},
	"gpt-4o-transcribe-diarize": {PerMinute: 0.006, Input: 2.50, Output: 10.00},
	"gpt-transcribe":            {PerMinute: 0.0045},
}

// tts-1 and tts-1-hd are priced per character of input. gpt-4o-mini-tts
// is priced by audio output tokens that the speech endpoint does not
// report, so it is not offered.
var speechUSDPerMillionChars = map[string]float64{
	"tts-1":    15,
	"tts-1-hd": 30,
}

var datedSuffix = regexp.MustCompile(`-(\d{4}-\d{2}-\d{2}|\d{4})$`)

// baseModel drops a snapshot suffix (gpt-4o-mini-transcribe-2025-12-15,
// tts-1-1106).
func baseModel(model string) string {
	return datedSuffix.ReplaceAllString(strings.ToLower(strings.TrimSpace(model)), "")
}

func EmbeddingUSDPerMillion(model string) (float64, bool) {
	p, ok := embeddingUSDPerMillion[baseModel(model)]
	return p, ok
}

func TranscriptionPriceOf(model string) (TranscriptionPrice, bool) {
	p, ok := transcriptionPrices[baseModel(model)]
	return p, ok
}

func SpeechUSDPerMillionChars(model string) (float64, bool) {
	p, ok := speechUSDPerMillionChars[baseModel(model)]
	return p, ok
}

// IsWhisperModel: whisper-1 is the only model with srt, vtt and
// verbose_json transcripts.
func IsWhisperModel(model string) bool {
	return baseModel(model) == "whisper-1"
}

// TranscriptionCost turns the usage a transcription reported into dollars.
// estimated is true when OpenAI publishes no token prices for the model
// (gpt-transcribe reporting tokens): it is then charged at gpt-4o-transcribe
// token prices, an upper bound for it.
func TranscriptionCost(model string, seconds float64, inputTokens, outputTokens int) (usd float64, estimated bool, ok bool) {
	price, ok := TranscriptionPriceOf(model)
	if !ok {
		return 0, false, false
	}
	if seconds > 0 {
		return seconds / 60 * price.PerMinute, false, true
	}
	if inputTokens > 0 || outputTokens > 0 {
		in, out := price.Input, price.Output
		if in == 0 && out == 0 {
			in, out, estimated = 2.50, 10.00, true
		}
		return (float64(inputTokens)*in + float64(outputTokens)*out) / 1e6, estimated, true
	}
	return 0, false, false
}

// TranscriptionHoldUSD estimates a transcription from the file size for the
// hold before the request (as 64 kbit/s audio: 8,000 bytes a second).
func TranscriptionHoldUSD(model string, bytes int64) float64 {
	price, ok := TranscriptionPriceOf(model)
	if !ok {
		return 0
	}
	perMinute := price.PerMinute
	if perMinute == 0 {
		perMinute = 0.006
	}
	seconds := float64(bytes) / 8000
	if seconds < 10 {
		seconds = 10
	}
	return seconds / 60 * perMinute
}

// PointsForUSD converts an official price to points.
func PointsForUSD(usd float64) float32 {
	return float32(usd * UpstreamPointsPerUSD)
}
