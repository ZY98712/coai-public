package channel

import (
	"chat/globals"
	"chat/utils"
	"fmt"

	"github.com/spf13/viper"
)

// chargeState is an immutable snapshot of all charge rules plus the derived
// lookup indexes. A published state is never modified; every write builds a
// new state and swaps it in atomically, so readers (billing) always see a
// sequence and an index that agree with each other.
type chargeState struct {
	sequence         ChargeSequence
	models           map[string]*Charge
	nonBillingModels []string
}

// saveChargeConfig persists the charge rules. It is a variable so tests can
// replace it without touching the real config file.
var saveChargeConfig = func(seq ChargeSequence) error {
	return utils.SaveConfig("charge", seq)
}

// restoreChargeConfig undoes the in-memory viper override left behind by a
// failed save, so a later save of another config key does not write the
// rejected charge rules to disk.
var restoreChargeConfig = func(seq ChargeSequence) {
	viper.Set("charge", seq)
}

func NewChargeManager() *ChargeManager {
	var seq ChargeSequence
	if err := viper.UnmarshalKey("charge", &seq); err != nil {
		panic(err)
	}

	return newChargeManagerFromSequence(seq)
}

func newChargeManagerFromSequence(seq ChargeSequence) *ChargeManager {
	m := &ChargeManager{}
	m.state.Store(buildChargeState(normalizeSequence(seq)))
	return m
}

// normalizeSequence deep-copies the rules, drops nil entries and assigns ids
// to rules that do not have one yet (id == -1).
func normalizeSequence(seq ChargeSequence) ChargeSequence {
	result := make(ChargeSequence, 0, len(seq))
	for _, charge := range seq {
		if charge == nil {
			continue
		}
		result = append(result, charge.clone())
	}

	for _, charge := range result {
		if charge.Id == -1 {
			charge.Id = maxRuleId(result) + 1
		}
	}
	return result
}

func buildChargeState(seq ChargeSequence) *chargeState {
	state := &chargeState{
		sequence:         seq,
		models:           map[string]*Charge{},
		nonBillingModels: []string{},
	}

	// the first rule that lists a model wins
	for _, charge := range seq {
		for _, model := range charge.Models {
			if _, ok := state.models[model]; !ok {
				state.models[model] = charge
			}
		}
	}

	for _, charge := range seq {
		if !charge.IsBilling() {
			state.nonBillingModels = append(state.nonBillingModels, charge.Models...)
		}
	}

	return state
}

func (m *ChargeManager) current() *chargeState {
	return m.state.Load()
}

// mutate applies fn to a private deep copy of the current rules, saves the
// result and only then publishes it. If fn or the save fails, the running
// rules stay exactly as they were.
func (m *ChargeManager) mutate(fn func(seq *ChargeSequence) error) error {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()

	old := m.current()
	working := cloneSequence(old.sequence)
	if err := fn(&working); err != nil {
		return err
	}

	if err := saveChargeConfig(cloneSequence(working)); err != nil {
		restoreChargeConfig(cloneSequence(old.sequence))
		return err
	}

	m.state.Store(buildChargeState(working))
	return nil
}

// Load rebuilds the indexes from the current rules. Writes already keep the
// indexes up to date, so this is only kept for compatibility.
func (m *ChargeManager) Load() {
	m.writeMu.Lock()
	defer m.writeMu.Unlock()
	m.state.Store(buildChargeState(normalizeSequence(m.current().sequence)))
}

// GetModels returns a copy of the model -> rule index.
func (m *ChargeManager) GetModels() map[string]*Charge {
	state := m.current()
	result := make(map[string]*Charge, len(state.models))
	for model, charge := range state.models {
		result[model] = charge.clone()
	}
	return result
}

func (m *ChargeManager) GetNonBillingModels() []string {
	return append([]string{}, m.current().nonBillingModels...)
}

func (m *ChargeManager) IsBilling(model string) bool {
	return !utils.Contains(model, m.current().nonBillingModels)
}

// GetCharge returns a private copy of the rule for the model. A request that
// holds it keeps a stable price even if an administrator changes the rule
// while the request is running; the next request sees the new price.
func (m *ChargeManager) GetCharge(model string) *Charge {
	if charge, ok := m.current().models[model]; ok {
		return charge.clone()
	}
	return &Charge{
		Type:      globals.NonBilling,
		Anonymous: false,
		Unset:     true,
	}
}

func (m *ChargeManager) SaveConfig() error {
	return saveChargeConfig(cloneSequence(m.current().sequence))
}

func (m *ChargeManager) GetMaxId() int {
	return maxRuleId(m.current().sequence)
}

func maxRuleId(seq ChargeSequence) int {
	max := 0
	for _, charge := range seq {
		if charge.Id > max {
			max = charge.Id
		}
	}
	return max
}

func addRule(seq *ChargeSequence, charge *Charge) {
	item := charge.clone()
	item.Id = maxRuleId(*seq) + 1
	*seq = append(*seq, item)
}

func updateRule(seq *ChargeSequence, charge *Charge) error {
	for i, item := range *seq {
		if item.Id == charge.Id {
			(*seq)[i] = charge.clone()
			return nil
		}
	}
	return fmt.Errorf("charge rule not found (id: %d)", charge.Id)
}

