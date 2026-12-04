package openai

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"encoding/json"
	"strings"
	"testing"
)

func TestOpenAIRequestOptions(t *testing.T) {
	effort := "low"
	yes := true
	tools := globals.FunctionTools{{Type: "function", Function: globals.ToolFunction{Name: "x"}}}
	props := &adaptercommon.ChatProps{Model: "gpt-6.2-sol", Message: []globals.Message{{Role: globals.System, Content: "s"}, {Role: globals.User, Content: "hi"}},
		Stop: []string{"END"}, ReasoningEffort: &effort, ParallelToolCalls: &yes, ResponseFormat: map[string]interface{}{"type": "json_object"}}

	official := NewChatInstance("https://api.openai.com", "k")
	data, _ := json.Marshal(official.GetChatBody(props, true))
	got := string(data)
	if !strings.Contains(got, `"prompt_cache_key":"coai-`) || !strings.Contains(got, `"reasoning_effort":"low"`) ||
		!strings.Contains(got, `"response_format":{"type":"json_object"}`) {
		t.Fatalf("official body: %s", got)
	}
	if strings.Contains(got, `"stop"`) || strings.Contains(got, "parallel_tool_calls") {
		t.Fatalf("stop is dropped for reasoning models, parallel_tool_calls needs tools: %s", got)
	}
	props.Tools = &tools
	data, _ = json.Marshal(official.GetChatBody(props, true))
	if !strings.Contains(string(data), `"parallel_tool_calls":true`) {
		t.Fatalf("parallel_tool_calls with tools: %s", data)
	}
	// GPT-6 refuses tools with reasoning on chat completions
	if !strings.Contains(string(data), `"reasoning_effort":"none"`) {
		t.Fatalf("tool requests to GPT-6 need reasoning_effort none: %s", data)
	}
	props.ReasoningEffort = nil
	data, _ = json.Marshal(official.GetChatBody(props, true))
	if !strings.Contains(string(data), `"reasoning_effort":"none"`) {
		t.Fatalf("also when the client set none: %s", data)
	}
	props.ReasoningEffort = &effort

	relay := NewChatInstance("https://relay.example.com", "k")
	data, _ = json.Marshal(relay.GetChatBody(props, true))
	if strings.Contains(string(data), "prompt_cache_key") {
		t.Fatalf("other APIs get no prompt_cache_key: %s", data)
	}

	// the same conversation keeps its key from turn to turn
	k1 := conversationCacheKey(props)
	props.Message = append(props.Message, globals.Message{Role: globals.Assistant, Content: "yo"}, globals.Message{Role: globals.User, Content: "more"})
	if conversationCacheKey(props) != k1 {
		t.Fatal("key changed between turns")
	}
}

func TestPDFBecomesFilePart(t *testing.T) {
	msg := globals.Message{Role: globals.User, Content: "What is in it?", Files: []globals.FileContent{{Filename: "a.pdf", MediaType: "application/pdf", Data: "JVBERi0="}}}
	for _, model := range []string{"gpt-6.2-sol", "some-text-only-model"} {
		props := &adaptercommon.ChatProps{Model: model, Message: []globals.Message{{Role: globals.System, Content: "s"}, msg}}
		data, _ := json.Marshal(formatMessages(props))
		got := string(data)
		if !strings.Contains(got, `{"type":"file","file":{"filename":"a.pdf","file_data":"data:application/pdf;base64,JVBERi0="}}`) ||
			!strings.Contains(got, `"text":"What is in it?"`) {
			t.Fatalf("%s: %s", model, got)
		}
	}
}
