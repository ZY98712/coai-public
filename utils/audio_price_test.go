package utils

import (
	"math"
	"testing"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-12 }

func TestAudioPrices(t *testing.T) {
	if p, ok := EmbeddingUSDPerMillion("text-embedding-3-small"); !ok || p != 0.02 {
		t.Fatalf("embedding: %v %v", p, ok)
	}
	if _, ok := TranscriptionPriceOf("gpt-4o-mini-transcribe-2025-12-15"); !ok {
		t.Fatal("dated snapshot must use the family price")
	}
	if p, ok := SpeechUSDPerMillionChars("tts-1-hd-1106"); !ok || p != 30 {
		t.Fatalf("tts-1-hd-1106: %v %v", p, ok)
	}
	if _, ok := SpeechUSDPerMillionChars("gpt-4o-mini-tts"); ok {
		t.Fatal("gpt-4o-mini-tts has no billable usage and is not offered")
	}
	if !IsWhisperModel("whisper-1") || IsWhisperModel("gpt-4o-transcribe") {
		t.Fatal("whisper check")
	}

	// whisper-1: 90 seconds at $0.006 a minute
	if usd, est, ok := TranscriptionCost("whisper-1", 90, 0, 0); !ok || est || !near(usd, 0.009) {
		t.Fatalf("whisper: %v %v %v", usd, est, ok)
	}
	// gpt-4o-mini-transcribe: 1000 input tokens at $1.25/M + 200 output at $5/M
	if usd, est, ok := TranscriptionCost("gpt-4o-mini-transcribe", 0, 1000, 200); !ok || est || !near(usd, 0.00125+0.001) {
		t.Fatalf("mini: %v", usd)
	}
	// gpt-transcribe reporting tokens: upper bound, flagged
	if _, est, ok := TranscriptionCost("gpt-transcribe", 0, 1000, 200); !ok || !est {
		t.Fatal("gpt-transcribe tokens must be flagged as estimated")
	}
	if _, _, ok := TranscriptionCost("gpt-4o-transcribe", 0, 0, 0); ok {
		t.Fatal("no usage: no cost")
	}
	// hold: 960,000 bytes = 120 s at 64 kbit/s
	if usd := TranscriptionHoldUSD("whisper-1", 960000); !near(usd, 0.012) {
		t.Fatalf("hold: %v", usd)
	}
	if got := PointsForUSD(1); got != float32(UpstreamPointsPerUSD) {
		t.Fatalf("points: %v", got)
	}
}
