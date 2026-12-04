package channel

import (
	"testing"

	"github.com/spf13/viper"
)

func TestModelOwner(t *testing.T) {
	cases := map[string]string{
		"gpt-6-luna":                "openai",
		"gpt-image-2.6-sunburst":    "openai",
		"gpt-4o-mini":               "openai",
		"claude-sonnet-5-5":         "anthropic",
		"claude-haiku-4-5-20251001": "anthropic",
		"grok-4.7":                  "xai",
		"grok-imagine-image":        "xai",
		"gemini-3-pro":              "google",
		"deepseek-v4":               "deepseek",
		"anthropic/claude-opus-5":   "anthropic",
		"some-custom-model":         "openai",
	}
	for model, want := range cases {
		if got := ModelOwner(model); got != want {
			t.Errorf("ModelOwner(%q) = %q, want %q", model, got, want)
		}
	}
}

func TestModelOwnerOverride(t *testing.T) {
	viper.Set("api.owned_by", "openai")
	t.Cleanup(func() { viper.Set("api.owned_by", "") })
	for _, model := range []string{"claude-sonnet-5-5", "grok-4.7", "gpt-6-luna"} {
		if got := ModelOwner(model); got != "openai" {
			t.Errorf("with api.owned_by=openai, %s reported %q", model, got)
		}
	}
}