func deleteRule(seq *ChargeSequence, id int) error {
	for i, item := range *seq {
		if item.Id == id {
			*seq = append((*seq)[:i:i], (*seq)[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("charge rule not found (id: %d)", id)
}

func ruleByModel(seq ChargeSequence, model string) *Charge {
	for _, item := range seq {
		if item.Contains(model) {
			return item
		}
	}
	return nil
}

func (m *ChargeManager) AddRule(charge Charge) error {
	return m.mutate(func(seq *ChargeSequence) error {
		addRule(seq, &charge)
		return nil
	})
}

func (m *ChargeManager) UpdateRule(charge Charge) error {
	return m.mutate(func(seq *ChargeSequence) error {
		return updateRule(seq, &charge)
	})
}

// SetRule adds the rule when its id is -1 and updates it otherwise.
func (m *ChargeManager) SetRule(charge Charge) error {
	return m.mutate(func(seq *ChargeSequence) error {
		if charge.Id == -1 {
			addRule(seq, &charge)
			return nil
		}
		return updateRule(seq, &charge)
	})
}

func (m *ChargeManager) DeleteRule(id int) error {
	return m.mutate(func(seq *ChargeSequence) error {
		return deleteRule(seq, id)
	})
}

// SyncRules merges a batch of rules. With overwrite, the incoming price wins
// for every listed model; without it, only models that have no rule yet are
// added. The whole batch is applied and saved as one change.
func (m *ChargeManager) SyncRules(charge ChargeSequence, overwrite bool) error {
	return m.mutate(func(seq *ChargeSequence) error {
		for _, item := range charge {
			if item == nil {
				continue
			}
			if overwrite {
				syncRuleWithOverwrite(seq, item)
			} else {
				syncRuleWithoutOverwrite(seq, item)
			}
		}
		return nil
	})
}

func syncRuleWithOverwrite(seq *ChargeSequence, charge *Charge) {
	if len(charge.Models) == 0 {
		return
	}

	for _, model := range charge.GetModels() {
		raw := ruleByModel(*seq, model)
		if raw == nil {
			continue
		}

		if len(raw.Models) == 1 {
			// the rule only contains this model, delete it
			_ = deleteRule(seq, raw.Id)
		} else {
			// the rule contains other models, only remove this model from it
			// (raw belongs to the private working copy, so it is safe to edit)
			raw.Models = utils.Filter(raw.Models, func(m string) bool {
				return m != model
			})
		}
	}

	instance := charge.New("")
	instance.Models = append([]string{}, charge.Models...)
	addRule(seq, instance)
}

func syncRuleWithoutOverwrite(seq *ChargeSequence, charge *Charge) {
	models := utils.Filter(charge.GetModels(), func(model string) bool {
		return ruleByModel(*seq, model) == nil
	})

	if len(models) > 0 {
		instance := charge.clone()
		instance.Models = models
		addRule(seq, instance)
	}
}

// ListRules returns a copy of all rules, safe to serialize or modify.
func (m *ChargeManager) ListRules() ChargeSequence {
	return cloneSequence(m.current().sequence)
}

func (m *ChargeManager) Contains(model string) bool {
	return ruleByModel(m.current().sequence, model) != nil
}

func (m *ChargeManager) GetRule(id int) *Charge {
	for _, item := range m.current().sequence {
		if item.Id == id {
			return item.clone()
		}
	}
	return nil
}

func (m *ChargeManager) GetRuleByModel(model string) *Charge {
	if item := ruleByModel(m.current().sequence, model); item != nil {
		return item.clone()
	}
	return nil
}

func cloneSequence(seq ChargeSequence) ChargeSequence {
	result := make(ChargeSequence, 0, len(seq))
	for _, charge := range seq {
		if charge != nil {
			result = append(result, charge.clone())
		}
	}
	return result
}

func (c *Charge) clone() *Charge {
	item := *c
	if c.Models != nil {
		item.Models = append([]string{}, c.Models...)
	}
	return &item
}

func (c *Charge) IsUnsetType() bool {
	return c.Unset
}

func (c *Charge) GetType() string {
	if c.Type == "" {
		return globals.NonBilling
	}
	return c.Type
}

func (c *Charge) GetModels() []string {
	return c.Models
}

func (c *Charge) GetInput() float32 {
	if c.Input <= 0 {
		return 0
	}
	return c.Input
}

func (c *Charge) GetOutput() float32 {
	if c.Output <= 0 {
		return 0
	}
	return c.Output
}

func (c *Charge) SupportAnonymous() bool {
	return c.Anonymous
}

func (c *Charge) IsBilling() bool {
	return c.GetType() != globals.NonBilling
}

func (c *Charge) IsBillingType(t string) bool {
	return c.GetType() == t
}

func (c *Charge) GetLimit() float32 {
	switch c.GetType() {
	case globals.NonBilling:
		return 0
	case globals.TimesBilling:
		return c.GetOutput()
	case globals.TokenBilling:
		// 1k input tokens + 1k output tokens
		return c.GetInput() + c.GetOutput()
	default:
		return 0
	}
}

func (c *Charge) Contains(model string) bool {
	return utils.Contains(model, c.Models)
}

func (c *Charge) New(model string) *Charge {
	return &Charge{
		Type:      c.Type,
		Models:    []string{model},
		Input:     c.Input,
		Output:    c.Output,
		Anonymous: c.Anonymous,
	}
}
