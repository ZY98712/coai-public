package utils

import (
	"chat/globals"
	"regexp"
	"strconv"
	"strings"
)

// Anthropic prices prompt caching relative to the base input price
// (pricing page, 2026-11-15): 5-minute cache writes 1.25x, 1-hour cache
// writes 2x, cache hits 0.1x on most models, 0.05x on Claude Opus 5.5 and
// Sonnet 5.5, and 0.025x on Claude Fable 5.1 / 5.2 (and Mythos 5.1 / 5.2).
// Applying the same multipliers to the site's input price keeps every token
// type at the site's markup over the official price.
const (
	claudeCacheWrite5mMultiplier = 1.25
	claudeCacheWrite1hMultiplier = 2.0
)

func isClaudeModel(model string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "claude-")
}

func claudeCacheReadMultiplier(model string) float32 {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "claude-opus-5-5", "claude-sonnet-5-5":
		return 0.05
	case "claude-fable-5-1", "claude-fable-5-2", "claude-mythos-5-1", "claude-mythos-5-2":
		return 0.025
	default:
		return 0.1
	}
}

func countOf(value *int) int {
	if value == nil || *value < 0 {
		return 0
	}
	return *value
}

// OpenAI prices cached input relative to the input price (pricing page
// https://developers.openai.com/api/docs/pricing, read 2026-11-17, standard
// tier; the long-context columns keep the same ratio). Models not listed
// here get no cache discount, so nothing is billed below the official price.
var openAICacheReadMultipliers = map[string]float32{
	"gpt-4o-mini":   0.5,  // $0.075 / $0.15
	"gpt-5.6-sol":   0.1,  // $0.40 / $4.00
	"gpt-5.6-terra": 0.1,  // $0.20 / $2.00
	"gpt-5.6-luna":  0.1,  // $0.02 / $0.20
	"gpt-6-astra":   0.1,  // $1.00 / $10.00
	"gpt-6-sol":     0.1,  // $0.20 / $2.00
	"gpt-6-luna":    0.1,  // $0.01 / $0.10
	"gpt-6.1-sol":   0.05, // $0.10 / $2.00
	"gpt-6.1-terra": 0.05, // $0.05 / $1.00
	"gpt-6.2-sol":   0.05, // $0.10 / $2.00
	"gpt-6.2-astra": 0.05, // $0.40 / $8.00

	// Google Gemini, implicit caching (no write charge), pricing page
	// https://aistudio.google.com/docs/pricing read 2026-11-20; the ratio
	// stays the same through the announced price changes.
	"gemini-4-carbon":       0.05, // $0.10 / $2.00
	"gemini-4-argon":        0.05, // $0.10 / $2.00
	"gemini-4-neon":         0.05, // $0.15 / $3.00
	"gemini-4-hydrogen":     0.05, // $0.075 / $1.50
	"gemini-3.8-flash":      0.1,  // $0.075 / $0.75
	"gemini-3.6-flash":      0.1,  // $0.075 / $0.75
	"gemini-3.5-flash-lite": 0.1,  // $0.03 / $0.30

	// xAI Grok, "Cached input" column of https://docs.x.ai/docs/models
	// (read 2026-11-20). Cached tokens are counted inside prompt_tokens, as
	// with OpenAI; no cache-write price is listed. At 200k+ prompt tokens
	// both prices double, so the ratio is the same.
	"grok-4.7":                     0.25, // $0.50 / $2.00
	"grok-4.6":                     0.25, // $0.50 / $2.00
	"grok-4.5":                     0.15, // $0.30 / $2.00
	"grok-4.3":                     0.16, // $0.20 / $1.25
	"grok-4.20-0309-reasoning":     0.16, // $0.20 / $1.25
	"grok-4.20-0309-non-reasoning": 0.16, // $0.20 / $1.25
	"grok-4.20-multi-agent-0309":   0.16, // $0.20 / $1.25
}

