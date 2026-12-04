package claude

import "chat/globals"

type ResponseUsage struct {
	InputTokens      *int `json:"input_tokens"`
	OutputTokens     *int `json:"output_tokens"`
	CacheReadTokens  *int `json:"cache_read_input_tokens"`
	CacheWriteTokens *int `json:"cache_creation_input_tokens"`
	// CacheCreation splits cache writes by lifetime; 1-hour writes cost 2x
	// the input price, 5-minute writes 1.25x.
	CacheCreation *struct {
		Ephemeral5m *int `json:"ephemeral_5m_input_tokens"`
		Ephemeral1h *int `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation,omitempty"`
	// ServerToolUse counts Anthropic-run tools billed per call (web search:
	// $10 per 1,000 searches); web fetch costs only its tokens.
	ServerToolUse *struct {
		WebSearchRequests *int `json:"web_search_requests"`
	} `json:"server_tool_use,omitempty"`
}

// WebSearchFeeUSD is Anthropic's web search fee for this response.
func (u *ResponseUsage) WebSearchFeeUSD() float64 {
	if u == nil || u.ServerToolUse == nil || u.ServerToolUse.WebSearchRequests == nil {
		return 0
	}
	return float64(*u.ServerToolUse.WebSearchRequests) * 10 / 1000
}

func (u *ResponseUsage) cacheWrite1h() *int {
	if u == nil || u.CacheCreation == nil {
		return nil
	}
	return u.CacheCreation.Ephemeral1h
}

// Claude's input_tokens excludes cache reads/writes (unlike OpenAI's total).
// Retain the components across cumulative events, including omitted fields.
func (u *ResponseUsage) merge(next *ResponseUsage) {
	if next == nil {
		return
	}
	if next.ServerToolUse != nil && next.ServerToolUse.WebSearchRequests != nil {
		u.ServerToolUse = next.ServerToolUse // cumulative counts
	}
	counts := globals.TokenUsage{InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
		CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
		CacheWrite1hTokens: u.cacheWrite1h()}
	counts.Merge(&globals.TokenUsage{InputTokens: next.InputTokens, OutputTokens: next.OutputTokens,
		CacheReadTokens: next.CacheReadTokens, CacheWriteTokens: next.CacheWriteTokens,
		CacheWrite1hTokens: next.cacheWrite1h()})
	u.InputTokens, u.OutputTokens = counts.InputTokens, counts.OutputTokens
	u.CacheReadTokens, u.CacheWriteTokens = counts.CacheReadTokens, counts.CacheWriteTokens
	if counts.CacheWrite1hTokens != nil {
		if u.CacheCreation == nil {
			u.CacheCreation = &struct {
				Ephemeral5m *int `json:"ephemeral_5m_input_tokens"`
				Ephemeral1h *int `json:"ephemeral_1h_input_tokens"`
			}{}
		}
		u.CacheCreation.Ephemeral1h = counts.CacheWrite1hTokens
	}
}

func (u *ResponseUsage) normalized() *globals.TokenUsage {
	result := &globals.TokenUsage{OutputTokens: u.OutputTokens,
		CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
		CacheWrite1hTokens: u.cacheWrite1h()}
	if u.InputTokens != nil {
		total := *u.InputTokens
		if u.CacheReadTokens != nil {
			total += *u.CacheReadTokens
		}
		if u.CacheWriteTokens != nil {
			total += *u.CacheWriteTokens
		}
		result.InputTokens = &total
	}
	return result
}

// Merge folds a later cumulative usage report (message_start, message_delta)
// into u. Exported for the native /v1/messages relay.
func (u *ResponseUsage) Merge(next *ResponseUsage) { u.merge(next) }

// TokenUsage converts the Anthropic usage to the shared billing shape, where
// InputTokens is the total prompt size including cache reads and writes.
func (u *ResponseUsage) TokenUsage() *globals.TokenUsage { return u.normalized() }
