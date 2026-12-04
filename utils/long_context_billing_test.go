package utils

import (
	"chat/globals"
	"math"
	"testing"
)

func TestLongContextMultipliers(t *testing.T) {
	cases := []struct {
		model         string
		tokens        int
		input, output float32
	}{
		// Claude Haiku 5.5: 5x above 100K.
		{"claude-haiku-5-5", 100000, 1, 1},
		{"claude-haiku-5-5", 100001, 5, 5},
		{" Claude-Haiku-5-5 ", 150000, 5, 5},
		// GPT-5.6 keeps its existing rule.
		{"gpt-5.6-sol", 272000, 1, 1},
		{"gpt-5.6-sol", 272001, 2, 1.5},
		{"gpt-5.6-luna", 500000, 2, 1.5},
		// GPT-6 family (OpenAI pricing page): 2x / 1.5x above 272K.
		{"gpt-6-astra", 272000, 1, 1},
		{"gpt-6-astra", 272001, 2, 1.5},
		{"gpt-6-sol", 300000, 2, 1.5},
		{"gpt-6-luna", 300000, 2, 1.5},
		{"gpt-6.1-sol", 300000, 2, 1.5},
		{"gpt-6.1-terra", 300000, 2, 1.5},
		{"gpt-5.6-terra", 272001, 2, 1.5},
		// Claude 4.6+ (except Haiku 5.5) have no long-context premium.
		{"claude-opus-5-5", 900000, 1, 1},
		{"claude-fable-5-1", 900000, 1, 1},
		// xAI Grok: 2x / 2x when the prompt reaches 200k.
		{"grok-4.7", 199999, 1, 1},
		{"grok-4.7", 200000, 2, 2},
		{"grok-4.7-latest", 250000, 2, 2},
		{"grok-4.3", 200000, 2, 2},
		{"grok-4.20-0309-reasoning", 300000, 2, 2},
		{"grok-build-0.1", 200000, 2, 2},
		{"grok-imagine-image", 300000, 1, 1},
		// Models without a long-prompt rate card are unchanged.
		{"claude-haiku-4-5-20251001", 150000, 1, 1},
		{"claude-sonnet-5", 500000, 1, 1},
		{"claude-haiku-5-5-preview", 150000, 1, 1},
		{"gpt-4o-mini", 300000, 1, 1},
	}

	for _, c := range cases {
		i, o := GetTokenBillingMultipliers(c.model, c.tokens)
		if i != c.input || o != c.output {
			t.Errorf("%q at %d tokens: got %v/%v, want %v/%v",
				c.model, c.tokens, i, o, c.input, c.output)
		}
	}
}

func TestHaiku55FinalSettlementUsesUpstreamTotal(t *testing.T) {
	charge := testCharge(globals.TokenBilling) // input 2, output 4 per 1K

	// At the threshold: normal price.
	b := &Buffer{Model: "claude-haiku-5-5", Charge: charge}
	in, out := 100000, 1000
	b.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &in, OutputTokens: &out}})
	want := float64(100*2 + 1*4)
	if math.Abs(float64(b.GetQuota())-want) > 0.001 {
		t.Fatalf("at threshold: got %v, want %v", b.GetQuota(), want)
	}

	// One token over (for example 40K new input plus 60,001 cache reads,
	// which the Claude adapter reports as one total): everything is 5x.
	b = &Buffer{Model: "claude-haiku-5-5", Charge: charge}
	in = 100001
	b.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &in, OutputTokens: &out}})
	want = float64(float32(in)/1000*2*5 + 1*4*5)
	if math.Abs(float64(b.GetQuota())-want) > 0.001 {
		t.Fatalf("over threshold: got %v, want %v", b.GetQuota(), want)
	}
	if math.Abs(float64(b.GetRecordQuota())-want) > 0.001 {
		t.Fatalf("record quota differs: got %v, want %v", b.GetRecordQuota(), want)
	}
}

func TestHaiku55PreCheckEstimate(t *testing.T) {
	charge := testCharge(globals.TokenBilling)
	base := CountInputQuota(charge, 100001)
	got := CountInputQuotaForModel("claude-haiku-5-5", charge, 100001)
	if math.Abs(float64(got-base*5)) > 0.001 {
		t.Fatalf("pre-check estimate: got %v, want %v", got, base*5)
	}
	if CountInputQuotaForModel("claude-haiku-5-5", charge, 100000) != CountInputQuota(charge, 100000) {
		t.Fatal("pre-check estimate should be normal at the threshold")
	}
}

func TestLongContextIgnoredForNonTokenBilling(t *testing.T) {
	b := &Buffer{Model: "claude-haiku-5-5", Charge: testCharge(globals.TimesBilling)}
	in, out := 200000, 1000
	b.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &in, OutputTokens: &out}})
	if b.GetQuota() != 4 {
		t.Fatalf("times billing should stay flat, got %v", b.GetQuota())
	}
}
