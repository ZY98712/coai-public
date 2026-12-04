package utils

import "strings"

// Realtime voice calls (OpenAI Realtime API, speech to speech) are billed by
// the tokens of each answer, separately for audio, text and images, with a
// lower price for the part read from the cache. Official prices in USD per
// million tokens, https://developers.openai.com/api/docs/pricing
// ("Realtime & Audio", read 2026-11-20). The site charges them like every
// other model: USD × UpstreamPointsPerUSD.

type RealtimePrice struct {
	AudioIn, AudioCached, AudioOut float64
	TextIn, TextCached, TextOut    float64
	ImageIn, ImageCached           float64
}

var realtimePrices = map[string]RealtimePrice{
	"gpt-realtime-2.1": {
		AudioIn: 32, AudioCached: 0.40, AudioOut: 64,
		TextIn: 4, TextCached: 0.40, TextOut: 24,
		ImageIn: 5, ImageCached: 0.50,
	},
	"gpt-realtime-2.1-mini": {
		AudioIn: 10, AudioCached: 0.30, AudioOut: 20,
		TextIn: 0.60, TextCached: 0.06, TextOut: 2.40,
		ImageIn: 0.80, ImageCached: 0.08,
	},
	"gpt-realtime-mini": {
		AudioIn: 10, AudioCached: 0.30, AudioOut: 20,
		TextIn: 0.60, TextCached: 0.06, TextOut: 2.40,
		ImageIn: 0.80, ImageCached: 0.08,
	},
}

// RealtimeModels are the voice-call models the site offers, best first.
var RealtimeModels = []string{"gpt-realtime-2.1", "gpt-realtime-2.1-mini", "gpt-realtime-mini"}

func RealtimePriceOf(model string) (RealtimePrice, bool) {
	p, ok := realtimePrices[strings.ToLower(strings.TrimSpace(model))]
	return p, ok
}

func IsRealtimeModel(model string) bool {
	_, ok := RealtimePriceOf(model)
	return ok
}

// RealtimeUsage is the "usage" of a response.done event.
type RealtimeUsage struct {
	TotalTokens       int `json:"total_tokens"`
	InputTokens       int `json:"input_tokens"`
	OutputTokens      int `json:"output_tokens"`
	InputTokenDetails struct {
		AudioTokens         int `json:"audio_tokens"`
		TextTokens          int `json:"text_tokens"`
		ImageTokens         int `json:"image_tokens"`
		CachedTokens        int `json:"cached_tokens"`
		CachedTokensDetails *struct {
			AudioTokens int `json:"audio_tokens"`
			TextTokens  int `json:"text_tokens"`
			ImageTokens int `json:"image_tokens"`
		} `json:"cached_tokens_details"`
	} `json:"input_token_details"`
	OutputTokenDetails struct {
		AudioTokens int `json:"audio_tokens"`
		TextTokens  int `json:"text_tokens"`
	} `json:"output_token_details"`
}

func clampTokens(n int) float64 {
	if n < 0 {
		return 0
	}
	return float64(n)
}

// RealtimeCost is the USD cost of one answer. Cached tokens are a part of
// the input tokens. Without a per-modality breakdown of the cached part, it
// is taken from the audio first (the dearer cached price on the mini model,
// so the estimate never undercharges much); without any breakdown of the
// input, it is all counted as audio.
func RealtimeCost(model string, u RealtimeUsage) (float64, bool) {
	p, ok := RealtimePriceOf(model)
	if !ok {
		return 0, false
	}
	in := u.InputTokenDetails
	audio, text, image := in.AudioTokens, in.TextTokens, in.ImageTokens
	if audio+text+image == 0 && u.InputTokens > 0 {
		audio = u.InputTokens
	}
	var cachedAudio, cachedText, cachedImage int
	if d := in.CachedTokensDetails; d != nil {
		cachedAudio, cachedText, cachedImage = d.AudioTokens, d.TextTokens, d.ImageTokens
	} else if in.CachedTokens > 0 {
		rest := in.CachedTokens
		cachedAudio = minInt(rest, audio)
		rest -= cachedAudio
		cachedText = minInt(rest, text)
		rest -= cachedText
		cachedImage = minInt(rest, image)
	}
	out := u.OutputTokenDetails
	outAudio, outText := out.AudioTokens, out.TextTokens
	if outAudio+outText == 0 && u.OutputTokens > 0 {
		outAudio = u.OutputTokens
	}

	usd := (clampTokens(audio-cachedAudio)*p.AudioIn + clampTokens(cachedAudio)*p.AudioCached +
		clampTokens(text-cachedText)*p.TextIn + clampTokens(cachedText)*p.TextCached +
		clampTokens(image-cachedImage)*p.ImageIn + clampTokens(cachedImage)*p.ImageCached +
		clampTokens(outAudio)*p.AudioOut + clampTokens(outText)*p.TextOut) / 1e6
	return usd, true
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
