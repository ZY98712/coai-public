package memory

import (
	"strings"
	"unicode/utf8"
)

type CommandKind int

const (
	CommandNone CommandKind = iota
	CommandRemember
	CommandForget
	CommandForgetAll
)

type Command struct {
	Kind    CommandKind
	Content string
}

// Phrases that start a "remember" message; the phrase itself is dropped
// ("记住我是做电商的" saves "我是做电商的"). Longer phrases come first.
var rememberPrefixes = []string{
	"请帮我记住", "帮我记住", "请你记住", "你要记住", "请记住", "你记住", "记住",
	"请帮我记一下", "帮我记一下", "帮我记下来", "帮我记下", "请记下来", "请记下", "记一下", "记下来",
	"不要忘了", "不要忘记", "别忘了", "别忘记", "请记得",
	"please remember that", "please remember", "remember that", "remember:", "remember",
}

// Phrases that start a lasting instruction; the whole sentence is saved
// ("以后都用中文回答").
var keepPrefixes = []string{
	"从现在开始", "从现在起", "从今以后", "以后都", "以后请", "以后回答", "以后你", "今后请", "今后都",
	"from now on",
}

var forgetAllPhrases = []string{
	"清空记忆", "清除记忆", "清空备忘录", "清空所有记忆", "删除所有记忆", "删掉所有记忆", "忘掉所有记忆", "忘记所有记忆",
	"forget everything",
}

var forgetPrefixes = []string{
	"请帮我忘掉", "帮我忘掉", "请忘掉", "忘掉", "请忘记", "不要再记住", "不要记住", "别记住",
	"删除记忆", "删掉记忆",
}

// leading/trailing characters ignored around a command
const fillers = " \t\r\n，,。.：:、！!~～;；\"'“”‘’（）()【】[]"

func trimFillers(s string) string {
	return strings.Trim(s, fillers)
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func cutPrefix(text string, prefixes []string) (rest string, ok bool) {
	for _, p := range prefixes {
		if len(text) < len(p) || !strings.EqualFold(text[:len(p)], p) {
			continue
		}
		rest = text[len(p):]
		// English phrases must end at a word boundary ("remembering" is not
		// "remember").
		if isASCIILetter(p[len(p)-1]) && rest != "" && isASCIILetter(rest[0]) {
			continue
		}
		return rest, true
	}
	return "", false
}

// looksLikeQuestion catches "记住了吗？" and "以后都会有吗" style questions.
func looksLikeQuestion(s string) bool {
	s = strings.TrimRight(s, " 。.!！~～")
	for _, suffix := range []string{"?", "？", "吗", "么", "呢"} {
		if strings.HasSuffix(s, suffix) {
			return true
		}
	}
	return false
}

// ParseCommand reads a remember/forget command at the start of a short user
// message. Anything else (long text, questions, pasted content) is ignored.
func ParseCommand(text string) Command {
	text = trimFillers(text)
	if text == "" || utf8.RuneCountInString(text) > maxCommandRun {
		return Command{}
	}

	if _, ok := cutPrefix(text, forgetAllPhrases); ok {
		return Command{Kind: CommandForgetAll}
	}
	if rest, ok := cutPrefix(text, forgetPrefixes); ok {
		rest = trimFillers(rest)
		switch rest {
		case "", "所有", "全部", "一切", "所有的", "全部的":
			return Command{Kind: CommandForgetAll}
		}
		return Command{Kind: CommandForget, Content: strings.TrimSuffix(rest, "这件事")}
	}

	if looksLikeQuestion(text) {
		return Command{}
	}
	if rest, ok := cutPrefix(text, rememberPrefixes); ok {
		rest = trimFillers(rest)
		if rest == "" || strings.HasPrefix(rest, "了") || strings.HasPrefix(rest, "没") {
			return Command{} // "记住了", "记住没"
		}
		return Command{Kind: CommandRemember, Content: CleanNote(rest)}
	}
	if _, ok := cutPrefix(text, keepPrefixes); ok {
		return Command{Kind: CommandRemember, Content: CleanNote(text)}
	}
	return Command{}
}
