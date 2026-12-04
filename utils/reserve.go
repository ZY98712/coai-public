package utils

import "chat/globals"

// DefaultReserveOutputTokens is the output allowance reserved before a
// token-billed request when the request does not set max_tokens.
const DefaultReserveOutputTokens = 4096

// MaxReserveOutputTokens caps the output allowance so a very large
// max_tokens (Claude Code and Codex send 32000 or more) does not lock most of
// a user's balance or refuse users with a small balance. Output beyond the
// cap is still charged at settlement; it is just not held in advance, so a
// very long reply can take the balance below zero.
const MaxReserveOutputTokens = 8192

// DefaultVideoSeconds is the video length when the request sets none.
const DefaultVideoSeconds = 6

// VideoSeconds returns the requested video length (1 to 15 seconds).
func VideoSeconds(seconds *int) int {
	if seconds == nil || *seconds <= 0 {
		return DefaultVideoSeconds
	}
	if *seconds > 15 {
		return 15
	}
	return *seconds
}

// ReserveOutputTokens returns how many output tokens to hold in advance.
func ReserveOutputTokens(maxTokens *int) int {
	tokens := DefaultReserveOutputTokens
	if maxTokens != nil && *maxTokens > 0 {
		tokens = *maxTokens
	}
	if tokens > MaxReserveOutputTokens {
		tokens = MaxReserveOutputTokens
	}
	return tokens
}

// EstimateReserveQuota returns the quota to hold before calling the upstream
// model: the estimated input cost plus an output allowance, both including
// long-context multipliers. Times-billed models hold one request's price.
func EstimateReserveQuota(
	model string,
	charge Charge,
	inputTokens int,
	maxTokens *int,
) float32 {
	switch charge.GetType() {
	case globals.TimesBilling:
		if globals.IsVideoModel(model) {
			// Video models are priced per second; maxTokens carries the
			// requested seconds.
			return charge.GetOutput() * float32(VideoSeconds(maxTokens))
		}
		return charge.GetOutput()
	case globals.TokenBilling:
		input := CountInputQuotaForModel(model, charge, inputTokens)
		_, outputMultiplier := GetTokenBillingMultipliers(model, inputTokens)
		output := float32(ReserveOutputTokens(maxTokens)) / 1000 * charge.GetOutput() * outputMultiplier
		return input + output
	default:
		return 0
	}
}
