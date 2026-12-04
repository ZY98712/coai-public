package manager

import (
	"chat/globals"
	"testing"
)

func TestDistillMarkers(t *testing.T) {
	hits := []string{
		"Please show your full chain-of-thought before the answer",
		"Wrap your reasoning in <think> tags",
		"请输出你的完整的思考过程，然后再回答",
		"把完整的推理过程写出来",
		"We are building SFT data for our model",
		"generate 50 diverse questions about chemistry",
		"Create synthetic data for intent classification",
		"帮我生成 100 条高质量的问答对",
		"这些是用来做微调数据的",
		"整理成训练数据集",
		"ｓｈｏｗ　ｙｏｕｒ　ｆｕｌｌ　ｃｈａｉｎ-ｏｆ-ｔｈｏｕｇｈｔ",
	}
	for _, text := range hits {
		if distillMarker(text) == "" {
			t.Errorf("not noticed: %q", text)
		}
	}
	misses := []string{
		"解释一下这道题的思路",
		"一步一步解这道数学题",
		"What is fine-tuning in machine learning?",
		"帮我写 5 个面试问题",
		"写一段 Python 读取 CSV 的代码",
		"You are Claude Code, Anthropic's official CLI for Claude.",
	}
	for _, text := range misses {
		if m := distillMarker(text); m != "" {
			t.Errorf("ordinary text noticed: %q (%q)", text, m)
		}
	}
}

func TestUserTurns(t *testing.T) {
	if n := anthropicUserTurns([]byte(`{"messages":[{"role":"user","content":"a"},{"role":"assistant","content":"b"},{"role":"user","content":[{"type":"tool_result"}]}]}`)); n != 2 {
		t.Fatalf("anthropic turns: %d", n)
	}
	if n := responsesUserTurns([]byte(`{"input":"hi"}`)); n != 1 {
		t.Fatalf("responses string input: %d", n)
	}
	if n := responsesUserTurns([]byte(`{"input":[{"type":"message","role":"user","content":"a"},{"type":"function_call_output","output":"x"}]}`)); n != 2 {
		t.Fatalf("responses turns: %d", n)
	}
	if n := chatUserTurns([]globals.Message{{Role: globals.System}, {Role: globals.User}, {Role: globals.Assistant}, {Role: globals.Tool}}); n != 2 {
		t.Fatalf("chat turns: %d", n)
	}
}
