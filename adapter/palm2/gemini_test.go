package palm2

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"encoding/json"
	"strings"
	"testing"
)

func TestGeminiBody(t *testing.T) {
	c := &ChatInstance{Endpoint: "https://g", ApiKey: "AIza-secret"}
	body := c.GetGeminiChatBody(&adaptercommon.ChatProps{Model: "gemini-4-neon", Message: []globals.Message{
		{Role: globals.System, Content: "你是翻译"},
		{Role: globals.Assistant, Content: "你好"},
		{Role: globals.User, Content: "hi"},
	}})
	data, _ := json.Marshal(body)
	text := string(data)
	if body.SystemInstruction == nil || *body.SystemInstruction.Parts[0].Text != "你是翻译" {
		t.Fatalf("system: %s", text)
	}
	if len(body.Contents) != 3 || body.Contents[0].Role != GeminiUserType || strings.Contains(text, `"text":""`) {
		t.Fatalf("contents: %s", text)
	}
	if strings.Contains(c.GetChatEndpoint("gemini-4-neon", true), "AIza") || c.headers()["x-goog-api-key"] != "AIza-secret" {
		t.Fatal("the key goes in a header")
	}
	u := (&GeminiUsage{PromptTokenCount: 1000, CandidatesTokenCount: 200, ThoughtsTokenCount: 300, CachedContentTokenCount: 800}).tokenUsage()
	if *u.InputTokens != 1000 || *u.OutputTokens != 500 || *u.CacheReadTokens != 800 {
		t.Fatalf("usage: %+v", u)
	}
}
