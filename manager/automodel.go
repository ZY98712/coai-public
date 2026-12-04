package manager

import (
	"chat/channel"
	"chat/globals"
	"chat/monitor"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// "自动选模型": the website's model "auto" sends each message to the model
// that suits it, decided by rules on the message itself (no extra model
// call, so it costs nothing and adds no delay). The answer starts with a
// line naming the model, and is charged at that model's price.

const AutoModel = "auto"

type autoKind struct {
	Key, Label, Default string
}

// The kinds, in the order they are checked; Default is the model used when
// the user did not pick another one in the settings.
var autoKinds = []autoKind{
	{"long", "长资料", "gemini-4-hydrogen"},
	{"code", "写代码", "claude-sonnet-5-5"},
	{"writing", "写作翻译", "gpt-6.2-sol"},
	{"simple", "简单问题", "gpt-6-luna"},
	{"general", "日常问答", "gpt-6.2-sol"},
	// a PDF sent as an original file (19.60): only models that read PDFs
	{"pdf", "PDF 原文件", "claude-sonnet-5-5"},
}

func autoKindByKey(key string) autoKind {
	for _, k := range autoKinds {
		if k.Key == key {
			return k
		}
	}
	return autoKinds[0]
}

// pdfCapable: models that read original PDFs (pages, charts, scans); the
// same rule as the website's file button (supportsNativePDF).
func pdfCapable(model string) bool {
	m := strings.ToLower(model)
	return strings.HasPrefix(m, "claude-") || (strings.HasPrefix(m, "gpt-") && !strings.HasPrefix(m, "gpt-image")) ||
		(len(m) > 1 && m[0] == 'o' && m[1] >= '0' && m[1] <= '9')
}

const autoLongRunes = 30000

var (
	autoCodeFence   = regexp.MustCompile("```")
	autoCodeSyntax  = regexp.MustCompile(`(?m)^\s*(def |class |function |import |from \S+ import |#include|package |public |private |const |let |var |SELECT |INSERT |UPDATE |CREATE TABLE)|=>|\);\s*$|Traceback \(most recent call last\)|Exception|Error:|error:|\bat \S+\(\S+:\d+\)`)
	autoCodeWords   = regexp.MustCompile(`(?i)代码|编程|程序|报错|bug|函数|脚本|接口|算法|正则|sql|python|javascript|typescript|java\b|golang|c\+\+|rust|html|css|前端|后端|编译|调试|debug|部署|数据库|api\b|json|shell|linux|git\b|\bgo\b|http|服务器|爬虫|小程序|插件|开发|\bios\b|android|安卓开发|vba|宏|docker|nginx|react|vue|node`)
	autoWritingWord = regexp.MustCompile(`(?i)写一篇|写篇|写一段|写个.{0,6}(文|稿|信|帖)|作文|文章|翻译|译成|译为|润色|改写|文案|总结|摘要|邮件|周报|日报|演讲稿|小红书|朋友圈|标题|论文|简历|读后感|translate|rewrite|polish|summar`)
	autoFollowUp    = regexp.MustCompile(`^(继续|接着|然后呢|还有吗|还有呢|再详细|详细点|展开|为什么|怎么说|举个例子|再来|换一个|好的|谢谢|嗯|ok|okay|go on|continue|more)`)
	// attached files ("```file\n[[name]]\n...```" blocks) and code files
	autoFileBlock = regexp.MustCompile("(?s)```file\n\\[\\[(.*?)\\]\\]\n.*?\n```")
	autoCodeFile  = regexp.MustCompile(`(?i)\.(py|js|jsx|ts|tsx|go|java|kt|c|cc|cpp|h|hpp|cs|rs|rb|php|swift|sh|sql|vue|svelte|html|css|scss|ipynb)$`)
	// the first line of an automatic answer
	autoMarker = regexp.MustCompile(`^\*自动选择 · [^*]* → ([\w.\-]+)\*\n*`)
)

// autoKindOf decides what a message is about.
func autoKindOf(text string) string {
	if utf8.RuneCountInString(strings.TrimSpace(text)) >= autoLongRunes {
		return "long" // the question with its attached files
	}
	codeFile := false
	for _, m := range autoFileBlock.FindAllStringSubmatch(text, -1) {
		if autoCodeFile.MatchString(strings.TrimSpace(m[1])) {
			codeFile = true
		}
	}
	files := autoFileBlock.MatchString(text)
	t := strings.TrimSpace(autoFileBlock.ReplaceAllString(text, ""))
	switch {
	case codeFile || autoCodeFence.MatchString(t) || autoCodeSyntax.MatchString(t) || autoCodeWords.MatchString(t):
		return "code"
	case autoWritingWord.MatchString(t):
		return "writing"
	case !files && utf8.RuneCountInString(t) <= 30 && !strings.Contains(t, "\n"):
		return "simple"
	}
	return "general"
}

// lastAutoModel is the model that wrote the latest automatic answer.
func lastAutoModel(history []globals.Message) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role != globals.Assistant {
			continue
		}
		if m := autoMarker.FindStringSubmatch(history[i].Content); m != nil {
			return m[1]
		}
		return ""
	}
	return ""
}

