package channel

import (
	"testing"
	"time"
)

func TestScheduledPriceChange(t *testing.T) {
	saved, _, _ := useFakeChargeStore(t)
	old := PriceChanges
	t.Cleanup(func() { PriceChanges = old })
	at := pacificMidnight("2026-12-01")
	PriceChanges = []PriceChange{
		{Model: "gemini-4-carbon", At: at, BeforeInput: 2, BeforeOutput: 10, AfterInput: 4, AfterOutput: 20},
		{Model: "gemini-4-argon", At: at, BeforeInput: 2, BeforeOutput: 10, AfterInput: 4, AfterOutput: 20},
		{Model: "gemini-3.8-flash", At: at, BeforeInput: 0.75, BeforeOutput: 3.75, AfterInput: 1.5, AfterOutput: 7.5},
	}
	if at.Format(time.RFC3339) != "2026-12-01T08:00:00Z" {
		t.Fatalf("midnight Pacific: %s", at)
	}
	m := newChargeManagerFromSequence(ChargeSequence{
		tokenRule(1, 0.2544, 1.272, "gemini-4-carbon", "gemini-4-argon", "claude-sonnet-5-5"),
		tokenRule(2, 0.5, 2, "gemini-3.8-flash"), // set by hand: left alone
	})

	if models, _ := m.ApplyPriceChanges(at.Add(-time.Minute)); len(models) != 0 || len(*saved) != 0 {
		t.Fatalf("not before the time: %v", models)
	}
	models, err := m.ApplyPriceChanges(at.Add(time.Minute))
	if err != nil || len(models) != 2 {
		t.Fatalf("both Gemini 4 models move: %v %v", models, err)
	}
	for _, model := range []string{"gemini-4-carbon", "gemini-4-argon"} {
		if c := m.GetCharge(model); !samePrice(c.Input, 0.5088) || !samePrice(c.Output, 2.544) {
			t.Fatalf("%s: %+v", model, c)
		}
	}
	if c := m.GetCharge("claude-sonnet-5-5"); !samePrice(c.Input, 0.2544) || !samePrice(c.Output, 1.272) {
		t.Fatalf("the model sharing the rule keeps its price: %+v", c)
	}
	if c := m.GetCharge("gemini-3.8-flash"); c.Input != 0.5 {
		t.Fatalf("a price set by hand is not changed: %+v", c)
	}
	// once done, nothing more to do
	n := len(*saved)
	if models, _ := m.ApplyPriceChanges(at.Add(2 * time.Hour)); len(models) != 0 || len(*saved) != n {
		t.Fatalf("applied once: %v", models)
	}
}

// 19.71: the watcher wakes at the next change, not up to an hour later.
func TestNextPriceCheckWakesOnTime(t *testing.T) {
	now := time.Date(2026, 12, 1, 7, 50, 0, 0, time.UTC)
	changes := []PriceChange{{At: time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)}, {At: time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC)}}
	if got := nextPriceCheck(changes, now); got != 10*time.Minute+time.Second {
		t.Fatalf("wait %v, want 10m1s", got)
	}
	if got := nextPriceCheck(changes, now.Add(20*time.Minute)); got != time.Hour {
		t.Fatalf("no change within an hour: wait %v", got)
	}
}
