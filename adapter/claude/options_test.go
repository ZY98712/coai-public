package claude

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"encoding/json"
	"strings"
	"testing"
)

func TestClaudeOptions(t *testing.T) {
	c := NewChatInstance("http://up", "k")
	no := false
	props := toolProps(t, []globals.Message{{Role: globals.System, Content: "sys"}, {Role: globals.User, Content: "hi"}}, true, nil)
	props.Stop = []string{"Observation:", "  "}
	props.ResponseFormat = map[string]interface{}{"type": "json_schema", "json_schema": map[string]interface{}{"name": "r", "schema": map[string]interface{}{"type": "object"}}}
	props.ParallelToolCalls = &no
	out := body(t, c.GetChatBody(props, true))
	if seq := out["stop_sequences"].([]interface{}); len(seq) != 1 || seq[0] != "Observation:" {
		t.Fatalf("stop_sequences: %v", out["stop_sequences"])
	}
	system := out["system"].([]interface{})[0].(map[string]interface{})["text"].(string)
	if !strings.HasPrefix(system, "sys\n\n") || !strings.Contains(system, `{"type":"object"}`) {
		t.Fatalf("system: %q", system)
	}
	if choice := out["tool_choice"].(map[string]interface{}); choice["disable_parallel_tool_use"] != true || choice["type"] != "auto" {
		t.Fatalf("tool_choice: %v", choice)
	}
}

func chatProps(model string, messages ...globals.Message) *adaptercommon.ChatProps {
	return &adaptercommon.ChatProps{Model: model, Message: messages}
}

func TestConversationCacheOnlyWhenReused(t *testing.T) {
	c := NewChatInstance("http://up", "k")
	long := strings.Repeat("background ", 600)
	turn := func(n string) []globals.Message {
		return []globals.Message{{Role: globals.User, Content: long}, {Role: globals.Assistant, Content: "ok"}, {Role: globals.User, Content: n}}
	}
	encode := func(b *ChatBody) string { data, _ := json.Marshal(b); return string(data) }

	if got := encode(c.GetChatBody(chatProps("claude-haiku-5-5", turn("q1")...), true)); strings.Contains(got, "cache_control") {
		t.Fatal("first sight: no cache")
	}
	got := encode(c.GetChatBody(chatProps("claude-haiku-5-5", turn("q2")...), true))
	if strings.Count(got, "cache_control") != 1 || !strings.Contains(got, `"text":"q2"`) {
		t.Fatalf("next turn: one breakpoint on the last message: %s", got[len(got)-200:])
	}

	// a long system prompt sent again is cached on its own
	sys := globals.Message{Role: globals.System, Content: strings.Repeat("rules ", 900)}
	c.GetChatBody(chatProps("claude-haiku-5-5", sys, globals.Message{Role: globals.User, Content: "a"}), true)
	again := body(t, c.GetChatBody(chatProps("claude-haiku-5-5", sys, globals.Message{Role: globals.User, Content: "b"}), true))
	if _, blocks := again["system"].([]interface{}); !blocks {
		t.Fatalf("repeated long system prompt must be cached: %T", again["system"])
	}
}

func TestPDFBecomesDocumentBlock(t *testing.T) {
	c := NewChatInstance("http://up", "k")
	msg := globals.Message{Role: globals.User, Content: "What is in it?", Files: []globals.FileContent{{Filename: "a.pdf", MediaType: "application/pdf", Data: "JVBERi0="}}}
	for _, withTools := range []bool{false, true} {
		props := toolProps(t, []globals.Message{msg}, withTools, nil)
		props.Model = "claude-haiku-5-5"
		out := body(t, c.GetChatBody(props, true))
		blocks := out["messages"].([]interface{})[0].(map[string]interface{})["content"].([]interface{})
		doc := blocks[0].(map[string]interface{})
		src := doc["source"].(map[string]interface{})
		if doc["type"] != "document" || doc["title"] != "a.pdf" || src["media_type"] != "application/pdf" || src["data"] != "JVBERi0=" {
			t.Fatalf("tools=%v document: %v", withTools, doc)
		}
		if last := blocks[len(blocks)-1].(map[string]interface{}); last["text"] != "What is in it?" {
			t.Fatalf("tools=%v text after the document: %v", withTools, blocks)
		}
	}
}

func TestAgentPreviousStepBreakpoint(t *testing.T) {
	c := NewChatInstance("http://up", "k")
	out := body(t, c.GetChatBody(toolProps(t, agentHistory(), true, nil), true))
	data, _ := json.Marshal(out)
	if n := strings.Count(string(data), "cache_control"); n != 4 {
		t.Fatalf("an agent request uses all four breakpoints (tools, system, previous step, last): %d\n%s", n, data)
	}
	first := out["messages"].([]interface{})[0].(map[string]interface{})["content"].([]interface{})
	if first[len(first)-1].(map[string]interface{})["cache_control"] == nil {
		t.Fatal("the previous user message carries a breakpoint")
	}
	if strings.Contains(string(data), `"ttl"`) {
		t.Fatal("no hour-long cache without a pause")
	}
}