// autoAvailable: a chat model the site serves (not retired or delisted:
// those are refused later, so they must not be picked).
func autoAvailable(model string) bool {
	return model != "" && model != AutoModel && globals.CheckRetiredModel(model) == nil && channel.ConduitInstance.HasChannel(model) &&
		!globals.IsOpenAIDalleModel(model) && !globals.IsGoogleImagenModel(model) &&
		!globals.IsVideoModel(model) && !globals.IsImageEditModel(model)
}

type autoChoice struct {
	Model string
	Kind  autoKind
	Kept  bool // the previous model was kept (a follow-up)
}

// chooseAutoModel picks the model for the latest message. A follow-up, or a
// message of no particular kind, stays with the model that answered last,
// so the conversation is not moved around (each move reads the earlier
// messages again at the full price).
func chooseAutoModel(latest string, history []globals.Message, prefs map[string]string) autoChoice {
	return chooseAutoModelFor(latest, history, prefs, false)
}

// chooseAutoModelFor: with pdf (the request carries a PDF sent as an
// original file), only a model that reads PDFs is chosen: the one the
// conversation used if it can, else the "PDF 原文件" model.
func chooseAutoModelFor(latest string, history []globals.Message, prefs map[string]string, pdf bool) autoChoice {
	// a model failing most requests right now (19.61) is passed over while
	// another one can answer
	status := monitor.ModelStatus()
	if c := chooseAuto(latest, history, prefs, pdf, func(model string) bool {
		return autoAvailable(model) && status[model] != monitor.StatusDown
	}); c.Model != "" {
		return c
	}
	return chooseAuto(latest, history, prefs, pdf, autoAvailable)
}

func chooseAuto(latest string, history []globals.Message, prefs map[string]string, pdf bool, ok func(string) bool) autoChoice {
	if pdf {
		kind := autoKindByKey("pdf")
		if last := lastAutoModel(history); last != "" && pdfCapable(last) && ok(last) {
			return autoChoice{Model: last, Kind: kind, Kept: true}
		}
		candidates := []string{prefs["pdf"], kind.Default}
		for _, k := range autoKinds {
			candidates = append(candidates, k.Default)
		}
		for _, candidate := range candidates {
			if pdfCapable(candidate) && ok(candidate) {
				return autoChoice{Model: candidate, Kind: kind}
			}
		}
		// no model reads PDFs: the usual choice (the PDF goes as text)
	}
	key := autoKindOf(latest)
	kind := autoKindByKey("general")
	for _, k := range autoKinds {
		if k.Key == key {
			kind = k
		}
	}
	short := strings.ToLower(strings.TrimSpace(latest))
	if last := lastAutoModel(history); last != "" && ok(last) {
		if key == "general" || key == "simple" || autoFollowUp.MatchString(short) {
			return autoChoice{Model: last, Kind: kind, Kept: true}
		}
	}
	for _, candidate := range []string{prefs[kind.Key], kind.Default} {
		if ok(candidate) {
			return autoChoice{Model: candidate, Kind: kind}
		}
	}
	for _, k := range autoKinds { // the kind's model is not served: any other
		if ok(k.Default) {
			return autoChoice{Model: k.Default, Kind: kind}
		}
	}
	return autoChoice{Kind: kind}
}

// autoMarkerLine is the line an automatic answer starts with.
func autoMarkerLine(c autoChoice) string {
	label := c.Kind.Label
	if c.Kept {
		label = "接着聊"
	}
	return fmt.Sprintf("*自动选择 · %s → %s*\n\n", label, c.Model)
}

// stripAutoMarkers removes the marker lines from earlier answers before
// they are sent to a model.
func stripAutoMarkers(messages []globals.Message) []globals.Message {
	out := messages
	copied := false
	for i, m := range messages {
		if m.Role != globals.Assistant || !autoMarker.MatchString(m.Content) {
			continue
		}
		if !copied {
			out = append([]globals.Message{}, messages...)
			copied = true
		}
		out[i].Content = autoMarker.ReplaceAllString(m.Content, "")
	}
	return out
}
