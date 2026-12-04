package globals

import "testing"

func TestModelFamiliesCoverNewVersions(t *testing.T) {
	for _, m := range []string{"claude-sonnet-5-5", "claude-mythos-5-2", "claude-sonnet-6", "grok-4.6", "grok-4.20", "gemini-5-flash", "gpt-7-sol"} {
		if !IsVisionModel(m) {
			t.Errorf("%s reads images", m)
		}
	}
	for _, m := range []string{"claude-opus-6", "claude-haiku-5-5", "claude-sonnet-5-5"} {
		if !IsReasoningModel(m) {
			t.Errorf("%s thinks by default", m)
		}
	}
	gens := map[string]int{"claude-sonnet-5-5": 5, "claude-opus-4-8": 4, "claude-3-5-haiku": 3, "claude-sonnet-6": 6, "claude-fable-5-2": 0, "gpt-6.2-sol": 0}
	for m, want := range gens {
		if got := ClaudeGeneration(m); got != want {
			t.Errorf("%s generation %d, want %d", m, got, want)
		}
	}
}
