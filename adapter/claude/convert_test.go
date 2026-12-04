package claude

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"testing"
)

func TestConversationStartingWithAnAnswer(t *testing.T) {
	got := convertMessages([]globals.Message{
		{Role: globals.System, Content: "preset"},
		{Role: globals.Assistant, Content: "你好，我是翻译助手"},
		{Role: globals.User, Content: "hello"},
		{Role: globals.User, Content: "world"},
	})
	if len(got) != 3 || got[0].Role != globals.User || got[1].Role != globals.Assistant || got[1].Content != "你好，我是翻译助手" {
		t.Fatalf("%+v", got)
	}
	if got[2].Content != "hello\n\nworld" {
		t.Fatalf("merged: %q", got[2].Content)
	}
	c := &ChatInstance{}
	prompt := c.GetSystemPrompt(&adaptercommon.ChatProps{Message: []globals.Message{
		{Role: globals.System, Content: "a"}, {Role: globals.System, Content: "b"}, {Role: globals.User, Content: "x"},
	}})
	if prompt != "a\n\nb" {
		t.Fatalf("system: %q", prompt)
	}
}
