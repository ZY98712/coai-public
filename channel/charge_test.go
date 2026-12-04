package channel

import (
	"chat/globals"
	"errors"
	"fmt"
	"sync"
	"testing"
)

// useFakeChargeStore replaces config persistence for one test and records
// every sequence that was saved or restored.
func useFakeChargeStore(t *testing.T) (saved *[]ChargeSequence, restored *[]ChargeSequence, failNext *bool) {
	t.Helper()
	oldSave, oldRestore := saveChargeConfig, restoreChargeConfig
	t.Cleanup(func() {
		saveChargeConfig, restoreChargeConfig = oldSave, oldRestore
	})

	var mu sync.Mutex
	s, r, fail := []ChargeSequence{}, []ChargeSequence{}, false
	saveChargeConfig = func(seq ChargeSequence) error {
		mu.Lock()
		defer mu.Unlock()
		if fail {
			fail = false
			return errors.New("disk full")
		}
		s = append(s, seq)
		return nil
	}
	restoreChargeConfig = func(seq ChargeSequence) {
		mu.Lock()
		defer mu.Unlock()
		r = append(r, seq)
	}
	return &s, &r, &fail
}

func tokenRule(id int, input, output float32, models ...string) *Charge {
	return &Charge{
		Id:     id,
		Type:   globals.TokenBilling,
		Models: models,
		Input:  input,
		Output: output,
	}
}

func assertPrice(t *testing.T, m *ChargeManager, model string, input, output float32) {
	t.Helper()
	c := m.GetCharge(model)
	if c.IsUnsetType() {
		t.Fatalf("model %s: expected a price, got unset", model)
	}
	if c.GetInput() != input || c.GetOutput() != output {
		t.Fatalf("model %s: expected %v/%v, got %v/%v", model, input, output, c.GetInput(), c.GetOutput())
	}
}

func assertUnset(t *testing.T, m *ChargeManager, model string) {
	t.Helper()
	if c := m.GetCharge(model); !c.IsUnsetType() {
		t.Fatalf("model %s: expected unset, got %+v", model, c)
	}
}

func TestAddRuleTakesEffectWithoutRestart(t *testing.T) {
	useFakeChargeStore(t)
	m := newChargeManagerFromSequence(nil)
	assertUnset(t, m, "gpt-4o-mini")

	// the admin page sends id -1 for a new rule
	if err := m.SetRule(*tokenRule(-1, 1, 2, "gpt-4o-mini")); err != nil {
		t.Fatal(err)
	}
	assertPrice(t, m, "gpt-4o-mini", 1, 2)

	if err := m.AddRule(*tokenRule(0, 3, 4, "claude-x")); err != nil {
		t.Fatal(err)
	}
	assertPrice(t, m, "claude-x", 3, 4)

	if got := len(m.ListRules()); got != 2 {
		t.Fatalf("expected 2 rules, got %d", got)
	}
	if m.GetRule(1) == nil || m.GetRule(2) == nil {
		t.Fatal("expected ids 1 and 2 to be assigned")
	}
}

func TestUpdatePriceTakesEffectWithoutRestart(t *testing.T) {
	useFakeChargeStore(t)
	m := newChargeManagerFromSequence(ChargeSequence{tokenRule(1, 1, 2, "gpt-4o-mini")})

	if err := m.SetRule(*tokenRule(1, 5, 6, "gpt-4o-mini")); err != nil {
		t.Fatal(err)
	}
	assertPrice(t, m, "gpt-4o-mini", 5, 6)
}

func TestRenameModelInRule(t *testing.T) {
	useFakeChargeStore(t)
	m := newChargeManagerFromSequence(ChargeSequence{tokenRule(1, 1, 2, "old-model", "kept-model")})

	if err := m.SetRule(*tokenRule(1, 1, 2, "new-model", "kept-model")); err != nil {
		t.Fatal(err)
	}
	assertUnset(t, m, "old-model")
	assertPrice(t, m, "new-model", 1, 2)
	assertPrice(t, m, "kept-model", 1, 2)
}