func TestKnowledgeTurnCachesBeforeThePassages(t *testing.T) {
	c := NewChatInstance("http://up", "k")
	long := strings.Repeat("background ", 600)
	turn := func(q string) *adaptercommon.ChatProps {
		props := chatProps("claude-sonnet-5-5", globals.Message{Role: globals.User, Content: long}, globals.Message{Role: globals.Assistant, Content: "ok"},
			globals.Message{Role: globals.User, Content: "[知识库资料] passages\n\n[用户的问题]\n" + q})
		props.Knowledge = true
		return props
	}
	c.GetChatBody(turn("q1"), true)
	out := body(t, c.GetChatBody(turn("q2"), true))
	messages := out["messages"].([]interface{})
	data, _ := json.Marshal(messages)
	if strings.Count(string(data), "cache_control") != 1 {
		t.Fatalf("one breakpoint: %s", data)
	}
	answer := messages[1].(map[string]interface{})["content"].([]interface{})
	if answer[len(answer)-1].(map[string]interface{})["cache_control"] == nil {
		t.Fatalf("the breakpoint is on the answer before the passages: %s", data)
	}
	if last, _ := json.Marshal(messages[2]); strings.Contains(string(last), "cache_control") {
		t.Fatalf("the message with the passages is not cached: %s", data)
	}
}

func TestThinkingStrengthBecomesEffort(t *testing.T) {
	c := NewChatInstance("http://up", "k")
	effort := func(model string, reasoning *string) interface{} {
		props := chatProps(model, globals.Message{Role: globals.User, Content: "hi"})
		props.ReasoningEffort = reasoning
		out := body(t, c.GetChatBody(props, true))
		if cfg, ok := out["output_config"].(map[string]interface{}); ok {
			return cfg["effort"]
		}
		return nil
	}
	s := func(v string) *string { return &v }
	cases := []struct {
		model     string
		reasoning *string
		want      interface{}
	}{
		{"claude-sonnet-5-5", s("low"), "low"}, // 省钱 (and the voice call)
		{"claude-haiku-5-5", s("low"), "low"},
		{"claude-opus-5-5", s("high"), "high"}, // 深度
		{"claude-fable-5-2", s("minimal"), "low"},
		{"claude-opus-4-6", s("xhigh"), "high"},
		{"claude-sonnet-5-5", nil, nil},        // 标准: the model's default
		{"claude-haiku-4-5", s("low"), nil},    // takes no effort
		{"claude-sonnet-5-5", s("weird"), nil}, // unknown value
	}
	for _, tc := range cases {
		if got := effort(tc.model, tc.reasoning); got != tc.want {
			t.Fatalf("%s %v: effort %v, want %v", tc.model, tc.reasoning, got, tc.want)
		}
	}
}

// No limit from the caller (the website sends none): a streamed request
// gets the model's maximum, so thinking cannot use up the answer.
func TestReplyLimitWithoutSetting(t *testing.T) {
	c := NewChatInstance("http://up", "k")
	limit := func(model string, max *int, stream bool, tools bool) int {
		props := chatProps(model, globals.Message{Role: globals.User, Content: "hi"})
		props.MaxTokens = max
		if tools {
			props = toolProps(t, []globals.Message{{Role: globals.User, Content: "hi"}}, true, nil)
			props.Model = model
			props.MaxTokens = max
		}
		return c.GetChatBody(props, stream).MaxTokens
	}
	two := 2000
	cases := []struct {
		model  string
		max    *int
		stream bool
		tools  bool
		want   int
	}{
		{"claude-sonnet-5-5", nil, true, false, 128000},
		{"claude-opus-5-5", nil, true, false, 128000},
		{"claude-haiku-5-5", nil, true, true, 128000}, // tools: not lowered to 8192
		{"claude-sonnet-5-5", nil, false, false, 32000},
		{"claude-sonnet-5-5", &two, true, false, 2000}, // a client's own limit is kept
		{"claude-haiku-4-5", nil, true, false, 64000},
		{"claude-3-5-haiku", nil, true, false, 4096},
		{"claude-3-5-haiku", nil, true, true, 8192},
	}
	for _, tc := range cases {
		if got := limit(tc.model, tc.max, tc.stream, tc.tools); got != tc.want {
			t.Fatalf("%s max=%v stream=%v tools=%v: %d, want %d", tc.model, tc.max, tc.stream, tc.tools, got, tc.want)
		}
	}
}
