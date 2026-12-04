package payment

import (
	"chat/channel"
	"testing"

	"github.com/spf13/viper"
)

// 19.85: the cards also show Claude Sonnet (same price as GPT-6.2) and the
// dearest model, Claude Fable.
func TestPlanUsageExamples(t *testing.T) {
	old := channel.ChargeInstance
	t.Cleanup(func() { channel.ChargeInstance = old; viper.Set("charge", nil) })
	viper.Set("charge", []map[string]interface{}{
		{"id": 1, "type": "token-billing", "models": []string{"gpt-6.2-sol", "claude-sonnet-5-5"}, "input": 0.2544, "output": 1.272},
		{"id": 2, "type": "token-billing", "models": []string{"claude-fable-5-2"}, "input": 1.0176, "output": 5.088},
		{"id": 3, "type": "times-billing", "models": []string{"grok-imagine-image"}, "input": 0, "output": 2.544},
	})
	channel.ChargeInstance = channel.NewChargeManager()
	e := PlanUsageExamples()
	near := func(a, b float64) bool { return a-b < 0.001 && b-a < 0.001 }
	if e.ChatModel != "gpt-6.2-sol" || !near(e.ChatPoints, 1.5264) {
		t.Fatalf("chat: %+v", e)
	}
	if e.AltModel != "claude-sonnet-5-5" || !near(e.AltPoints, e.ChatPoints) {
		t.Fatalf("alt: %+v", e)
	}
	if e.TopModel != "claude-fable-5-2" || !near(e.TopPoints, 6.1056) {
		t.Fatalf("top: %+v", e)
	}
	// 1820 points: about 1190 turns of GPT-6.2, about 290 of Fable
	if int(1820/e.ChatPoints) != 1192 || int(1820/e.TopPoints) != 298 {
		t.Fatalf("turns: %v %v", 1820/e.ChatPoints, 1820/e.TopPoints)
	}
	if e.ImageModel != "grok-imagine-image" || !near(e.ImagePoints, 2.544) {
		t.Fatalf("image: %+v", e)
	}
}
