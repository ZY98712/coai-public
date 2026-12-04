package globals

import "testing"

func TestUsageMergeCumulativeAndZero(t *testing.T) {
	input, output, zero, invalid := 100, 20, 0, -1
	u := TokenUsage{}
	u.Merge(&TokenUsage{InputTokens: &input, OutputTokens: &output})
	u.Merge(&TokenUsage{OutputTokens: &output})
	if *u.InputTokens != 100 || *u.OutputTokens != 20 {
		t.Fatal("cumulative counts were added or lost")
	}
	u.Merge(&TokenUsage{OutputTokens: &zero, InputTokens: &invalid})
	u.Merge(nil)
	if *u.InputTokens != 100 || *u.OutputTokens != 0 {
		t.Fatal("invalid/zero handling")
	}
	input = 999
	if *u.InputTokens != 100 {
		t.Fatal("usage aliases producer memory")
	}
}
