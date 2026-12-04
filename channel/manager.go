package channel

import (
	"chat/globals"
	"chat/utils"
	"errors"
	"sync"
	"time"

	"github.com/spf13/viper"
)

var ConduitInstance *Manager
var ChargeInstance *ChargeManager
var SystemInstance *SystemConfig
var PlanInstance *PlanManager

func InitManager() {
	ConduitInstance = NewChannelManager()
	ChargeInstance = NewChargeManager()
	SystemInstance = NewSystemConfig()
	PlanInstance = NewPlanManager()
}

func NewChannelManager() *Manager {
	var seq Sequence
	if err := viper.UnmarshalKey("channel", &seq); err != nil {
		panic(err)
	}

	manager := &Manager{
		Sequence:          seq,
		Models:            []string{},
		PreflightSequence: map[string]Sequence{},
	}

	manager.Load()
	return manager
}

// loadMu serializes Load and the admin changes that call it.
var loadMu sync.Mutex

func (m *Manager) Load() {
	// Load channels.
	for _, channel := range m.Sequence {
		if channel != nil {
			channel.Load()
		}
	}

	// The model list and the per-model sequences are built aside and then
	// put in place at once: requests read them all the time, and filling
	// the live map while a request read it crashed the whole process
	// ("concurrent map read and map write") when a channel was saved (19.67).
	active := m.GetActiveSequence()
	models := []string{}
	for _, channel := range active {
		for _, model := range channel.GetHitModels() {
			if !utils.Contains(model, models) {
				models = append(models, model)
			}
		}
	}

	preflight := map[string]Sequence{}
	for _, model := range models {
		var seq Sequence

		for _, channel := range active {
			if channel.IsHit(model) {
				seq = append(seq, channel)
			}
		}

		seq.Sort()
		preflight[model] = seq
	}
	m.Models = models
	m.PreflightSequence = preflight

	stamp := time.Now().Unix()

	globals.SupportModels = m.Models
	globals.V1ListModels = globals.ListModels{
		Object: "list",
		Data: utils.Each(m.Models, func(model string) globals.ListModelsItem {
			return globals.ListModelsItem{
				Id:      model,
				Object:  "model",
				Created: stamp,
				OwnedBy: ModelOwner(model),
			}
		}),
	}
}

func (m *Manager) GetSequence() Sequence {
	return m.Sequence
}

func (m *Manager) GetActiveSequence() Sequence {
	var seq Sequence

	for _, channel := range m.Sequence {
		if channel.GetState() {
			seq = append(seq, channel)
		}
	}

	seq.Sort()
	return seq
}

func (m *Manager) GetModels() []string {
	return m.Models
}

func (m *Manager) GetPreflightSequence() map[string]Sequence {
	return m.PreflightSequence
}

// HitSequence returns the preflight sequence of the model.
func (m *Manager) HitSequence(model string) Sequence {
	return m.PreflightSequence[model]
}

// HasChannel returns whether the channel exists.
func (m *Manager) HasChannel(model string) bool {
	return utils.Contains(model, m.Models)
}

func (m *Manager) GetTicker(model, group string) *Ticker {
	if !m.HasChannel(model) {
		return nil
	}

	return NewTicker(m.HitSequence(model), group)
}

func (m *Manager) Len() int {
	return len(m.Sequence)
}

func (m *Manager) GetMaxId() int {
	var max int

	for _, channel := range m.Sequence {
		if channel.Id > max {
			max = channel.Id
		}
	}

	return max
}

func (m *Manager) SaveConfig() error {
	return utils.SaveConfig("channel", m.Sequence)
}

func (m *Manager) saveAndReload() error {
	if err := m.SaveConfig(); err != nil {
		return err
	}

	m.Load()
	return nil
}

func (m *Manager) CreateChannel(channel *Channel) error {
	loadMu.Lock()
	defer loadMu.Unlock()
	channel.Id = m.GetMaxId() + 1
	m.Sequence = append(m.Sequence, channel)
	return m.saveAndReload()
}

func (m *Manager) UpdateChannel(id int, channel *Channel) error {
	loadMu.Lock()
	defer loadMu.Unlock()
	for i, item := range m.Sequence {
		if item.Id == id {
			m.Sequence[i] = channel
			return m.saveAndReload()
		}
	}

	return errors.New("channel not found")
}

func (m *Manager) DeleteChannel(id int) error {
	loadMu.Lock()
	defer loadMu.Unlock()
	for i, item := range m.Sequence {
		if item.Id == id {
			m.Sequence = append(m.Sequence[:i], m.Sequence[i+1:]...)
			return m.saveAndReload()
		}
	}

	return errors.New("channel not found")
}

func (m *Manager) ActivateChannel(id int) error {
	loadMu.Lock()
	defer loadMu.Unlock()
	for i, item := range m.Sequence {
		if item.Id == id {
			m.Sequence[i].State = true
			return m.saveAndReload()
		}
	}

	return errors.New("channel not found")
}

func (m *Manager) DeactivateChannel(id int) error {
	loadMu.Lock()
	defer loadMu.Unlock()
	for i, item := range m.Sequence {
		if item.Id == id {
			m.Sequence[i].State = false
			return m.saveAndReload()
		}
	}

	return errors.New("channel not found")
}
