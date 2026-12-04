package manager

import (
	"errors"
	"testing"
)

// 19.65: buttons to answer with GPT or Gemini only for Claude requests that
// failed on the provider's side.
func TestOfferOtherModels(t *testing.T) {
	cases := []struct {
		model string
		err   string
		want  bool
	}{
		{"claude-sonnet-5-5", "529 overloaded_error: Overloaded", true},
		{"claude-opus-5-5", "upstream timeout", true},
		{"Claude-Haiku-5-5", "502 bad gateway", true},
		{"claude-sonnet-5-5", "400 invalid_request_error: prompt is too long", false},
		{"claude-sonnet-5-5", "content_filter: blocked", false},
		{"claude-sonnet-5-5", "余额不足：本次请求需要 3 点", false},
		{"gpt-6.2-sol", "529 overloaded", false},
		{"gemini-4-neon", "503 unavailable", false},
	}
	for _, c := range cases {
		if got := offerOtherModels(c.model, errors.New(c.err)); got != c.want {
			t.Errorf("offerOtherModels(%q, %q) = %v, want %v", c.model, c.err, got, c.want)
		}
	}
}
