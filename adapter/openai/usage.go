package openai

import "chat/globals"

type StreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type ResponseUsage struct {
	PromptTokens     *int `json:"prompt_tokens"`
	CompletionTokens *int `json:"completion_tokens"`
	TotalTokens      *int `json:"total_tokens"`
	PromptDetails    struct {
		CachedTokens     *int `json:"cached_tokens"`
		CacheWriteTokens *int `json:"cache_write_tokens"`
		// Only the Responses API offers 12-hour writes; read it here too in
		// case Chat Completions reports the split the same way.
		CacheWriteDetails struct {
			TTL12hTokens *int `json:"ttl_12h_tokens"`
		} `json:"cache_write_tokens_details"`
	} `json:"prompt_tokens_details"`
	CompletionDetails struct {
		ReasoningTokens *int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

func (u *ResponseUsage) normalized() *globals.TokenUsage {
	if u == nil {
		return nil
	}
	return &globals.TokenUsage{
		InputTokens: u.PromptTokens, OutputTokens: u.billedOutputTokens(),
		CacheReadTokens:    u.PromptDetails.CachedTokens,
		CacheWriteTokens:   u.PromptDetails.CacheWriteTokens,
		CacheWrite1hTokens: u.PromptDetails.CacheWriteDetails.TTL12hTokens,
		ReasoningTokens:    u.CompletionDetails.ReasoningTokens,
	}
}

// billedOutputTokens returns the output to bill. OpenAI includes reasoning in
// completion_tokens (total = prompt + completion). Some compatible APIs, such
// as xAI, report reasoning outside completion_tokens but inside total_tokens
// (total = prompt + completion + reasoning). Taking total - prompt when it is
// larger bills the reasoning tokens in both cases without counting them twice.
func (u *ResponseUsage) billedOutputTokens() *int {
	if u.CompletionTokens == nil || u.TotalTokens == nil || u.PromptTokens == nil {
		return u.CompletionTokens
	}
	if rest := *u.TotalTokens - *u.PromptTokens; rest > *u.CompletionTokens {
		return &rest
	}
	return u.CompletionTokens
}
