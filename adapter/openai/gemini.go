package openai

import (
	adaptercommon "chat/adapter/common"
	"fmt"
	"net/url"
	"strings"
)

// Google Gemini through its OpenAI-compatible endpoint
// (https://aistudio.google.com/docs/openai, read 2026-11-20): base URL
// https://generativelanguage.googleapis.com/v1beta/openai/, Chat Completions
// with streaming usage, tools, image input, response_format and
// reasoning_effort. The model pages (read 2026-11-20) list "low, medium,
// high" for gemini-4-carbon, gemini-4-argon and gemini-3.8-flash ("minimal
// is not supported and returns an error") and add "xhigh" for gemini-4-neon
// and gemini-4-hydrogen; thinking cannot be turned off. The layer is in
// beta, so only documented options are sent.

const geminiHost = "generativelanguage.googleapis.com"

// geminiBase returns the OpenAI-compatible base for a channel endpoint on
// Google's host, whatever form the administrator typed
// (https://generativelanguage.googleapis.com, .../v1beta/openai/, ...).
func geminiBase(endpoint string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || !strings.EqualFold(u.Hostname(), geminiHost) {
		return "", false
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s/v1beta/openai", scheme, u.Host), true
}

func isGeminiModel(model string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "gemini-")
}

// geminiXHighModels accept reasoning_effort "xhigh" (the others top out at
// "high").
var geminiXHighModels = []string{"gemini-4-neon", "gemini-4-hydrogen"}

// geminiEffort maps a reasoning_effort to one Gemini accepts.
func geminiEffort(model string, effort *string) *string {
	if effort == nil {
		return nil
	}
	e := strings.ToLower(strings.TrimSpace(*effort))
	switch e {
	case "low", "medium", "high":
	case "none", "minimal":
		e = "low" // thinking cannot be turned off and minimal is refused
	case "xhigh", "max":
		e = "high"
		m := strings.ToLower(model)
		for _, x := range geminiXHighModels {
			if strings.HasPrefix(m, x) {
				e = "xhigh"
			}
		}
	default:
		return nil
	}
	return &e
}

// applyGemini finishes a Chat Completions request for a Gemini model:
// Google recommends the default temperature for Gemini 3 and later, and
// penalties and parallel_tool_calls are left out (not documented on the
// compatibility layer). max_tokens includes the thinking tokens.
func applyGemini(request *ChatRequest, props *adaptercommon.ChatProps) {
	request.Temperature = nil
	request.TopP = nil
	request.PresencePenalty = nil
	request.FrequencyPenalty = nil
	request.MaxToken = props.MaxTokens
	request.MaxCompletionTokens = nil
	request.ResponseFormat = props.ResponseFormat
	request.Stop = props.Stop
	request.ReasoningEffort = geminiEffort(props.Model, props.ReasoningEffort)
	request.ParallelToolCalls = nil
}
