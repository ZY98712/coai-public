package manager

import (
	"chat/globals"
	"testing"
)

func TestImageModelQuestion(t *testing.T) {
	image := "\n\n" + globals.CarriedImageNote + "\ndata:image/png;base64,QUJDRA=="
	cases := []struct {
		model, text string
		withImage   bool
		note        bool
	}{
		{"gpt-image-2", "上面那张图里有什么", true, true},
		{"gpt-image-2", "这只猫是什么品种？", true, true},
		{"gpt-image-2", "What is in this picture?", true, true},
		{"gpt-image-2", "描述一下这张图", true, true},
		{"gpt-image-2", "把背景改成蓝色", true, false},
		{"gpt-image-2", "背景能不能换成蓝色？", true, false},
		{"gpt-image-2", "再画一只狗", true, false},
		{"gpt-image-2", "make it a watercolor", true, false},
		{"gpt-image-2", "加一顶帽子", true, false},
		{"gpt-image-2", "一只戴帽子的猫会是什么样子？", false, false}, // no image: draw as before
		{"gpt-6-sol", "上面那张图里有什么", true, false},         // chat models answer themselves
	}
	for _, c := range cases {
		content := c.text
		if c.withImage {
			content += image
		}
		segment := []globals.Message{{Role: globals.User, Content: content}}
		if _, got := imageModelQuestion(c.model, segment); got != c.note {
			t.Errorf("%s %q: note = %v, want %v", c.model, c.text, got, c.note)
		}
	}
}

func TestVideoPrompt(t *testing.T) {
	text, image := videoPrompt("make it run\n\n" + globals.CarriedImageNote + "\ndata:image/png;base64,QUJD")
	if text != "make it run" || image == nil || *image != "data:image/png;base64,QUJD" {
		t.Fatalf("image-to-video: %q %v", text, image)
	}
	if text, image := videoPrompt("a cat running"); text != "a cat running" || image != nil {
		t.Fatalf("text-to-video: %q %v", text, image)
	}
	if *videoSecondsString(nil) != "6" || optionalString(" ") != nil {
		t.Fatal("defaults")
	}
}
