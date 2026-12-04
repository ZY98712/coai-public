package adapter

import (
	"chat/globals"
	"strings"
	"testing"
)

func genImage(tag string) string {
	return "data:image/png;base64," + tag + strings.Repeat("QUJD", 2000)
}

func carryHistory() []globals.Message {
	return []globals.Message{
		{Role: globals.User, Content: "draw a cat"},
		{Role: globals.Assistant, Content: "cat\n![image](" + genImage("AAAA") + ")"},
		{Role: globals.User, Content: "draw a dog"},
		{Role: globals.Assistant, Content: "dog\n![image](" + genImage("BBBB") + ")"},
		{Role: globals.User, Content: "draw a bird"},
		{Role: globals.Assistant, Content: "bird\n![image](" + genImage("CCCC") + ")"},
		{Role: globals.User, Content: "what is in the last two pictures?"},
	}
}

func TestVisionModelsSeeTheLatestGeneratedImages(t *testing.T) {
	history := carryHistory()
	got := ClearMessages("gpt-6-sol", history)

	for _, i := range []int{1, 3, 5} {
		if strings.Contains(got[i].Content, "QUJD") || !strings.Contains(got[i].Content, "[image]") {
			t.Fatalf("assistant message %d still carries image data or lost the marker", i)
		}
	}
	if strings.Contains(got[2].Content, "QUJD") {
		t.Fatal("the oldest image (cat) should not be carried")
	}
	// dog -> attached to the user message after it, bird -> the last one.
	if !strings.Contains(got[4].Content, globals.CarriedImageNote) || !strings.Contains(got[4].Content, genImage("BBBB")) {
		t.Fatalf("dog image not attached to the following user message: %.80q", got[4].Content)
	}
	if !strings.Contains(got[6].Content, genImage("CCCC")) || strings.Contains(got[6].Content, genImage("BBBB")) {
		t.Fatal("bird image should be attached to the last user message only")
	}
	if !strings.HasPrefix(got[6].Content, "what is in the last two pictures?") {
		t.Fatal("user text must come first")
	}
	if strings.Contains(history[6].Content, "QUJD") {
		t.Fatal("ClearMessages modified the caller's messages")
	}
}

func TestImageEditModelsGetOnlyTheLatestImage(t *testing.T) {
	got := ClearMessages("gpt-image-2", carryHistory())
	if !strings.Contains(got[6].Content, genImage("CCCC")) {
		t.Fatal("the latest image should be attached for editing")
	}
	if strings.Contains(got[4].Content, "QUJD") {
		t.Fatal("only one image should be carried for image models")
	}
}

func TestTextModelsDoNotGetImages(t *testing.T) {
	got := ClearMessages("gpt-3.5-turbo", carryHistory())
	for i, m := range got {
		if strings.Contains(m.Content, "QUJD") || strings.Contains(m.Content, globals.CarriedImageNote) {
			t.Fatalf("message %d: a text-only model received image data", i)
		}
	}
}

func TestImageWithoutLaterUserMessageIsNotCarried(t *testing.T) {
	history := carryHistory()[:6] // ends with the bird image
	got := ClearMessages("gpt-6-sol", history)
	if strings.Contains(got[4].Content, genImage("CCCC")) {
		t.Fatal("the bird image has no later user message and must not move backwards")
	}
	if !strings.Contains(got[4].Content, genImage("BBBB")) || !strings.Contains(got[2].Content, genImage("AAAA")) {
		t.Fatal("the two latest images that have a later user message should be carried")
	}
}

func TestStoredImageUrlsAreCarried(t *testing.T) {
	history := []globals.Message{
		{Role: globals.User, Content: "draw"},
		{Role: globals.Assistant, Content: "![image](https://chat.example.com/attachments/abc.png)"},
		{Role: globals.User, Content: "describe it"},
	}
	got := ClearMessages("claude-haiku-5-5", history)
	if !strings.Contains(got[2].Content, "https://chat.example.com/attachments/abc.png") {
		t.Fatalf("stored image url not carried: %q", got[2].Content)
	}
}

// An image model edits the latest image even if other messages came between
// it and the request (for example a question answered with a note).
func TestImageEditModelsGetTheImageOnTheLatestMessage(t *testing.T) {
	history := []globals.Message{
		{Role: globals.User, Content: "draw a cat"},
		{Role: globals.Assistant, Content: "![image](" + genImage("AAAA") + ")"},
		{Role: globals.User, Content: "what is in it?"},
		{Role: globals.Assistant, Content: "This is an image model..."},
		{Role: globals.User, Content: "make the background blue"},
	}
	got := ClearMessages("gpt-image-2", history)
	if !strings.Contains(got[4].Content, genImage("AAAA")) {
		t.Fatal("the cat should be attached to the latest message for editing")
	}
	if strings.Contains(got[2].Content, "QUJD") {
		t.Fatal("the image should not also be attached to the earlier question")
	}
	// Vision models keep the image next to where it appeared.
	got = ClearMessages("gpt-6-sol", history)
	if !strings.Contains(got[2].Content, genImage("AAAA")) || strings.Contains(got[4].Content, "QUJD") {
		t.Fatal("vision models attach the image to the user message right after it")
	}
}

func TestOversizedImagesAreNotCarried(t *testing.T) {
	huge := "data:image/png;base64," + strings.Repeat("QUJD", maxCarriedImageChars/4+1)
	history := []globals.Message{
		{Role: globals.User, Content: "draw"},
		{Role: globals.Assistant, Content: "![image](" + genImage("AAAA") + ")"},
		{Role: globals.User, Content: "again"},
		{Role: globals.Assistant, Content: "![image](" + huge + ")"},
		{Role: globals.User, Content: "what do you see?"},
	}
	got := ClearMessages("claude-sonnet-5-5", history)
	if strings.Contains(got[4].Content, "QUJD") || !strings.Contains(got[3].Content, "[image]") {
		t.Fatal("an oversized image must not be attached")
	}
	if !strings.Contains(got[2].Content, genImage("AAAA")) {
		t.Fatal("smaller images are still carried")
	}
}

func TestVideoModelsAnimateTheLatestImage(t *testing.T) {
	history := []globals.Message{
		{Role: globals.User, Content: "draw a cat"},
		{Role: globals.Assistant, Content: "![image](" + genImage("AAAA") + ")"},
		{Role: globals.User, Content: "make it run"},
	}
	got := ClearMessages("grok-imagine-video-1.5", history)
	if !strings.Contains(got[2].Content, genImage("AAAA")) {
		t.Fatal("the latest image should go to the video model to animate")
	}

	// A generated video is not carried to a vision model as an image.
	history = []globals.Message{
		{Role: globals.User, Content: "make a video"},
		{Role: globals.Assistant, Content: "![video](https://chat.example.com/v1/videos/req-1/content)"},
		{Role: globals.User, Content: "what happens in it?"},
	}
	got = ClearMessages("gpt-6-sol", history)
	if strings.Contains(got[2].Content, globals.CarriedImageNote) {
		t.Fatalf("a video must not be attached as an image: %q", got[2].Content)
	}
}
