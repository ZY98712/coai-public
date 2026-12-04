package manager

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAddPromptCacheMarksAgentRequests(t *testing.T) {
	in := `{"model":"claude-opus-5-5","max_tokens":100,"system":"You are an agent.",
	  "tools":[{"name":"a","input_schema":{"type":"object"}},{"name":"b","input_schema":{"type":"object"}}],
	  "messages":[{"role":"user","content":"hi"},{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"a","input":{}}]},
	  {"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}],"stream":true}`
	var out map[string]interface{}
	if err := json.Unmarshal(addPromptCache([]byte(in), false), &out); err != nil {
		t.Fatal(err)
	}
	tools := out["tools"].([]interface{})
	if tools[0].(map[string]interface{})["cache_control"] != nil || tools[1].(map[string]interface{})["cache_control"] == nil {
		t.Fatalf("tools: %v", tools)
	}
	system := out["system"].([]interface{})[0].(map[string]interface{})
	if system["text"] != "You are an agent." || system["cache_control"] == nil {
		t.Fatalf("system: %v", out["system"])
	}
	msgs := out["messages"].([]interface{})
	last := msgs[2].(map[string]interface{})["content"].([]interface{})[0].(map[string]interface{})
	if last["cache_control"] == nil || last["tool_use_id"] != "t1" {
		t.Fatalf("last message: %v", last)
	}
	if strings.Contains(mustJSON(msgs[1]), "cache_control") || out["stream"] != true || out["max_tokens"] != float64(100) {
		t.Fatalf("other fields changed: %v", out)
	}

	// a string as the last message becomes a cached text block
	in2 := `{"tools":[{"name":"a","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"hello"}]}`
	if got := string(addPromptCache([]byte(in2), false)); !strings.Contains(got, `"content":[{"cache_control":{"type":"ephemeral"},"text":"hello","type":"text"}]`) {
		t.Fatalf("string content: %s", got)
	}
}

func TestAddPromptCacheLeavesOthersAlone(t *testing.T) {
	for _, in := range []string{
		`{"messages":[{"role":"user","content":"hi"}]}`,                                                                     // plain chat: no tools
		`{"tools":[{"name":"a"}],"system":[{"type":"text","text":"x","cache_control":{"type":"ephemeral"}}],"messages":[]}`, // marks its own (Claude Code)
		`not json`,
	} {
		if got := string(addPromptCache([]byte(in), false)); got != in {
			t.Errorf("changed %s -> %s", in, got)
		}
	}
}

func mustJSON(v interface{}) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func TestAddPromptCacheAgentPreviousStep(t *testing.T) {
	in := `{"model":"claude-opus-5-5","tools":[{"name":"a","input_schema":{"type":"object"}}],"system":"s",
	  "messages":[{"role":"user","content":"start"},{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"a","input":{}}]},
	  {"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}]}`
	out := string(addPromptCache([]byte(in), true))
	if n := strings.Count(out, "cache_control"); n != 4 {
		t.Fatalf("four breakpoints expected, got %d: %s", n, out)
	}
	if !strings.Contains(out, `"content":[{"cache_control":{"type":"ephemeral"},"text":"start","type":"text"}]`) {
		t.Fatalf("the previous user message must be marked: %s", out)
	}
}

// Computer use (the computer toolset): the request passes unchanged except
// the cache marks, which never go on a toolset entry; what Claude needs
// (toolset_name on the results, the screenshot) is kept.
func TestAddPromptCacheComputerToolset(t *testing.T) {
	in := `{"model":"claude-sonnet-5-5","max_tokens":1024,"system":"Operate the computer.",
	  "tools":[{"type":"computer_toolset_20260801","configs":{"zoom":{"enabled":false}}}],
	  "messages":[{"role":"user","content":"截个屏"},
	  {"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"screenshot","toolset_name":"computer","input":{}}]},
	  {"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","toolset_name":"computer","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}}]}]}]}`
	var out map[string]interface{}
	if err := json.Unmarshal(addPromptCache([]byte(in), false), &out); err != nil {
		t.Fatal(err)
	}
	tool := out["tools"].([]interface{})[0].(map[string]interface{})
	if tool["cache_control"] != nil || tool["type"] != "computer_toolset_20260801" || tool["configs"] == nil || tool["name"] != nil {
		t.Fatalf("the toolset entry is left as it is: %v", tool)
	}
	system := out["system"].([]interface{})[0].(map[string]interface{})
	if system["cache_control"] == nil {
		t.Fatal("the system mark caches the tools before it")
	}
	msgs := out["messages"].([]interface{})
	result := msgs[2].(map[string]interface{})["content"].([]interface{})[0].(map[string]interface{})
	if result["toolset_name"] != "computer" || result["cache_control"] == nil || !strings.Contains(mustJSON(result), "iVBORw0KGgo=") {
		t.Fatalf("tool result: %v", result)
	}
	use := msgs[1].(map[string]interface{})["content"].([]interface{})[0].(map[string]interface{})
	if use["toolset_name"] != "computer" || use["name"] != "screenshot" {
		t.Fatalf("tool use: %v", use)
	}

	// a toolset after a normal tool: the normal tool gets the mark
	in2 := `{"system":"s","tools":[{"name":"a","input_schema":{"type":"object"}},{"type":"mcp_toolset","mcp_server_name":"x"}],"messages":[{"role":"user","content":"hi"}]}`
	var out2 map[string]interface{}
	_ = json.Unmarshal(addPromptCache([]byte(in2), false), &out2)
	tools := out2["tools"].([]interface{})
	if tools[0].(map[string]interface{})["cache_control"] == nil || tools[1].(map[string]interface{})["cache_control"] != nil {
		t.Fatalf("tools: %v", tools)
	}
}