// OpenAI cache writes (prompt caching guide, read 2026-11-17): "For GPT-5.6
// and later, cache writes cost 1.25x" the uncached input rate with the
// default 30-minute lifetime and 2.5x with the 12-hour lifetime (Responses
// API only). Caching is on by default ("implicit" mode), so ordinary requests
// write to the cache. GPT-5.5 and earlier have no cache-write charge.
const (
	openAICacheWrite30mMultiplier = 1.25
	openAICacheWrite12hMultiplier = 2.5
)

func openAICacheReadMultiplier(model string) (float32, bool) {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(model)), "-latest")
	if m, ok := openAICacheReadMultipliers[name]; ok {
		return m, true
	}
	// A model added later, not in the list yet: the rule of its family, with
	// the smallest discount the family has (0.1x), so cached input is never
	// billed below the official price.
	if gptAtLeast(name, 5, 6) {
		return 0.1, true
	}
	if geminiGeneration(name) >= 3 {
		return 0.1, true
	}
	if strings.HasPrefix(name, "grok-4.") {
		return 0.25, true // the smallest Grok 4 discount
	}
	return 0, false
}

// openAIChargesCacheWrites reports whether the model is GPT-5.6 or later.
func openAIChargesCacheWrites(model string) bool {
	return gptAtLeast(strings.ToLower(strings.TrimSpace(model)), 5, 6)
}

var gptVersion = regexp.MustCompile(`^gpt-(\d+)(?:\.(\d+))?(?:-|$)`)

// gptAtLeast: a GPT model of version major.minor or later (gpt-6.3-sol,
// gpt-7-astra...), so family rules cover models added after this list.
func gptAtLeast(model string, major, minor int) bool {
	m := gptVersion.FindStringSubmatch(model)
	if m == nil {
		return false
	}
	maj, _ := strconv.Atoi(m[1])
	min := 0
	if m[2] != "" {
		min, _ = strconv.Atoi(m[2])
	}
	return maj > major || (maj == major && min >= minor)
}

var geminiVersion = regexp.MustCompile(`^gemini-(\d+)`)

// geminiGeneration: 4 for gemini-4-neon, 3 for gemini-3.8-flash, 0 when not
// a Gemini model.
func geminiGeneration(model string) int {
	m := geminiVersion.FindStringSubmatch(model)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// BilledInputTokens converts a prompt of total input tokens (including cache
// reads and writes) into "base-price-equivalent" tokens. Claude models and
// the OpenAI models listed above with a cache breakdown are adjusted;
// everything else is billed as total.
func BilledInputTokens(model string, usage globals.TokenUsage, total int) float32 {
	if usage.CacheReadTokens == nil && usage.CacheWriteTokens == nil {
		return float32(total)
	}
	if m, ok := openAICacheReadMultiplier(model); ok {
		// OpenAI reports cache reads and writes inside the prompt total.
		read := countOf(usage.CacheReadTokens)
		if read > total {
			read = total
		}
		write := 0
		if openAIChargesCacheWrites(model) {
			write = countOf(usage.CacheWriteTokens)
		}
		if write > total-read {
			write = total - read
		}
		long := countOf(usage.CacheWrite1hTokens) // 12-hour writes
		if long > write {
			long = write
		}
		return float32(total-read-write) +
			float32(write-long)*openAICacheWrite30mMultiplier +
			float32(long)*openAICacheWrite12hMultiplier +
			float32(read)*m
	}
	if !isClaudeModel(model) {
		return float32(total)
	}

	read := countOf(usage.CacheReadTokens)
	write := countOf(usage.CacheWriteTokens)
	write1h := countOf(usage.CacheWrite1hTokens)
	if write1h > write {
		write1h = write
	}
	write5m := write - write1h

	plain := total - read - write
	if plain < 0 {
		plain = 0
	}

	return float32(plain) +
		float32(write5m)*claudeCacheWrite5mMultiplier +
		float32(write1h)*claudeCacheWrite1hMultiplier +
		float32(read)*claudeCacheReadMultiplier(model)
}
