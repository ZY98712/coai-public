package claude

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"chat/utils"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const weatherTools = `[{"type":"function","function":{"name":"get_weather","description":"Weather for a city",
  "parameters":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"],"additionalProperties":false}}},
 {"type":"function","function":{"name":"now","description":"Current time","parameters":{"type":"object"}}}]`

func toolProps(t *testing.T, messages []globals.Message, withTools bool, choice interface{}) *adaptercommon.ChatProps {
	t.Helper()
	props := &adaptercommon.ChatProps{Model: "claude-sonnet-5-5", Message: messages}
	if withTools {
		var tools globals.FunctionTools
		if err := json.Unmarshal([]byte(weatherTools), &tools); err != nil {
			t.Fatal(err)
		}
		props.Tools = &tools
	}
	if choice != nil {
		props.ToolChoice = &choice
	}
	return props
}

func body(t *testing.T, b *ChatBody) map[string]interface{} {
	t.Helper()
	data, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]interface{}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func agentHistory() []globals.Message {
	callID, otherID := "call_abc", "call.def:1" // the second id has characters Claude rejects
	return []globals.Message{
		{Role: globals.System, Content: "You are an agent."},
		{Role: globals.User, Content: "Weather in Beijing, and the time?"},
		{Role: globals.Assistant, Content: "", ToolCalls: &globals.ToolCalls{
			{Id: callID, Type: "function", Function: globals.ToolCallFunction{Name: "get_weather", Arguments: `{"city":"Beijing"}`}},
			{Id: otherID, Type: "function", Function: globals.ToolCallFunction{Name: "now", Arguments: ""}},
		}},
		{Role: globals.Tool, ToolCallId: &callID, Content: "sunny, 25C"},
		{Role: globals.Tool, ToolCallId: &otherID, Content: "10:00"},
		{Role: globals.User, Content: "Thanks, summarise."},
	}
}

func TestToolRequestUsesClaudeBlocks(t *testing.T) {
	c := NewChatInstance("http://up", "k")
	out := body(t, c.GetChatBody(toolProps(t, agentHistory(), true, "required"), true))

	// prompt caching: the system prompt becomes a cached text block
	system := out["system"].([]interface{})[0].(map[string]interface{})
	// "required" on a model that thinks by default: the tool is asked for
	// in the system prompt (Anthropic refuses a forced tool with thinking)
	if system["text"] != "You are an agent.\n\nIn this turn you must answer by calling one of the provided tools." || system["cache_control"].(map[string]interface{})["type"] != "ephemeral" ||
		out["max_tokens"] != float64(128000) { // no limit given: the model maximum (at least toolTokens)
		t.Fatalf("system/max_tokens: %v %v", out["system"], out["max_tokens"])
	}
	tools := out["tools"].([]interface{})
	first := tools[0].(map[string]interface{})
	schema := first["input_schema"].(map[string]interface{})
	if first["name"] != "get_weather" || schema["type"] != "object" || schema["additionalProperties"] != false ||
		schema["required"].([]interface{})[0] != "city" {
		t.Fatalf("tool: %v", first)
	}
	if props := tools[1].(map[string]interface{})["input_schema"].(map[string]interface{})["properties"]; props == nil {
		t.Fatal("a tool without properties needs an empty properties object")
	}
	if first["cache_control"] != nil || tools[1].(map[string]interface{})["cache_control"] == nil {
		t.Fatal("the cache breakpoint goes after the last tool only")
	}
	if choice := out["tool_choice"].(map[string]interface{}); choice["type"] != "auto" {
		t.Fatalf("tool_choice: %v", choice)
	}
	older := toolProps(t, agentHistory(), true, "required")
	older.Model = "claude-sonnet-4-5"
	if choice := body(t, c.GetChatBody(older, true))["tool_choice"].(map[string]interface{}); choice["type"] != "any" {
		t.Fatalf("an older model keeps the forced choice: %v", choice)
	}

	msgs := out["messages"].([]interface{})
	if len(msgs) != 3 {
		t.Fatalf("want user, assistant, user; got %d: %v", len(msgs), msgs)
	}
	assistant := msgs[1].(map[string]interface{})
	blocks := assistant["content"].([]interface{})
	if assistant["role"] != "assistant" || len(blocks) != 2 {
		t.Fatalf("assistant: %v", assistant)
	}
	use := blocks[0].(map[string]interface{})
	if use["type"] != "tool_use" || use["id"] != "call_abc" || use["name"] != "get_weather" ||
		use["input"].(map[string]interface{})["city"] != "Beijing" {
		t.Fatalf("tool_use: %v", use)
	}
	empty := blocks[1].(map[string]interface{})
	if empty["id"] != "call_def_1" || empty["input"] == nil || len(empty["input"].(map[string]interface{})) != 0 {
		t.Fatalf("a call without arguments needs input {} and a valid id: %v", empty)
	}

	user := msgs[2].(map[string]interface{})["content"].([]interface{})
	if len(user) != 3 {
		t.Fatalf("user blocks: %v", user)
	}
	r0, r1, text := user[0].(map[string]interface{}), user[1].(map[string]interface{}), user[2].(map[string]interface{})
	if r0["type"] != "tool_result" || r0["tool_use_id"] != "call_abc" || r0["content"] != "sunny, 25C" ||
		r1["tool_use_id"] != "call_def_1" || text["type"] != "text" || text["text"] != "Thanks, summarise." {
		t.Fatalf("tool results must come first, ids must match: %v", user)
	}
	if text["cache_control"] == nil || r0["cache_control"] != nil || use["cache_control"] != nil {
		t.Fatalf("the conversation breakpoint goes on the last block only: %v", user)
	}
}

