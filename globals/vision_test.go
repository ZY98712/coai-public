package globals

import "testing"

func TestVisionModelList(t *testing.T) {
	for _, m := range []string{"gpt-6-sol", "gpt-6-luna", "gpt-6-astra", "gpt-6.1-sol", "gpt-6.1-terra",
		"gpt-5.6-sol", "claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2", "grok-4.7"} {
		if !IsVisionModel(m) {
			t.Errorf("%s should accept images", m)
		}
	}
	for _, m := range []string{"gpt-image-2", "gpt-3.5-turbo", "grok-imagine-image"} {
		if IsVisionModel(m) {
			t.Errorf("%s should not be treated as a vision chat model", m)
		}
	}
	if !IsImageEditModel("gpt-image-2.6-sunburst") || IsImageEditModel("grok-imagine-image") || IsImageEditModel("gpt-6-sol") {
		t.Error("image edit models")
	}
}
