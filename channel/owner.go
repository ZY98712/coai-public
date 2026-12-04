package channel

import (
	"strings"

	"github.com/spf13/viper"
)

// ModelOwner is the provider reported as owned_by in /v1/models. Some
// clients pick the provider (and request format) from this field and refuse
// to run a model whose provider they do not recognize, so a real provider
// name is reported instead of "system".
//
// Set api.owned_by in config.yaml (or the API_OWNED_BY environment variable)
// to report one value for every model, for example "openai".
func ModelOwner(model string) string {
	if forced := strings.TrimSpace(viper.GetString("api.owned_by")); forced != "" {
		return forced
	}

	id := strings.ToLower(model)
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	switch {
	case strings.Contains(id, "claude"):
		return "anthropic"
	case strings.HasPrefix(id, "grok"):
		return "xai"
	case strings.HasPrefix(id, "gemini"), strings.HasPrefix(id, "imagen"), strings.HasPrefix(id, "veo"):
		return "google"
	case strings.Contains(id, "deepseek"):
		return "deepseek"
	default:
		// gpt-*, o-series, gpt-image, dall-e, embeddings and any other model
		// served through the OpenAI-compatible API.
		return "openai"
	}
}