func TestToolChoiceMapping(t *testing.T) {
	cases := map[string]interface{}{
		"auto": "auto", "none": "none", "required": "any",
	}
	for in, want := range cases {
		var v interface{} = in
		got := convertToolChoice(&v).(map[string]string)
		if got["type"] != want {
			t.Errorf("%s -> %v", in, got)
		}
	}
	var named interface{} = map[string]interface{}{"type": "function", "function": map[string]interface{}{"name": "now"}}
	if got := convertToolChoice(&named).(map[string]string); got["type"] != "tool" || got["name"] != "now" {
		t.Errorf("named: %v", got)
	}
	if convertToolChoice(nil) != nil {
		t.Error("no choice must send none")
	}
}

func TestToolHistoryWithoutToolsBecomesText(t *testing.T) {
	c := NewChatInstance("http://up", "k")
	out := body(t, c.GetChatBody(toolProps(t, agentHistory(), false, nil), true))
	if out["system"] != "You are an agent." {
		t.Fatalf("requests without tools are not cached: %v", out["system"])
	}
	if _, ok := out["tools"]; ok {
		t.Fatal("no tools were offered")
	}
	data, _ := json.Marshal(out["messages"])
	if strings.Contains(string(data), "tool_use") || strings.Contains(string(data), "tool_result") {
		t.Fatalf("tool blocks without tools: %s", data)
	}
	if !strings.Contains(string(data), "[tool call] get_weather") || !strings.Contains(string(data), "[tool result] sunny") {
		t.Fatalf("history lost: %s", data)
	}
}

func TestPlainChatUnchanged(t *testing.T) {
	c := NewChatInstance("http://up", "k")
	props := toolProps(t, []globals.Message{{Role: globals.User, Content: "hi"}, {Role: globals.Assistant, Content: "hello"}, {Role: globals.User, Content: "bye"}}, false, nil)
	out := body(t, c.GetChatBody(props, true))
	if out["max_tokens"] != float64(128000) { // no limit given: the model maximum
		t.Fatalf("max_tokens: %v", out["max_tokens"])
	}
	if strings.Contains(fmt.Sprint(out), "cache_control") {
		t.Fatal("plain chats are not cached")
	}
	data, _ := json.Marshal(out["messages"])
	// claude-sonnet-5-5 sees images, so user text goes in a text block (as before)
	if string(data) != `[{"content":[{"text":"hi","type":"text"}],"role":"user"},{"content":"hello","role":"assistant"},{"content":[{"text":"bye","type":"text"}],"role":"user"}]` {
		t.Fatalf("messages: %s", data)
	}
}

