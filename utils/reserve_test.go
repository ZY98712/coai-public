package utils

import (
	"chat/globals"
	"math"
	"testing"
)

func TestReserveOutputTokens(t *testing.T) {
	if ReserveOutputTokens(nil) != DefaultReserveOutputTokens {
		t.Fatal("default allowance")
	}
	zero, small, huge := 0, 1000, 200000
	if ReserveOutputTokens(&zero) != DefaultReserveOutputTokens {
		t.Fatal("max_tokens 0 should use the default")
	}
	if ReserveOutputTokens(&small) != 1000 {
		t.Fatal("explicit max_tokens")
	}
	if ReserveOutputTokens(&huge) != MaxReserveOutputTokens {
		t.Fatal("cap")
	}
}

func TestEstimateReserveQuota(t *testing.T) {
	token := testCharge(globals.TokenBilling) // input 2, output 4 per 1K
	max := 1000

	// 1,000 input tokens + 1,000 output tokens allowance.
	got := EstimateReserveQuota("gpt-4o-mini", token, 1000, &max)
	if math.Abs(float64(got-(2+4))) > 1e-4 {
		t.Fatalf("token billing: got %v", got)
	}

	// Default allowance when max_tokens is not set.
	got = EstimateReserveQuota("gpt-4o-mini", token, 0, nil)
	want := float32(DefaultReserveOutputTokens) / 1000 * 4
	if math.Abs(float64(got-want)) > 1e-4 {
		t.Fatalf("default allowance: got %v want %v", got, want)
	}

	// Long-context multipliers apply to both parts (Haiku 5.5: 5x).
	got = EstimateReserveQuota("claude-haiku-5-5", token, 100001, &max)
	want = float32(100001)/1000*2*5 + 4*5
	if math.Abs(float64(got-want)) > 1e-3 {
		t.Fatalf("long context: got %v want %v", got, want)
	}

	if EstimateReserveQuota("x", testCharge(globals.TimesBilling), 5000, nil) != 4 {
		t.Fatal("times billing holds one request price")
	}
	if EstimateReserveQuota("x", testCharge(globals.NonBilling), 5000, nil) != 0 {
		t.Fatal("non-billing holds nothing")
	}
}

// Claude Code asks for max_tokens 32000; only 8192 output tokens are held.
func TestReserveCapForCodingClients(t *testing.T) {
	token := testCharge(globals.TokenBilling) // input 2, output 4 per 1K
	max := 32000
	got := EstimateReserveQuota("gpt-4o-mini", token, 1000, &max)
	want := float32(2) + float32(8192)/1000*4
	if math.Abs(float64(got-want)) > 1e-4 {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestVideoBilling(t *testing.T) {
	perSecond := testCharge(globals.TimesBilling) // output 4 per unit
	ten := 10
	if got := EstimateReserveQuota("grok-imagine-video-1.5", perSecond, 0, &ten); got != 40 {
		t.Fatalf("10 seconds at 4 points: %v", got)
	}
	if got := EstimateReserveQuota("grok-imagine-video", perSecond, 0, nil); got != 4*DefaultVideoSeconds {
		t.Fatalf("default length: %v", got)
	}

	b := &Buffer{Model: "grok-imagine-video-1.5-lite", Charge: perSecond}
	cost, seconds := 0.12, 6
	b.WriteChunk(&globals.Chunk{Content: "{}", Cost: &cost, Seconds: &seconds})
	if got := b.GetQuota(); math.Abs(float64(got)-0.12*127.2) > 1e-3 {
		t.Fatalf("billed by the upstream cost: %v", got)
	}
	b = &Buffer{Model: "grok-imagine-video-1.5-lite", Charge: perSecond}
	b.WriteChunk(&globals.Chunk{Content: "{}", Seconds: &seconds})
	if got := b.GetQuota(); got != 24 {
		t.Fatalf("without a cost, billed by seconds: %v", got)
	}
}

func TestVideoEstimateByResolution(t *testing.T) {
	lite := testCharge(globals.TimesBilling) // 4 points per second at 720p
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 1e-3 }
	if got := EstimateVideoQuota("grok-imagine-video-1.5-lite", lite, 6, "720p"); !near(got, 24) {
		t.Fatalf("720p: %v", got)
	}
	if got := EstimateVideoQuota("grok-imagine-video-1.5-lite", lite, 6, "1080p"); !near(got, 24*14.0/3) {
		t.Fatalf("1080p is 14/3 of 720p on 1.5-lite: %v", got)
	}
	if got := EstimateVideoQuota("grok-imagine-video-1.5", lite, 10, "480p"); !near(got, 40*8.0/14) {
		t.Fatalf("480p on 1.5: %v", got)
	}
	if got := EstimateVideoQuota("grok-imagine-video", lite, 6, "1080p"); !near(got, 24) {
		t.Fatalf("grok-imagine-video has no 1080p; 720p is used: %v", got)
	}
	if VideoResolution("grok-imagine-video", "1080p") != "720p" || VideoResolution("grok-imagine-video-1.5", "") != "720p" {
		t.Fatal("resolution rules")
	}
	if EstimateVideoQuota("grok-imagine-video", testCharge(globals.NonBilling), 6, "720p") != 0 {
		t.Fatal("free models hold nothing")
	}
}
