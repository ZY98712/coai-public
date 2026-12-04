package globals

import "fmt"

func GetSubscriptionLimitFormat(t string, id int64) string {
	return fmt.Sprintf("usage-%s:%d", t, id)
}

// TokenUsage contains cumulative counts, never per-event increments. Nil means
// unavailable; a pointer to zero is an authoritative zero. Cache/reasoning
// details are included in InputTokens/OutputTokens and must not be added again.
type TokenUsage struct {
	InputTokens      *int `json:"input_tokens,omitempty"`
	OutputTokens     *int `json:"output_tokens,omitempty"`
	CacheReadTokens  *int `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens *int `json:"cache_write_tokens,omitempty"`
	ReasoningTokens  *int `json:"reasoning_tokens,omitempty"`
	// CacheWrite1hTokens is the part of CacheWriteTokens written with the
	// longer lifetime: 1 hour on Anthropic (2x input instead of 1.25x) and
	// 12 hours on OpenAI (2.5x input instead of 1.25x).
	CacheWrite1hTokens *int `json:"cache_write_1h_tokens,omitempty"`
}

func (u *TokenUsage) Merge(next *TokenUsage) {
	if next == nil {
		return
	}
	copyCount := func(dst **int, src *int) {
		if src != nil && *src >= 0 {
			value := *src
			*dst = &value
		}
	}
	copyCount(&u.InputTokens, next.InputTokens)
	copyCount(&u.OutputTokens, next.OutputTokens)
	copyCount(&u.CacheReadTokens, next.CacheReadTokens)
	copyCount(&u.CacheWriteTokens, next.CacheWriteTokens)
	copyCount(&u.ReasoningTokens, next.ReasoningTokens)
	copyCount(&u.CacheWrite1hTokens, next.CacheWrite1hTokens)
}