type freeCharge struct{}

func (freeCharge) GetType() string           { return globals.NonBilling }
func (freeCharge) GetModels() []string       { return nil }
func (freeCharge) GetInput() float32         { return 0 }
func (freeCharge) GetOutput() float32        { return 0 }
func (freeCharge) SupportAnonymous() bool    { return false }
func (freeCharge) IsBilling() bool           { return false }
func (freeCharge) IsBillingType(string) bool { return false }
func (freeCharge) GetLimit() float32         { return 0 }

func streamEvent(t *testing.T, raw string) *ChatStreamResponse {
	t.Helper()
	var e ChatStreamResponse
	if err := json.Unmarshal([]byte(raw), &e); err != nil {
		t.Fatal(err)
	}
	return &e
}

func TestToolStreamBecomesToolCalls(t *testing.T) {
	events := []string{
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Checking."}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{}}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":""}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"city\": "}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"Beijing\"}"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_2","name":"now","input":{}}}`,
		`{"type":"content_block_stop","index":2}`,
	}
	s := newToolStream()
	buffer := utils.NewBuffer("claude-sonnet-5-5", []globals.Message{{Role: globals.User, Content: "x"}}, freeCharge{})
	var deltas []globals.ToolCall
	for _, raw := range events {
		chunk := s.process(streamEvent(t, raw))
		if strings.Contains(raw, `"text_delta"`) || strings.Contains(raw, `"type":"text"`) || raw == `{"type":"content_block_stop","index":0}` {
			if chunk != nil {
				t.Fatalf("text events are not tool events: %s", raw)
			}
			continue
		}
		if chunk == nil {
			t.Fatalf("tool event ignored: %s", raw)
		}
		buffer.WriteChunk(chunk)
		if chunk.ToolCall != nil {
			deltas = append(deltas, *chunk.ToolCall...)
		}
	}

	if len(deltas) != 5 || deltas[0].Id != "toolu_1" || deltas[0].Type != "function" || *deltas[0].Index != 0 ||
		deltas[1].Id != "" || *deltas[1].Index != 0 || *deltas[3].Index != 1 || deltas[4].Function.Arguments != "{}" {
		t.Fatalf("deltas: %+v", deltas)
	}
	data, _ := json.Marshal(deltas[1])
	if strings.Contains(string(data), `"id"`) || strings.Contains(string(data), `"type"`) {
		t.Fatalf("argument pieces must not carry empty id/type: %s", data)
	}

	calls := buffer.GetToolCalls()
	if calls == nil || len(*calls) != 2 {
		t.Fatalf("calls: %+v", calls)
	}
	if got := (*calls)[0]; got.Id != "toolu_1" || got.Function.Name != "get_weather" || got.Function.Arguments != `{"city": "Beijing"}` {
		t.Fatalf("first call: %+v", got)
	}
	if got := (*calls)[1]; got.Id != "toolu_2" || got.Function.Arguments != "{}" {
		t.Fatalf("second call: %+v", got)
	}
}

func TestToolParametersKeepExtraKeywords(t *testing.T) {
	in := `{"type":"object","properties":{"a":{"$ref":"#/$defs/A"}},"required":["a"],"additionalProperties":false,"$defs":{"A":{"type":"string"}}}`
	var p globals.ToolParameters
	if err := json.Unmarshal([]byte(in), &p); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(p)
	var got, want map[string]interface{}
	json.Unmarshal(out, &got)
	json.Unmarshal([]byte(in), &want)
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("round trip:\n got %s\nwant %s", g, w)
	}
}
