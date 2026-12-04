package manager

import (
	"chat/globals"
	"chat/utils"
	"encoding/json"
	"strings"
	"testing"
)

func estimateTokens(t *testing.T, raw string) int {
	t.Helper()
	var b strings.Builder
	collectText(json.RawMessage(raw), &b)
	return utils.NumTokensFromMessages([]globals.Message{{Role: globals.User, Content: b.String()}}, "gpt-6.1-sol", true)
}

func TestHoldEstimateCountsImagesToolsAndReasoning(t *testing.T) {
	base64 := strings.Repeat("QUJD", 50000) // 200k characters of image data

	// an image counts as the fixed estimate, not as its base64 text
	img := estimateTokens(t, `[{"type":"input_image","image_url":"data:image/png;base64,`+base64+`"}]`)
	if img < utils.EstimatedImageTokens || img > utils.EstimatedImageTokens+20 {
		t.Fatalf("responses input image: %d tokens", img)
	}
	anth := estimateTokens(t, `[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`+base64+`"}}]`)
	if anth < utils.EstimatedImageTokens || anth > utils.EstimatedImageTokens+30 {
		t.Fatalf("anthropic image: %d tokens", anth)
	}

	// encrypted reasoning: about one token per 8 characters
	blob := strings.Repeat("gAAAAABn", 8000) // 64000 characters
	enc := estimateTokens(t, `[{"type":"reasoning","encrypted_content":"`+blob+`"}]`)
	if enc < 7000 || enc > 9000 {
		t.Fatalf("encrypted reasoning of 64000 characters: %d tokens (want about 8000)", enc)
	}

	// thinking signatures are not counted
	if sig := estimateTokens(t, `[{"type":"thinking","thinking":"","signature":"`+blob+`"}]`); sig > 10 {
		t.Fatalf("signature counted: %d", sig)
	}

	// tool definitions are text
	tools := `[{"type":"function","name":"shell","description":"` + strings.Repeat("Run a shell command and return its output. ", 200) + `","parameters":{"type":"object"}}]`
	if n := estimateTokens(t, tools); n < 1500 {
		t.Fatalf("tool definitions: %d tokens", n)
	}
}

func TestWithToolsForEstimate(t *testing.T) {
	msgs := []globals.Message{{Role: "user", Content: "hi"}}
	if out := withToolsForEstimate(msgs, nil); len(out) != 1 {
		t.Fatal("no tools, no change")
	}
	tools := globals.FunctionTools{{Type: "function"}}
	out := withToolsForEstimate(msgs, &tools)
	if len(out) != 2 || len(msgs) != 1 || !strings.Contains(out[1].Content, "function") {
		t.Fatalf("tools added for the estimate only: %+v", out)
	}
}

func TestReasoningModels(t *testing.T) {
	// Claude 5 models think by default (adaptive thinking), like GPT-5/6
	for _, m := range []string{"gpt-6-luna", "gpt-5.6-sol", "o3-mini", "grok-4.7", "claude-sonnet-5-5", "claude-opus-5-5", "claude-haiku-5-5", "claude-fable-5-2"} {
		if !globals.IsReasoningModel(m) {
			t.Errorf("%s reasons", m)
		}
	}
	for _, m := range []string{"gpt-4o-mini", "gpt-image-2.6-sunburst", "claude-haiku-4-5", "claude-sonnet-4-5"} {
		if globals.IsReasoningModel(m) {
			t.Errorf("%s does not think by default", m)
		}
	}
}

func TestBillingNote(t *testing.T) {
	note := billingNote(5.2, 1.36, 18.64)
	if note != "\n\n> 本次扣费 1.36 点（生成前预冻结 5.20 点，已退回 3.84 点），当前余额 18.64 点" {
		t.Fatalf("note: %q", note)
	}
	if over := billingNote(2, 3, 10); !strings.Contains(over, "超出部分已按实际用量扣除") {
		t.Fatalf("charge above the hold: %q", over)
	}
	msgs := []globals.Message{
		{Role: "user", Content: "你好"},
		{Role: "assistant", Content: "你好！" + note},
		{Role: "user", Content: "再说一遍 > 本次扣费 1 点"},
	}
	out := stripBillingNotes(msgs)
	if out[1].Content != "你好！" || out[2].Content != "再说一遍 > 本次扣费 1 点" {
		t.Fatalf("only notes on assistant replies are removed: %+v", out)
	}
}
