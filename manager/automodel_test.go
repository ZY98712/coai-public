package manager

import (
	"chat/channel"
	"chat/globals"
	"chat/monitor"
	"errors"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func autoTestChannels(t *testing.T, models ...string) {
	t.Helper()
	viper.Set("channel", []map[string]interface{}{
		{"id": 1, "name": "all", "type": "openai", "priority": 0, "weight": 1, "models": models,
			"retry": 1, "secret": "sk-x", "endpoint": "http://127.0.0.1:1", "state": true, "group": []string{}},
	})
	t.Cleanup(func() { viper.Set("channel", nil); channel.InitManager() })
	channel.InitManager()
}

func TestAutoKind(t *testing.T) {
	for text, want := range map[string]string{
		"你好": "simple",
		"帮我写一个 Python 函数，计算斐波那契数列":                                       "code",
		"这段报错怎么解决？\nTraceback (most recent call last):\n  File \"a.py\"": "code",
		"把下面这段话翻译成英文：今天天气很好，我们去公园散步吧。":                                   "writing",
		"帮我写一篇关于春天的作文，800 字左右，要有比喻和拟人":                                   "writing",
		"我最近总是失眠，晚上躺下脑子停不下来，白天又没精神，有什么办法改善吗？":                            "general",
		"```file\n[[main.go]]\npackage main\n```\n\n看看这个文件":              "code",
		"```file\n[[合同.txt]]\n甲方每月付款 3000 元。\n```\n\n这个合同有什么风险":          "general",
		strings.Repeat("资料", 16000) + "\n总结一下":                           "long",
	} {
		if got := autoKindOf(text); got != want {
			t.Errorf("%q: got %s, want %s", text[:min(len(text), 40)], got, want)
		}
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestChooseAutoModel(t *testing.T) {
	autoTestChannels(t, "claude-sonnet-5-5", "gpt-6.2-sol", "gpt-6-luna", "gemini-4-hydrogen", "grok-4.7")

	c := chooseAutoModel("写一个 Go 的 HTTP 服务器", nil, nil)
	if c.Model != "claude-sonnet-5-5" || c.Kind.Key != "code" || c.Kept {
		t.Fatalf("code: %+v", c)
	}
	marker := autoMarkerLine(c)
	if marker != "*自动选择 · 写代码 → claude-sonnet-5-5*\n\n" {
		t.Fatalf("marker: %q", marker)
	}
	history := []globals.Message{
		{Role: globals.User, Content: "写一个 Go 的 HTTP 服务器"},
		{Role: globals.Assistant, Content: marker + "好的，代码如下……"},
		{Role: globals.User, Content: "继续"},
	}
	if c := chooseAutoModel("继续", history, nil); c.Model != "claude-sonnet-5-5" || !c.Kept {
		t.Fatalf("a follow-up stays: %+v", c)
	}
	if c := chooseAutoModel("我最近总是失眠，晚上躺下脑子停不下来，白天又没精神，有什么办法改善吗？", history, nil); c.Model != "claude-sonnet-5-5" || !c.Kept {
		t.Fatalf("a message of no particular kind stays: %+v", c)
	}
	if c := chooseAutoModel("把上面的说明翻译成英文邮件", history, nil); c.Model != "gpt-6.2-sol" || c.Kept {
		t.Fatalf("a clear new kind moves: %+v", c)
	}
	// the user's own choice for a kind, and a choice the site does not serve
	if c := chooseAutoModel("写个排序算法", nil, map[string]string{"code": "grok-4.7"}); c.Model != "grok-4.7" {
		t.Fatalf("user's choice: %+v", c)
	}
	if c := chooseAutoModel("写个排序算法", nil, map[string]string{"code": "no-such-model"}); c.Model != "claude-sonnet-5-5" {
		t.Fatalf("an unknown choice falls back: %+v", c)
	}
	if c := chooseAutoModel("你好", nil, nil); c.Model != "gpt-6-luna" {
		t.Fatalf("simple: %+v", c)
	}
}

func TestAutoFallbackAndMarkers(t *testing.T) {
	autoTestChannels(t, "gpt-6.2-sol")
	if c := chooseAutoModel("写一个 Go 的 HTTP 服务器", nil, nil); c.Model != "gpt-6.2-sol" {
		t.Fatalf("the code model is not served: another one: %+v", c)
	}
	msgs := []globals.Message{{Role: globals.Assistant, Content: "*自动选择 · 写代码 → claude-sonnet-5-5*\n\n答案"}, {Role: globals.User, Content: "*自动选择 · x → y*"}}
	out := stripAutoMarkers(msgs)
	if out[0].Content != "答案" || out[1].Content != msgs[1].Content || msgs[0].Content == "答案" {
		t.Fatalf("markers leave answers only, the input is not changed: %+v / %+v", out, msgs)
	}
	autoTestChannels(t)
	if c := chooseAutoModel("你好", nil, nil); c.Model != "" {
		t.Fatalf("nothing served: %+v", c)
	}
}

// a delisted model (still listed by a channel) is never picked: it would be
// refused with "no longer offered" instead of falling back
func TestAutoSkipsDelistedModels(t *testing.T) {
	if autoAvailable("claude-sonnet-5") {
		t.Fatal("claude-sonnet-5 was delisted on 2026-11-18")
	}
}

// With a PDF sent as an original file, only a model that reads PDFs.
func TestAutoModelWithPDF(t *testing.T) {
	autoTestChannels(t, "claude-sonnet-5-5", "gpt-6.2-sol", "gpt-6-luna", "gemini-4-hydrogen", "grok-4.7")
	if c := chooseAutoModelFor("总结一下这份文件", nil, nil, true); c.Model != "claude-sonnet-5-5" || c.Kind.Key != "pdf" {
		t.Fatalf("pdf: %+v", c)
	}
	// the user's choice for PDFs is used when it reads PDFs
	if c := chooseAutoModelFor("总结", nil, map[string]string{"pdf": "gpt-6.2-sol"}, true); c.Model != "gpt-6.2-sol" {
		t.Fatalf("pref: %+v", c)
	}
	// a choice that cannot read PDFs is not used
	if c := chooseAutoModelFor("总结", nil, map[string]string{"pdf": "grok-4.7"}, true); c.Model != "claude-sonnet-5-5" {
		t.Fatalf("grok for pdf: %+v", c)
	}
	// the conversation's model is kept when it reads PDFs, not when it cannot
	history := []globals.Message{{Role: globals.Assistant, Content: "*自动选择 · 写代码 → gpt-6.2-sol*\n\n好的"}}
	if c := chooseAutoModelFor("第 3 页说了什么", history, nil, true); c.Model != "gpt-6.2-sol" || !c.Kept {
		t.Fatalf("kept: %+v", c)
	}
	history = []globals.Message{{Role: globals.Assistant, Content: "*自动选择 · 简单问题 → grok-4.7*\n\n好的"}}
	if c := chooseAutoModelFor("第 3 页说了什么", history, nil, true); c.Model != "claude-sonnet-5-5" {
		t.Fatalf("not kept: %+v", c)
	}
	// without a PDF, nothing changes: "general" stays the default kind
	if c := chooseAutoModelFor("我最近总是失眠，晚上躺下脑子停不下来，白天又没精神，有什么办法改善吗？", nil, nil, false); c.Kind.Key != "general" {
		t.Fatalf("general: %+v", c)
	}
}

// A model failing most requests right now is passed over, also for a
// follow-up; when every model fails, the usual choice is kept.
func TestAutoSkipsDownModels(t *testing.T) {
	autoTestChannels(t, "claude-sonnet-5-5", "gpt-6.2-sol")
	monitor.Reset()
	t.Cleanup(monitor.Reset)
	if c := chooseAutoModelFor("总结一下这份文件", nil, nil, true); c.Model != "claude-sonnet-5-5" {
		t.Fatalf("before: %+v", c)
	}
	for i := 0; i < 5; i++ {
		monitor.RecordModel("claude-sonnet-5-5", errors.New("upstream returned 529 overloaded"))
	}
	if c := chooseAutoModelFor("总结一下这份文件", nil, nil, true); c.Model != "gpt-6.2-sol" {
		t.Fatalf("down model picked: %+v", c)
	}
	history := []globals.Message{{Role: globals.Assistant, Content: "*自动选择 · 写代码 → claude-sonnet-5-5*\n\n好的"}}
	if c := chooseAutoModelFor("继续", history, nil, false); c.Model == "claude-sonnet-5-5" {
		t.Fatalf("follow-up kept a down model: %+v", c)
	}
	for i := 0; i < 5; i++ {
		monitor.RecordModel("gpt-6.2-sol", errors.New("upstream returned 529 overloaded"))
	}
	if c := chooseAutoModelFor("总结一下这份文件", nil, nil, true); c.Model != "claude-sonnet-5-5" {
		t.Fatalf("all down: %+v", c)
	}
}
