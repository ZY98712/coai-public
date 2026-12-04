package manager

import (
	"encoding/json"
	"testing"
)

// 19.71: the reply may not cost more than the balance: max_tokens is
// lowered (never raised); a fixed thinking budget is lowered with it.
func TestCapAnthropicMaxTokens(t *testing.T) {
	read := func(body []byte) (max int, budget int) {
		var m struct {
			MaxTokens int `json:"max_tokens"`
			Thinking  struct {
				BudgetTokens int `json:"budget_tokens"`
			} `json:"thinking"`
		}
		if err := json.Unmarshal(body, &m); err != nil {
			t.Fatal(err)
		}
		return m.MaxTokens, m.Thinking.BudgetTokens
	}
	ptr := func(v int) *int { return &v }

	body := []byte(`{"model":"claude-sonnet-5-5","max_tokens":32000,"messages":[{"role":"user","content":"hi"}]}`)
	if max, _ := read(capAnthropicMaxTokens(body, ptr(32000), 5000)); max != 5000 {
		t.Fatalf("lowered to %d", max)
	}
	if max, _ := read(capAnthropicMaxTokens(body, ptr(32000), 64000)); max != 32000 {
		t.Fatalf("a higher limit must not raise it: %d", max)
	}
	withBudget := []byte(`{"model":"claude-opus-4-6","max_tokens":32000,"thinking":{"type":"enabled","budget_tokens":16000},"messages":[]}`)
	if max, budget := read(capAnthropicMaxTokens(withBudget, ptr(32000), 8000)); max != 8000 || budget != 7999 {
		t.Fatalf("budget not lowered with it: %d / %d", max, budget)
	}
	// a budget cannot go under 1024: the request is left as it was
	if max, budget := read(capAnthropicMaxTokens(withBudget, ptr(32000), 900)); max != 32000 || budget != 16000 {
		t.Fatalf("must be left alone: %d / %d", max, budget)
	}
	// other fields are kept as they were
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(capAnthropicMaxTokens(body, ptr(32000), 100), &fields)
	if string(fields["messages"]) != `[{"role":"user","content":"hi"}]` || string(fields["model"]) != `"claude-sonnet-5-5"` {
		t.Fatalf("fields changed: %s", fields)
	}
}