func TestChangeTypeToNonBilling(t *testing.T) {
	useFakeChargeStore(t)
	m := newChargeManagerFromSequence(ChargeSequence{tokenRule(1, 1, 2, "m")})
	if !m.IsBilling("m") {
		t.Fatal("expected billing")
	}

	if err := m.SetRule(Charge{Id: 1, Type: globals.NonBilling, Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	if m.IsBilling("m") || m.GetCharge("m").IsBilling() {
		t.Fatal("expected non-billing after update")
	}
}

func TestDeleteRuleTakesEffectWithoutRestart(t *testing.T) {
	useFakeChargeStore(t)
	m := newChargeManagerFromSequence(ChargeSequence{
		tokenRule(1, 1, 2, "a"),
		tokenRule(2, 3, 4, "b"),
	})

	if err := m.DeleteRule(1); err != nil {
		t.Fatal(err)
	}
	assertUnset(t, m, "a")
	assertPrice(t, m, "b", 3, 4)
}

func TestDeleteRevealsLaterRuleForSameModel(t *testing.T) {
	useFakeChargeStore(t)
	// the first rule listing a model wins; deleting it must expose the next one
	m := newChargeManagerFromSequence(ChargeSequence{
		tokenRule(1, 1, 2, "a"),
		tokenRule(2, 7, 8, "a"),
	})
	assertPrice(t, m, "a", 1, 2)

	if err := m.DeleteRule(1); err != nil {
		t.Fatal(err)
	}
	assertPrice(t, m, "a", 7, 8)
}

func TestUnknownIdIsAnError(t *testing.T) {
	saved, _, _ := useFakeChargeStore(t)
	m := newChargeManagerFromSequence(ChargeSequence{tokenRule(1, 1, 2, "a")})

	if err := m.SetRule(*tokenRule(99, 5, 5, "a")); err == nil {
		t.Fatal("expected error for unknown id on update")
	}
	if err := m.DeleteRule(99); err == nil {
		t.Fatal("expected error for unknown id on delete")
	}
	if len(*saved) != 0 {
		t.Fatalf("nothing should be saved, got %d saves", len(*saved))
	}
	assertPrice(t, m, "a", 1, 2)
}

func TestSyncWithoutOverwrite(t *testing.T) {
	useFakeChargeStore(t)
	m := newChargeManagerFromSequence(ChargeSequence{tokenRule(1, 1, 2, "a")})

	err := m.SyncRules(ChargeSequence{
		tokenRule(0, 9, 9, "a", "b"),
		tokenRule(0, 8, 8, "b", "c"),
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	assertPrice(t, m, "a", 1, 2) // existing price kept
	assertPrice(t, m, "b", 9, 9) // first incoming rule wins
	assertPrice(t, m, "c", 8, 8)
}

func TestSyncWithOverwrite(t *testing.T) {
	useFakeChargeStore(t)
	m := newChargeManagerFromSequence(ChargeSequence{
		tokenRule(1, 1, 2, "a"),
		tokenRule(2, 3, 4, "b", "c"),
	})

	err := m.SyncRules(ChargeSequence{tokenRule(0, 9, 9, "a", "b")}, true)
	if err != nil {
		t.Fatal(err)
	}
	assertPrice(t, m, "a", 9, 9)
	assertPrice(t, m, "b", 9, 9)
	assertPrice(t, m, "c", 3, 4) // untouched model keeps its old rule

	if m.GetRule(1) != nil {
		t.Fatal("rule 1 only had model a and should be gone")
	}
	if r := m.GetRule(2); r == nil || len(r.Models) != 1 || r.Models[0] != "c" {
		t.Fatalf("rule 2 should only keep model c, got %+v", r)
	}
}

func TestSaveFailureKeepsRunningRules(t *testing.T) {
	saved, restored, failNext := useFakeChargeStore(t)
	m := newChargeManagerFromSequence(ChargeSequence{tokenRule(1, 1, 2, "a")})

	*failNext = true
	if err := m.SetRule(*tokenRule(1, 5, 6, "a")); err == nil {
		t.Fatal("expected save error")
	}
	assertPrice(t, m, "a", 1, 2)

	*failNext = true
	if err := m.SetRule(*tokenRule(-1, 1, 1, "b")); err == nil {
		t.Fatal("expected save error")
	}
	assertUnset(t, m, "b")
	if len(m.ListRules()) != 1 {
		t.Fatal("failed add must not appear in the list")
	}

	if len(*saved) != 0 {
		t.Fatalf("expected no successful saves, got %d", len(*saved))
	}
	if len(*restored) != 2 {
		t.Fatalf("expected the previous rules to be restored twice, got %d", len(*restored))
	}
	if r := (*restored)[0]; len(r) != 1 || r[0].Input != 1 {
		t.Fatalf("restored rules should be the old ones, got %+v", r[0])
	}
}

func TestSavedSequenceMatchesPublishedState(t *testing.T) {
	saved, _, _ := useFakeChargeStore(t)
	m := newChargeManagerFromSequence(nil)

	if err := m.SetRule(*tokenRule(-1, 1, 2, "a")); err != nil {
		t.Fatal(err)
	}
	last := (*saved)[len(*saved)-1]
	if len(last) != 1 || last[0].Id != 1 || last[0].Input != 1 {
		t.Fatalf("unexpected saved rules: %+v", last)
	}

	// mutating what was handed to the config writer must not leak back
	last[0].Input = 100
	assertPrice(t, m, "a", 1, 2)
}

func TestHeldChargeIsStableSnapshot(t *testing.T) {
	useFakeChargeStore(t)
	m := newChargeManagerFromSequence(ChargeSequence{tokenRule(1, 1, 2, "a")})

	held := m.GetCharge("a") // a request that has already started
	if err := m.SetRule(*tokenRule(1, 5, 6, "a")); err != nil {
		t.Fatal(err)
	}

	if held.GetInput() != 1 || held.GetOutput() != 2 {
		t.Fatalf("running request price changed to %v/%v", held.GetInput(), held.GetOutput())
	}
	assertPrice(t, m, "a", 5, 6) // new requests use the new price
}

func TestReturnedValuesAreCopies(t *testing.T) {
	useFakeChargeStore(t)
	m := newChargeManagerFromSequence(ChargeSequence{tokenRule(1, 1, 2, "a")})

	m.GetCharge("a").Input = 100
	m.ListRules()[0].Input = 100
	m.ListRules()[0].Models[0] = "z"
	m.GetRule(1).Input = 100
	m.GetRuleByModel("a").Input = 100
	m.GetModels()["a"].Input = 100

	assertPrice(t, m, "a", 1, 2)
	assertUnset(t, m, "z")
}

func TestInitialIdsAssigned(t *testing.T) {
	m := newChargeManagerFromSequence(ChargeSequence{
		tokenRule(3, 1, 1, "a"),
		nil,
		tokenRule(-1, 2, 2, "b"),
		tokenRule(-1, 3, 3, "c"),
	})
	rules := m.ListRules()
	if len(rules) != 3 {
		t.Fatalf("expected nil dropped, got %d rules", len(rules))
	}
	if rules[1].Id != 4 || rules[2].Id != 5 {
		t.Fatalf("expected ids 4 and 5, got %d and %d", rules[1].Id, rules[2].Id)
	}
}

// Run with -race: billing reads while the admin keeps changing prices.
func TestConcurrentReadsAndWrites(t *testing.T) {
	useFakeChargeStore(t)
	m := newChargeManagerFromSequence(ChargeSequence{tokenRule(1, 1, 1, "a")})

	var wg sync.WaitGroup
	stop := make(chan struct{})

	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				c := m.GetCharge("a")
				// input and output are always written together
				if !c.IsUnsetType() && c.GetInput() != c.GetOutput() {
					t.Errorf("torn read: %v/%v", c.GetInput(), c.GetOutput())
					return
				}
				_ = m.ListRules()
				_ = m.IsBilling("a")
			}
		}()
	}

	var writers sync.WaitGroup
	for w := 0; w < 4; w++ {
		writers.Add(1)
		go func(w int) {
			defer writers.Done()
			for i := 0; i < 200; i++ {
				p := float32(w*1000 + i)
				_ = m.SetRule(*tokenRule(1, p, p, "a"))
				_ = m.SetRule(*tokenRule(-1, p, p, fmt.Sprintf("m-%d-%d", w, i)))
			}
		}(w)
	}
	writers.Wait()
	close(stop)
	wg.Wait()

	if got := len(m.ListRules()); got != 1+4*200 {
		t.Fatalf("expected %d rules, got %d (lost update)", 1+4*200, got)
	}
	ids := map[int]bool{}
	for _, r := range m.ListRules() {
		if ids[r.Id] {
			t.Fatalf("duplicate id %d", r.Id)
		}
		ids[r.Id] = true
	}
}
