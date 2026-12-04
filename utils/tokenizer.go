package utils

import (
	"chat/globals"
	"fmt"
	"strings"

	"github.com/pkoukk/tiktoken-go"
)

const GPT56LongContextThreshold = 272000

// OpenAILongContextThreshold is the short/long context split on OpenAI's
// pricing page ("Short context: <=272K input tokens").
const OpenAILongContextThreshold = 272000

// openAILongContextModels have a separate long-context price on OpenAI's
// pricing page (checked 2026-11-15; gpt-6.2-* on 2026-11-17): input 2x and output 1.5x the
// short-context price above 272K input tokens.
var openAILongContextModels = map[string]bool{
	"gpt-5.6":       true,
	"gpt-5.6-sol":   true,
	"gpt-5.6-terra": true,
	"gpt-5.6-luna":  true,
	"gpt-6-astra":   true,
	"gpt-6-sol":     true,
	"gpt-6-luna":    true,
	"gpt-6.1-sol":   true,
	"gpt-6.1-terra": true,
	"gpt-6.2-sol":   true,
	"gpt-6.2-astra": true,
}

// XAILongContextThreshold: xAI bills "requests whose prompt reaches the
// listed token threshold" (200k) at the higher rate for all tokens in the
// request. The rules use "greater than", so the threshold is 200k - 1.
const XAILongContextThreshold = 200000 - 1

// xaiLongContextModels have a 2x input and 2x output price at or above 200k
// prompt tokens on xAI's pricing page (checked 2026-11-16).
var xaiLongContextModels = map[string]bool{
	"grok-4.7":                     true,
	"grok-4.6":                     true,
	"grok-4.5":                     true,
	"grok-4.3":                     true,
	"grok-4.20-0309-reasoning":     true,
	"grok-4.20-0309-non-reasoning": true,
	"grok-4.20-multi-agent-0309":   true,
	"grok-build-0.1":               true,
}

// isXAILongContextModel also accepts the "<model>-latest" aliases.
// Models added later follow their family: Grok 4.x and grok-build text
// models, GPT-5.6 and later.
func isXAILongContextModel(model string) bool {
	m := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(model)), "-latest")
	return xaiLongContextModels[m] || strings.HasPrefix(m, "grok-4.") || strings.HasPrefix(m, "grok-4-") || strings.HasPrefix(m, "grok-build-")
}

func isOpenAILongContextModel(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return openAILongContextModels[m] || gptAtLeast(m, 5, 6)
}

func isGPT56Model(model string) bool {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "gpt-5.6", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna":
		return true
	default:
		return false
	}
}

func getTokenizerForModel(model string) (*tiktoken.Tiktoken, error) {
	// GPT-5.6 and GPT-6 are not known to tiktoken-go; o200k is the closest
	// encoding for local estimates (final billing uses upstream usage).
	if isGPT56Model(model) || isOpenAILongContextModel(model) {
		return tiktoken.GetEncoding(tiktoken.MODEL_O200K_BASE)
	}

	return tiktoken.EncodingForModel(model)
}

//   Using https://github.com/pkoukk/tiktoken-go
//   To count number of tokens of openai chat messages
//   OpenAI Cookbook: https://github.com/openai/openai-cookbook/blob/main/examples/How_to_count_tokens_with_tiktoken.ipynb

func GetWeightByModel(model string) int {
	switch model {
	case globals.GPT3TurboInstruct,
		globals.Claude1, globals.Claude1100k,
		globals.Claude2, globals.Claude2100k, globals.Claude2200k:
		return 2
	case globals.GPT3Turbo, globals.GPT3Turbo0613, globals.GPT3Turbo1106, globals.GPT3Turbo0125,
		globals.GPT3Turbo16k, globals.GPT3Turbo16k0613,
		globals.GPT4, globals.GPT40314, globals.GPT40613,
		globals.GPT41106Preview, globals.GPT4TurboPreview, globals.GPT40125Preview,
		globals.GPT4VisionPreview, globals.GPT41106VisionPreview,
		globals.GPT432k, globals.GPT432k0613, globals.GPT432k0314:
		return 3
	case globals.GPT3Turbo0301, globals.GPT3Turbo16k0301:
		return 4
	default:
		if strings.Contains(model, globals.GPT3Turbo) {
			return GetWeightByModel(globals.GPT3Turbo0613)
		} else if strings.Contains(model, globals.GPT4) {
			return GetWeightByModel(globals.GPT40613)
		} else if strings.Contains(model, globals.Claude1) {
			return GetWeightByModel(globals.Claude1100k)
		} else if strings.Contains(model, globals.Claude2) {
			return GetWeightByModel(globals.Claude2100k)
		} else {
			return 3
		}
	}
}

