package openai

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"encoding/json"
	"strings"
	"testing"
)

func TestGeminiEndpoint(t *testing.T) {
	props := &adaptercommon.ChatProps{Model: "gemini-3.8-flash"}
	for _, endpoint := range []string{
		"https://generativelanguage.googleapis.com",
		"https://generativelanguage.googleapis.com/",
		"https://generativelanguage.googleapis.com/v1beta/openai/",
		"https://generativelanguage.googleapis.com/v1beta/openai",
		"https://generativelanguage.googleapis.com/v1",
	} {
		if got := NewChatInstance(endpoint, "k").GetChatEndpoint(props); got != "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions" {
			t.Fatalf("%s -> %s", endpoint, got)
		}
	}
	if got := NewChatInstance("https://api.openai.com", "k").GetChatEndpoint(props); got != "https://api.openai.com/v1/chat/completions" {
		t.Fatalf("other hosts unchanged: %s", got)
	}
}

func TestGeminiRequestBody(t *testing.T) {
	temp, topP, penalty, max := float32(0.6), float32(1), float32(0), 2000
	yes := true
	effort := "none"
	tools := globals.FunctionTools{{Type: "function", Function: globals.ToolFunction{Name: "weather"}}}
	props := &adaptercommon.ChatProps{Model: "gemini-4-carbon", Message: []globals.Message{{Role: globals.User, Content: "hi"}},
		Temperature: &temp, TopP: &topP, PresencePenalty: &penalty, FrequencyPenalty: &penalty, MaxTokens: &max,
		Stop: []string{"END"}, ReasoningEffort: &effort, Tools: &tools, ParallelToolCalls: &yes}
	data, _ := json.Marshal(NewChatInstance("https://generativelanguage.googleapis.com", "k").GetChatBody(props, true))
	got := string(data)
	for _, want := range []string{`"stream_options":{"include_usage":true}`, `"max_tokens":2000`, `"stop":["END"]`, `"reasoning_effort":"low"`, `"tools":[`} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %s: %s", want, got)
		}
	}
	for _, unwanted := range []string{"temperature", "top_p", "presence_penalty", "frequency_penalty", "parallel_tool_calls", "prompt_cache_key", "max_completion_tokens"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("%s is not sent to Gemini: %s", unwanted, got)
		}
	}

	for in, want := range map[string]string{"low": "low", "high": "high", "xhigh": "high", "medium": "medium", "minimal": "low", "none": "low", "bogus": ""} {
		e := in
		got := geminiEffort("gemini-3.8-flash", &e)
		if (want == "" && got != nil) || (want != "" && (got == nil || *got != want)) {
			t.Fatalf("%s -> %v", in, got)
		}
	}
	e := "xhigh"
	if got := geminiEffort("gemini-4-neon", &e); got == nil || *got != "xhigh" {
		t.Fatal("xhigh where the model has it")
	}
}

func TestGeminiThoughtSignatureRoundTrip(t *testing.T) {
	// a tool call as Gemini returns it, with the signature it needs back
	raw := `[{"id":"call_1","type":"function","function":{"name":"weather","arguments":"{}"},"extra_content":{"google":{"thought_signature":"c2ln"}}}]`
	var calls globals.ToolCalls
	if err := json.Unmarshal([]byte(raw), &calls); err != nil {
		t.Fatal(err)
	}
	props := &adaptercommon.ChatProps{Model: "gemini-3.8-flash", Message: []globals.Message{
		{Role: globals.User, Content: "weather?"},
		{Role: globals.Assistant, ToolCalls: &calls},
		{Role: globals.Tool, Content: "sunny", ToolCallId: &calls[0].Id},
	}}
	data, _ := json.Marshal(NewChatInstance("https://generativelanguage.googleapis.com", "k").GetChatBody(props, false))
	if !strings.Contains(string(data), `"extra_content":{"google":{"thought_signature":"c2ln"}}`) {
		t.Fatalf("the signature goes back to Gemini: %s", data)
	}
}

func TestGeminiUsageWithThoughts(t *testing.T) {
	// thoughts counted in total_tokens but outside completion_tokens
	prompt, completion, total, cached := 1000, 200, 1700, 600
	u := ResponseUsage{PromptTokens: &prompt, CompletionTokens: &completion, TotalTokens: &total}
	u.PromptDetails.CachedTokens = &cached
	n := u.normalized()
	if *n.OutputTokens != 700 || *n.CacheReadTokens != 600 {
		t.Fatalf("thoughts billed as output, cache reads kept: %+v", n)
	}
}

func TestGeminiStreamKeepsSignature(t *testing.T) {
	c := NewChatInstance("https://generativelanguage.googleapis.com", "k")
	line := `{"id":"x","object":"chat.completion.chunk","model":"gemini-3.8-flash","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"weather","arguments":"{}"},"extra_content":{"google":{"thought_signature":"c2ln"}}}]},"finish_reason":"tool_calls"}]}`
	chunk, err := c.ProcessLine(line, false)
	if err != nil || chunk == nil || chunk.ToolCall == nil || len(*chunk.ToolCall) != 1 {
		t.Fatalf("chunk: %+v %v", chunk, err)
	}
	data, _ := json.Marshal(*chunk.ToolCall)
	if !strings.Contains(string(data), `"extra_content":{"google":{"thought_signature":"c2ln"}}`) {
		t.Fatalf("the signature is kept for the client: %s", data)
	}
}
