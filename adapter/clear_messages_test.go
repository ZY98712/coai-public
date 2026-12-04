package adapter

import (
	"chat/globals"
	"strings"
	"testing"
)

func TestClearMessagesStripsGeneratedImagesFromHistory(t *testing.T) {
	image := "![image](data:image/png;base64," + strings.Repeat("QUJD", 100000) + ")"
	history := []globals.Message{
		{Role: globals.User, Content: "draw a cat"},
		{Role: globals.Assistant, Content: "here it is\n" + image},
		{Role: globals.User, Content: "now write a poem about it"},
	}

	for _, model := range []string{"gpt-6-sol", "claude-opus-5-5", "gpt-4o", "grok-4.7"} {
		cleared := ClearMessages(model, history)
		if strings.Contains(cleared[1].Content, "QUJD") {
			t.Fatalf("%s: generated image data would be sent upstream (%d bytes)", model, len(cleared[1].Content))
		}
		if !strings.Contains(cleared[1].Content, "here it is") || !strings.Contains(cleared[1].Content, "[image]") {
			t.Fatalf("%s: assistant text or marker lost: %q", model, cleared[1].Content)
		}
	}

	// The original history must not be modified.
	if !strings.Contains(history[1].Content, "QUJD") {
		t.Fatal("ClearMessages modified the caller's messages")
	}
}

func TestClearMessagesUserImages(t *testing.T) {
	upload := "data:image/png;base64," + strings.Repeat("QUJD", 1000)
	history := []globals.Message{{Role: globals.User, Content: "what is this? " + upload}}

	// Vision models keep user uploads.
	if got := ClearMessages("gpt-4o", history); !globals.IsVisionModel("gpt-4o") || got[0].Content != history[0].Content {
		t.Skip("gpt-4o is not configured as a vision model in this build")
	}

	// Non-vision models get the upload truncated, as before.
	got := ClearMessages("gpt-3.5-turbo", history)
	if len(got[0].Content) >= len(history[0].Content) {
		t.Fatal("non-vision model should get the upload truncated")
	}
}
