package utils

import (
	"chat/globals"
	"math"
	"testing"
)

type testCharge string

func (c testCharge) GetType() string             { return string(c) }
func (c testCharge) GetModels() []string         { return nil }
func (c testCharge) GetInput() float32           { return 2 }
func (c testCharge) GetOutput() float32          { return 4 }
func (c testCharge) SupportAnonymous() bool      { return false }
func (c testCharge) IsBilling() bool             { return string(c) != globals.NonBilling }
func (c testCharge) IsBillingType(s string) bool { return string(c) == s }
func (c testCharge) GetLimit() float32           { return 4 }

func TestOfficialBillingMatchesStatistics(t *testing.T) {
	b := &Buffer{Model: "gpt-4", Charge: testCharge(globals.TokenBilling)}
	b.SetInputTokens(900)
	b.WriteChunk(&globals.Chunk{Content: "hello"})
	i, o, r := 1000, 2000, 1500
	b.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &i, OutputTokens: &o, ReasoningTokens: &r}})
	b.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &i, OutputTokens: &o}})
	if b.GetQuota() != 10 || b.GetRecordQuota() != 10 || b.CountToken() != 3000 || b.CountOutputToken(true) != 2000 || b.CountOutputToken(false) != 2000 {
		t.Fatalf("quota/statistics mismatch: %+v quota=%v", b, b.GetQuota())
	}
	if b.UsageSource() != "upstream" {
		t.Fatal(b.UsageSource())
	}
	i, o = 0, 0
	b.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &i, OutputTokens: &o}})
	if b.GetQuota() != 0 || b.CountToken() != 0 {
		t.Fatal("zero must not fall back to estimate")
	}
}

func TestFallbackIndependentOfChunks(t *testing.T) {
	a := &Buffer{Model: "gpt-3.5-turbo-0613", Charge: testCharge(globals.TokenBilling)}
	b := &Buffer{Model: a.Model, Charge: a.Charge}
	a.WriteChunk(&globals.Chunk{Content: "Hello world, this is a billing test."})
	for _, word := range []string{"Hello", " world", ", this", " is", " a", " billing", " test", ".", ""} {
		b.WriteChunk(&globals.Chunk{Content: word})
	}
	if a.CountOutputToken(true) != b.CountOutputToken(false) || a.GetQuota() != b.GetQuota() || a.UsageSource() != "estimated" {
		t.Fatal("network chunk boundaries changed billing")
	}
	if a.CountOutputToken(true) == a.Times {
		t.Fatal("still using chunk count")
	}
}

func TestBillingModesAndExistingThreshold(t *testing.T) {
	for _, mode := range []string{globals.TimesBilling, globals.NonBilling} {
		b := &Buffer{Model: "gpt-4", Charge: testCharge(mode)}
		i, o := 1000, 2000
		b.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &i, OutputTokens: &o}})
		want := float32(0)
		if mode == globals.TimesBilling {
			want = 4
		}
		if b.GetQuota() != want {
			t.Fatalf("%s changed", mode)
		}
	}
	b := &Buffer{Model: "gpt-5.6-sol", Charge: testCharge(globals.TokenBilling)}
	i, o := 272001, 1000
	b.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &i, OutputTokens: &o}})
	want := float64(float32(i)/1000*2*2 + 4*1.5)
	if math.Abs(float64(b.GetQuota())-want) > 0.001 {
		t.Fatal("existing threshold not using upstream input count")
	}
}

func TestFinalSettlementBypassesPreviewCache(t *testing.T) {
	b := &Buffer{Model: "gpt-3.5-turbo-0613", Charge: testCharge(globals.TokenBilling)}
	b.Write("hello")
	preview := b.PreviewQuota()
	b.Write(" world. This additional sentence must be counted at settlement.")
	if b.PreviewQuota() != preview {
		t.Fatal("preview should be throttled")
	}
	want := NumTokensFromResponse(b.Read(), b.Model)
	if b.GetQuota() != CountOutputToken(b.Charge, want) || b.CountToken() != want || b.GetQuota() <= preview {
		t.Fatal("final settlement used stale preview")
	}
}

func TestUsageOnlyDoesNotMakeResponseNonempty(t *testing.T) {
	b := &Buffer{Charge: testCharge(globals.TokenBilling)}
	i := 100
	b.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &i}})
	if !b.IsEmpty() || b.UsageSource() != "mixed" {
		t.Fatal("usage-only response or partial source incorrect")
	}
	b.WriteChunk(&globals.Chunk{})
	if b.CountInputToken() != 100 {
		t.Fatal("absent usage erased upstream count")
	}
}
