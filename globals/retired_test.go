package globals

import (
	"strings"
	"testing"
	"time"
)

func TestRetiredModels(t *testing.T) {
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	for _, m := range []string{"gpt-4", "GPT-4", "gpt-4-turbo", "gpt-4-32k", "gpt-3.5-turbo", "chatgpt-4o-latest", "gpt-4o-2024-05-13"} {
		if _, _, ok := RetiredModel(m, now); !ok {
			t.Errorf("%s should be retired on %s", m, now.Format("2006-01-02"))
		}
	}
	for _, m := range []string{"gpt-4o", "gpt-4o-mini", "gpt-4.1", "gpt-5.6-sol", "gpt-6-luna", "gpt-4o-mini-tts", "gpt-image-2", "claude-opus-5-5"} {
		if _, _, ok := RetiredModel(m, now); ok {
			t.Errorf("%s must still be available on %s", m, now.Format("2006-01-02"))
		}
	}
	// GPT-4o retires on its own on 2027-01-14.
	if _, _, ok := RetiredModel("gpt-4o", time.Date(2027, 1, 13, 23, 0, 0, 0, time.UTC)); ok {
		t.Error("gpt-4o works until 2027-01-14")
	}
	if date, repl, ok := RetiredModel("gpt-4o", time.Date(2027, 1, 14, 0, 0, 0, 0, time.UTC)); !ok || date != "2027-01-14" || repl != "gpt-6-luna" {
		t.Errorf("gpt-4o on 2027-01-14: %v %s %s", ok, date, repl)
	}
	// OpenAI's advice for gpt-4 (gpt-5.6-sol) is delisted by the site now,
	// so the message names its replacement instead.
	if err := CheckRetiredModel("gpt-4"); err == nil || !strings.Contains(err.Error(), "gpt-6.2-sol") || !strings.Contains(err.Error(), "已于 2026-10-23") {
		t.Fatalf("error message: %v", err)
	}
	if err := CheckRetiredModel("sora-2"); err == nil || !strings.Contains(err.Error(), "没有替代模型") {
		t.Fatalf("sora-2 (OpenAI Videos API shut down on 2026-09-24): %v", err)
	}
	if CheckRetiredModel("gpt-6.2-sol") != nil {
		t.Fatal("current models are not retired")
	}
}

func TestSiteDelistedModels(t *testing.T) {
	before := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	after := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	cases := map[string]string{
		"gpt-6-sol": "gpt-6.2-sol", "gpt-6.1-sol": "gpt-6.2-sol", "gpt-5.6-sol": "gpt-6.2-sol",
		"gpt-6-astra": "gpt-6.2-astra", "gpt-5.6-terra": "gpt-6.1-terra", "gpt-5.6-luna": "gpt-6-luna",
		"gpt-4o-mini": "gpt-6-luna", "claude-sonnet-5": "claude-sonnet-5-5", "claude-opus-5": "claude-opus-5-5",
		"claude-fable-5-1": "claude-fable-5-2", "claude-haiku-4-5-20251001": "claude-haiku-5-5",
	}
	for model, want := range cases {
		if _, _, ok := RetiredModel(model, before); ok {
			t.Errorf("%s was still offered on 2026-11-17", model)
		}
		date, repl, ok := RetiredModel(model, after)
		if !ok || date != "2026-11-18" || repl != want || !DelistedBySite(model, after) {
			t.Errorf("%s: %v %s %s", model, ok, date, repl)
		}
	}
	err := CheckRetiredModel("claude-sonnet-5")
	if err == nil || !strings.Contains(err.Error(), "已在本站下架") || !strings.Contains(err.Error(), "claude-sonnet-5-5") || strings.Contains(err.Error(), "OpenAI") {
		t.Fatalf("message: %v", err)
	}
	for _, m := range []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra", "gpt-6-luna", "claude-fable-5-2", "claude-opus-5-5",
		"claude-sonnet-5-5", "claude-haiku-5-5", "grok-4.7", "grok-4.3", "gpt-image-2.6-sunburst", "gpt-image-2.6-flare",
		"grok-imagine-image", "grok-imagine-video", "grok-imagine-video-1.5-lite"} {
		if err := CheckRetiredModel(m); err != nil {
			t.Errorf("%s must stay available: %v", m, err)
		}
	}
	if DelistedBySite("gpt-4", after) {
		t.Error("gpt-4 was shut down by OpenAI, not delisted by the site")
	}
}
