package manager

import (
	"encoding/json"
	"strings"
	"testing"

	"chat/globals"
)

// Requests as current OpenAI-compatible clients send them.
func TestRelayFormReadsClientOptions(t *testing.T) {
	var form RelayForm
	body := `{"model":"m","messages":[{"role":"developer","content":"be brief"},{"role":"user","content":"hi"}],
	  "tools":[{"type":"function","function":{"name":"x","parameters":{"type":"object"}}}],"tool_choice":"required",
	  "max_completion_tokens":321,"stop":["Observation:",""],"response_format":{"type":"json_object"},
	  "reasoning_effort":"low","parallel_tool_calls":false}`
	if err := json.Unmarshal([]byte(body), &form); err != nil {
		t.Fatal(err)
	}
	if form.Tools == nil || form.ToolChoice == nil || *form.ToolChoice != "required" {
		t.Fatalf("tools/tool_choice: %v %v", form.Tools, form.ToolChoice)
	}
	if form.MaxCompletionTokens == nil || *form.MaxCompletionTokens != 321 || form.ReasoningEffort == nil ||
		form.ParallelToolCalls == nil || *form.ParallelToolCalls || form.ResponseFormat == nil {
		t.Fatalf("options: %+v", form)
	}
	if got := stopList(form.Stop); len(got) != 1 || got[0] != "Observation:" {
		t.Fatalf("stop: %v", got)
	}
	if got := stopList("END"); len(got) != 1 || got[0] != "END" {
		t.Fatalf("stop string: %v", got)
	}
	messages := transform(form.Messages)
	if messages[0].Role != globals.System {
		t.Fatalf("developer must become system: %q", messages[0].Role)
	}
}

func TestAddPromptCacheMultiTurnOnlyWhenReused(t *testing.T) {
	long := strings.Repeat("context ", 800)
	turn := func(extra string) string {
		return `{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"` + long + `"},{"role":"assistant","content":"ok"},{"role":"user","content":"` + extra + `"}]}`
	}
	first := addPromptCache([]byte(turn("next 1")), false)
	if strings.Contains(string(first), "cache_control") {
		t.Fatal("a conversation seen for the first time is not cached")
	}
	second := addPromptCache([]byte(turn("next 2")), false)
	if !strings.Contains(string(second), `"cache_control"`) {
		t.Fatal("the next turn of the same conversation must be cached")
	}
	// a sliding window changes how the conversation starts: never cached
	slid := `{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"` + long + ` other"},{"role":"assistant","content":"ok"},{"role":"user","content":"x"}]}`
	if strings.Contains(string(addPromptCache([]byte(slid), false)), "cache_control") {
		t.Fatal("a new conversation start is not cached")
	}
	// short conversations are not worth it even when repeated
	short := `{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"a"},{"role":"assistant","content":"b"},{"role":"user","content":"c"}]}`
	addPromptCache([]byte(short), false)
	if strings.Contains(string(addPromptCache([]byte(short), false)), "cache_control") {
		t.Fatal("short prompts are not cached")
	}
}

func TestResponsesCacheKey(t *testing.T) {
	out := addResponsesCacheKey([]byte(`{"model":"gpt-6.2-sol","instructions":"x","input":[{"role":"user","content":"hi"},{"role":"assistant","content":"yo"}]}`))
	var fields map[string]interface{}
	json.Unmarshal(out, &fields)
	key, _ := fields["prompt_cache_key"].(string)
	if !strings.HasPrefix(key, "coai-") {
		t.Fatalf("key: %v", fields)
	}
	// the next turn (same start) gets the same key
	out2 := addResponsesCacheKey([]byte(`{"model":"gpt-6.2-sol","instructions":"x","input":[{"role":"user","content":"hi"},{"role":"assistant","content":"yo"},{"role":"user","content":"more"}]}`))
	json.Unmarshal(out2, &fields)
	if fields["prompt_cache_key"] != key {
		t.Fatalf("keys differ: %v vs %v", fields["prompt_cache_key"], key)
	}
	own := `{"model":"m","prompt_cache_key":"codex-1","input":"hi"}`
	if got := string(addResponsesCacheKey([]byte(own))); got != own {
		t.Fatalf("a client's own key must be kept: %s", got)
	}
	if !isOfficialOpenAI("https://api.openai.com/v1") || isOfficialOpenAI("https://relay.example.com") {
		t.Fatal("official endpoint check")
	}
}
