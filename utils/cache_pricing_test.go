package utils

import (
	"chat/globals"
	"math"
	"testing"
)

func ip(v int) *int { return &v }

func TestBilledInputTokens(t *testing.T) {
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-3 }

	// Models without an official cache ratio, and requests without a cache
	// breakdown, are unchanged; listed OpenAI models get their cache ratio.
	if BilledInputTokens("llama-4", globals.TokenUsage{CacheReadTokens: ip(900)}, 1000) != 1000 {
		t.Fatal("models without a recorded cache ratio keep the total")
	}
	if got := BilledInputTokens("grok-4.7", globals.TokenUsage{CacheReadTokens: ip(900)}, 1000); !near(got, 100+900*0.25) {
		t.Fatalf("grok-4.7 cached input is 0.25x (xAI: $0.50 / $2.00): %v", got)
	}
	if got := BilledInputTokens("gpt-6-sol", globals.TokenUsage{CacheReadTokens: ip(900)}, 1000); !near(got, 100+900*0.1) {
		t.Fatalf("gpt-6-sol cached input is 0.1x: %v", got)
	}
	if BilledInputTokens("claude-sonnet-5-5", globals.TokenUsage{}, 1000) != 1000 {
		t.Fatal("no cache breakdown keeps the total")
	}

	// 10 plain + 150 five-minute writes + 50 one-hour writes + 1000 hits.
	usage := globals.TokenUsage{CacheReadTokens: ip(1000), CacheWriteTokens: ip(200), CacheWrite1hTokens: ip(50)}
	if got := BilledInputTokens("claude-sonnet-5-5", usage, 1210); !near(got, 10+150*1.25+50*2+1000*0.05) {
		t.Fatalf("sonnet 5.5: %v", got)
	}
	if got := BilledInputTokens("claude-haiku-5-5", usage, 1210); !near(got, 10+150*1.25+50*2+1000*0.1) {
		t.Fatalf("haiku 5.5: %v", got)
	}
	if got := BilledInputTokens("claude-fable-5-2", usage, 1210); !near(got, 10+150*1.25+50*2+1000*0.025) {
		t.Fatalf("fable 5.2: %v", got)
	}

	// A 1-hour count larger than the write total is clamped.
	if got := BilledInputTokens("claude-opus-5", globals.TokenUsage{CacheWriteTokens: ip(10), CacheWrite1hTokens: ip(99)}, 10); !near(got, 20) {
		t.Fatalf("clamp: %v", got)
	}
}

func TestOpenAICachedInputDiscount(t *testing.T) {
	read := 9000
	usage := globals.TokenUsage{CacheReadTokens: &read}
	cases := map[string]float32{
		"gpt-6.1-sol": 1000 + 9000*0.05,
		"gpt-6-luna":  1000 + 9000*0.1,
		"gpt-5.6-sol": 1000 + 9000*0.1,
		"gpt-4o-mini": 1000 + 9000*0.5,
		"grok-4.7":    1000 + 9000*0.25, // xAI: $0.50 cached / $2.00
		"gpt-unknown": 10000,
	}
	for model, want := range cases {
		if got := BilledInputTokens(model, usage, 10000); got != want {
			t.Errorf("%s: got %v want %v", model, got, want)
		}
	}
	// No cache breakdown: billed as total.
	if got := BilledInputTokens("gpt-6.1-sol", globals.TokenUsage{}, 10000); got != 10000 {
		t.Errorf("without cache data: %v", got)
	}
	// A bad report never bills below zero plain tokens.
	big := 20000
	if got := BilledInputTokens("gpt-6-luna", globals.TokenUsage{CacheReadTokens: &big}, 10000); got != 1000 {
		t.Errorf("cached > total: %v", got)
	}
}

// TestOpenAICacheWrites: GPT-5.6 and later bill cache writes at 1.25x
// (30-minute lifetime) or 2.5x (12-hour lifetime) the input rate, inside the
// prompt total; older models have no cache-write charge.
func TestOpenAICacheWrites(t *testing.T) {
	read, write, long := 4000, 5000, 2000
	usage := globals.TokenUsage{CacheReadTokens: &read, CacheWriteTokens: &write, CacheWrite1hTokens: &long}
	// 1000 plain + 3000*1.25 + 2000*2.5 + 4000*0.05
	if got := BilledInputTokens("gpt-6.2-sol", usage, 10000); got != 9950 {
		t.Errorf("gpt-6.2-sol: %v", got)
	}
	// Without the lifetime split every write is a 30-minute write.
	only := globals.TokenUsage{CacheReadTokens: &read, CacheWriteTokens: &write}
	if got := BilledInputTokens("gpt-6-luna", only, 10000); got != 1000+5000*1.25+4000*0.1 {
		t.Errorf("gpt-6-luna: %v", got)
	}
	// gpt-4o-mini has no cache-write price: writes stay at the input rate.
	if got := BilledInputTokens("gpt-4o-mini", usage, 10000); got != 6000+4000*0.5 {
		t.Errorf("gpt-4o-mini: %v", got)
	}
	// A bad report (writes beyond the prompt) is clamped.
	huge := 50000
	bad := globals.TokenUsage{CacheReadTokens: &read, CacheWriteTokens: &huge}
	if got := BilledInputTokens("gpt-6.2-astra", bad, 10000); got != 6000*1.25+4000*0.05 {
		t.Errorf("clamp: %v", got)
	}
}

func TestGPT62LongContext(t *testing.T) {
	for _, m := range []string{"gpt-6.2-sol", "gpt-6.2-astra"} {
		if !isOpenAILongContextModel(m) {
			t.Errorf("%s must use the long-context price above 272K input tokens", m)
		}
	}
}

func TestGeminiCacheReads(t *testing.T) {
	read := 8000
	usage := globals.TokenUsage{CacheReadTokens: &read}
	if got := BilledInputTokens("gemini-4-carbon", usage, 10000); !near(float64(got), 2000+8000*0.05) {
		t.Fatalf("gemini 4: %v", got)
	}
	if got := BilledInputTokens("gemini-3.8-flash", usage, 10000); !near(float64(got), 2000+8000*0.1) {
		t.Fatalf("gemini flash: %v", got)
	}
	write := 500
	usage.CacheWriteTokens = &write
	if got := BilledInputTokens("gemini-3.8-flash", usage, 10000); !near(float64(got), 2000+8000*0.1) {
		t.Fatalf("implicit caching has no write charge: %v", got)
	}
}