func NumTokensFromMessages(messages []globals.Message, model string, responseType bool) (tokens int) {
	tokensPerMessage := GetWeightByModel(model)
	tkm, err := getTokenizerForModel(model)

	if err != nil {
		if globals.DebugMode {
			globals.Debug(fmt.Sprintf(
				"[tiktoken] error encoding messages: %s (model: %s), using default model instead",
				err,
				model,
			))
		}

		if model != globals.GPT3Turbo0613 {
			return NumTokensFromMessages(
				messages,
				globals.GPT3Turbo0613,
				responseType,
			)
		}
		// no encoding at all (its dictionary could not be downloaded): a
		// rough estimate (19.70; this used to call itself forever and stop
		// the whole server). Final billing uses the provider's usage.
		return roughTokens(messages, tokensPerMessage, responseType)
	}

	for _, message := range messages {
		tokens += len(tkm.Encode(StripInlineImageData(message.Content), nil, nil))
		tokens += CountInlineImages(message.Content) * EstimatedImageTokens

		if !responseType {
			tokens += len(tkm.Encode(message.Role, nil, nil)) + tokensPerMessage
		}
	}

	if !responseType {
		tokens += 3
	}

	if globals.DebugMode {
		globals.Debug(fmt.Sprintf(
			"[tiktoken] num tokens from messages: %d (tokens per message: %d, model: %s)",
			tokens,
			tokensPerMessage,
			model,
		))
	}

	return tokens
}

func NumTokensFromResponse(response string, model string) int {
	if len(response) == 0 {
		return 0
	}

	return NumTokensFromMessages(
		[]globals.Message{
			{
				Content: response,
			},
		},
		model,
		true,
	)
}

const ClaudeHaiku55LongContextThreshold = 100000

// longContextRule describes official long-prompt pricing: when a request's
// total input tokens exceed Threshold, the whole request (input and output)
// is billed with the given multipliers.
type longContextRule struct {
	Match     func(model string) bool
	Threshold int
	Input     float32
	Output    float32
}

// longContextRules lists the models whose official price rises for long
// prompts. Model IDs are matched exactly; add new IDs here when a provider
// publishes another long-prompt rate card. Sources (checked 2026-11-15):
//   - OpenAI pricing page: GPT-5.6 and GPT-6 families, above 272K input
//     tokens, input 2x and output 1.5x. The page does not say whether the
//     higher price covers the whole request; like the original GPT-5.6 rule,
//     the whole request is billed at the higher price.
//   - xAI pricing page (2026-11-16): Grok 4.x and grok-build-0.1 at or above
//     200k prompt tokens, input and output 2x, for the whole request.
//   - Anthropic pricing page: only Claude Haiku 5.5 has long-context pricing
//     ("Claude 4.6 and later models (except Claude Haiku 5.5) include the
//     full 1M token context window at standard pricing").
var longContextRules = []longContextRule{
	{
		Match:     isOpenAILongContextModel,
		Threshold: OpenAILongContextThreshold,
		Input:     2,
		Output:    1.5,
	},
	{
		// xAI Grok: at or above 200k prompt tokens, input and output 2x,
		// "billed at the higher rate for all tokens in the request".
		Match:     isXAILongContextModel,
		Threshold: XAILongContextThreshold,
		Input:     2,
		Output:    2,
	},
	{
		// Claude Haiku 5.5: $0.10 / $0.50 per MTok for prompts of 100,000
		// tokens or fewer, $0.50 / $2.50 above that (5x both). The prompt
		// length counts all input tokens, including cache reads and writes;
		// the Claude adapter already reports input tokens as that total.
		Match:     isClaudeHaiku55Model,
		Threshold: ClaudeHaiku55LongContextThreshold,
		Input:     5,
		Output:    5,
	},
}

func isClaudeHaiku55Model(model string) bool {
	return strings.ToLower(strings.TrimSpace(model)) == "claude-haiku-5-5"
}

// GetTokenBillingMultipliers returns the billing multipliers for one request.
// See longContextRules for the models and thresholds.
func GetTokenBillingMultipliers(
	model string,
	inputTokens int,
) (input float32, output float32) {
	for _, rule := range longContextRules {
		if rule.Match(model) {
			if inputTokens > rule.Threshold {
				return rule.Input, rule.Output
			}
			return 1, 1
		}
	}

	return 1, 1
}

func CountInputQuota(charge Charge, token int) float32 {
	if charge.GetType() == globals.TokenBilling {
		return float32(token) / 1000 * charge.GetInput()
	}

	return 0
}

// CountInputQuotaForModel includes model-specific long-context pricing.
func CountInputQuotaForModel(
	model string,
	charge Charge,
	token int,
) float32 {
	quota := CountInputQuota(charge, token)

	if charge.GetType() != globals.TokenBilling {
		return quota
	}

	inputMultiplier, _ := GetTokenBillingMultipliers(model, token)

	return quota * inputMultiplier
}

func CountOutputToken(charge Charge, token int) float32 {
	switch charge.GetType() {
	case globals.TokenBilling:
		return float32(token) / 1000 * charge.GetOutput()
	case globals.TimesBilling:
		return charge.GetOutput()
	default:
		return 0
	}
}

// roughTokens estimates tokens without a tokenizer: about 3 bytes per token
// (Chinese is 3 bytes a character, roughly a token each; English is about 4
// bytes a token), a little high rather than low for the balance check.
func roughTokens(messages []globals.Message, perMessage int, responseType bool) int {
	tokens := 0
	for _, message := range messages {
		tokens += len(StripInlineImageData(message.Content))/3 + 1
		tokens += CountInlineImages(message.Content) * EstimatedImageTokens
		if !responseType {
			tokens += perMessage
		}
	}
	if !responseType {
		tokens += 3
	}
	return tokens
}
