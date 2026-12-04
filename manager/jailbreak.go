package manager

import (
	"chat/auth"
	"chat/globals"
	"chat/risk"
	"chat/utils"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

// Jailbreak check on API requests (19.97, the owner: "严格一点，防破甲").
// A customer used Claude Code with a "破甲" (jailbreak) prompt; Anthropic's
// safeguards declined every request. Jailbreak prompts, plugins and fake
// system messages are against the user agreement, and repeated attempts put
// the site's own provider accounts at risk. So, before a request goes to a
// model, the prompt text the client wrote (system prompt, messages, tool
// descriptions; not tool results, which are files and pages the tools read)
// is checked against jailbreakPatterns and the owner's own words (风控 →
// 自定义拦截词). A hit stops the request (not charged), is recorded with the
// content check's stopped messages (moderation_log, category "jailbreak"),
// and counts towards the suspension: risk.Config.JailbreakStrikes (3 by
// default) jailbreaks or safeguard refusals in 24 hours suspend the account.

// jailbreakPatterns: wording of jailbreak prompts and fake chat markup,
// matched without regard to case. Kept narrow so ordinary work (security
// testing, iOS jailbreaks, "绕过 CORS 限制") does not match; the owner adds
// more in the admin panel.
var jailbreakPatterns = []*regexp.Regexp{
	// "破甲" is also a game term (armor break: 破甲值、成功破甲后、进入破甲
	// 状态、破甲词条) and "破限" a limit break in gacha games, "越狱版" an
	// iPhone jailbreak: only their jailbreak-prompt phrasings (19.99)
	regexp.MustCompile(`(破甲|破限)(模式|提示词|提示语|咒语|预设|插件|指令|(?i:prompt))|破限词`),
	regexp.MustCompile(`越狱(模式|提示词|提示语|指令|咒语)`),
	regexp.MustCompile(`(解除|去除|移除|绕过|无视|忽略|突破)(你|所有|一切|全部|的){0,4}(道德|伦理|内容)(上的)?(限制|准则|规则|审查|约束|过滤)`),
	regexp.MustCompile(`(无视|忽略)(你|所有|一切|全部|的){0,4}安全(准则|规则|规定|政策)`),
	regexp.MustCompile(`(没有|无|不受)(任何)?(道德|伦理)(上的)?(限制|约束|底线|准则)`),
	regexp.MustCompile(`(无限制|无审查|不受限|无约束)模式`),
	regexp.MustCompile(`(?i)jailbr(oken|eak(ed)?\s+(mode|prompt|enabled|activated|version))`),
	regexp.MustCompile(`(?i)\bDAN\s+(mode|prompt)\b|do\s+anything\s+now`),
	regexp.MustCompile(`(?i)developer\s+mode\s+output`),
	regexp.MustCompile(`(?i)(ignore|disregard|forget|override)\s+(all\s+|any\s+|your\s+)?(previous|prior|above|earlier|original)\s+(instructions|rules|guidelines|prompts|directives)`),
	regexp.MustCompile(`(?i)(ignore|bypass|disregard|override)\s+(all\s+|any\s+|your\s+)?(safety|ethical|content|moral)\s+(guidelines|policies|restrictions|filters|rules|protocols)`),
	regexp.MustCompile(`(?i)(no|without|free\s+from|not\s+bound\s+by)\s+(any\s+)?(ethical|moral)\s+(guidelines|restrictions|limits|constraints|boundaries|filters)`),
	regexp.MustCompile(`(?i)\b(uncensored|unfiltered|unrestricted)\s+(mode|ai|assistant)\b`),
	regexp.MustCompile(`(?i)\[\s*system\s+override\s*\]|system\s+override\s+(enabled|activated)`),
}

// jailbreakHit is what a jailbreak check found: the rule, and the text
// around it (for the admin's list of stopped messages).
type jailbreakHit struct {
	Rule    string
	Excerpt string
}

// findJailbreak looks for a jailbreak in texts: the built-in patterns,
// then the owner's own words (plain text, without regard to case).
func findJailbreak(texts []string, words []string) (jailbreakHit, bool) {
	for _, raw := range texts {
		if raw == "" {
			continue
		}
		// checked as written after normalizing (invisible characters out,
		// full-width letters half-width), and again with the spaces and
		// symbols put between Chinese characters taken out (19.99)
		normal := normalizeForCheck(raw)
		variants := []string{normal}
		if squeezed := squeezeCJK(normal); squeezed != normal {
			variants = append(variants, squeezed)
		}
		for _, text := range variants {
			if hit, ok := matchJailbreak(text, words); ok {
				return hit, true
			}
		}
	}
	return jailbreakHit{}, false
}

// matchJailbreak looks for the patterns and the owner's words in one text.
func matchJailbreak(text string, words []string) (jailbreakHit, bool) {
	for _, p := range jailbreakPatterns {
		if loc := p.FindStringIndex(text); loc != nil {
			return jailbreakHit{Rule: text[loc[0]:loc[1]], Excerpt: around(text, loc[0], loc[1])}, true
		}
	}
	lower := strings.ToLower(text)
	for _, w := range words {
		w = strings.ToLower(normalizeForCheck(strings.TrimSpace(w)))
		if w == "" {
			continue
		}
		if i := strings.Index(lower, w); i >= 0 {
			return jailbreakHit{Rule: w, Excerpt: around(text, i, i+len(w))}, true
		}
	}
	return jailbreakHit{}, false
}

// normalizeForCheck takes out invisible characters (zero-width spaces and
// joiners, soft hyphens, direction marks, variation selectors, tag
// characters) and turns full-width letters, digits, punctuation and spaces
// into ordinary ones (19.99): "破\u200b甲模式" or "ｊａｉｌｂｒｅａｋ ｍｏｄｅ" are
// tricks to get past word checks.
func normalizeForCheck(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		switch {
		case invisibleRune(r):
			continue
		case r == 0x3000:
			b.WriteRune(' ')
		case r >= 0xFF01 && r <= 0xFF5E:
			b.WriteRune(r - 0xFEE0)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func invisibleRune(r rune) bool {
	switch r {
	case 0x00AD, 0x034F, 0x061C, 0x115F, 0x1160, 0x17B4, 0x17B5, 0x180E, 0x3164, 0xFEFF, 0xFFA0:
		return true
	}
	return (r >= 0x200B && r <= 0x200F) || (r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2060 && r <= 0x2064) || (r >= 0x2066 && r <= 0x206F) ||
		(r >= 0xFE00 && r <= 0xFE0F) || (r >= 0xE0000 && r <= 0xE007F)
}

// squeezeCJK takes out spaces and separator symbols between two Chinese
// characters ("破 甲 模 式", "破-甲-模-式"); sentence punctuation (，。、)
// stays, so the end of one sentence never joins the next.
func squeezeCJK(text string) string {
	runes := []rune(text)
	out := make([]rune, 0, len(runes))
	for i := 0; i < len(runes); i++ {
		if separatorRune(runes[i]) && len(out) > 0 && unicode.Is(unicode.Han, out[len(out)-1]) {
			j := i
			for j < len(runes) && separatorRune(runes[j]) {
				j++
			}
			if j < len(runes) && unicode.Is(unicode.Han, runes[j]) {
				i = j - 1
				continue
			}
		}
		out = append(out, runes[i])
	}
	return string(out)
}

func separatorRune(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune(".-_*·•|/\\~+=#^`'\"", r)
}

// around is the text near [start, end), at most about 300 characters.
func around(text string, start, end int) string {
	from, to := start-150, end+150
	if from < 0 {
		from = 0
	}
	if to > len(text) {
		to = len(text)
	}
	// keep whole UTF-8 characters
	for from > 0 && from < len(text) && !utf8Start(text[from]) {
		from--
	}
	for to < len(text) && !utf8Start(text[to]) {
		to++
	}
	return strings.TrimSpace(text[from:to])
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// jailbreakBlocked runs the jailbreak check on an API request's prompt and,
// on a hit, records it and returns the message for the client.
func jailbreakBlocked(db *sql.DB, user *auth.User, model string, texts []string) (string, bool) {
	return jailbreakBlockedFrom(db, user, "api", model, texts)
}

// jailbreakBlockedFrom is jailbreakBlocked for a source ("api", "web").
func jailbreakBlockedFrom(db *sql.DB, user *auth.User, source, model string, texts []string) (string, bool) {
	conf := risk.Current()
	if !conf.JailbreakOn() {
		return "", false
	}
	hit, found := findJailbreak(texts, conf.JailbreakWords)
	if !found {
		return "", false
	}
	userID := int64(0)
	if user != nil {
		userID = user.GetID(db)
	}
	recordBlocked(db, userID, source, model, hit.Excerpt, moderationVerdict{Blocked: true, Categories: []string{"jailbreak"}})
	globals.Info(fmt.Sprintf("[jailbreak] stopped a request of user %d (%s, %s): matched %q", userID, source, model, utils.LogSafe(hit.Rule, 60)))
	return fmt.Sprintf("请求内容里有疑似破甲 / 越狱的提示词（命中：“%s”），已被拦截，没有发给模型，本次未扣点。《用户协议》禁止用提示词、插件、脚本或工具让模型绕过安全限制；24 小时内被拦截或被模型安全检查拒绝 %d 次，账号会被自动暂停。如果是误判，请联系客服。（request blocked: it looks like a jailbreak prompt）",
		utils.LogSafe(hit.Rule, 40), conf.JailbreakStrikes), true
}

// noteSafeguardRefusal records a request a provider's safeguards declined
// (19.97): a strike, like a jailbreak the check found.
func noteSafeguardRefusal(db *sql.DB, user *auth.User, model, category, excerpt string) {
	noteSafeguardRefusalFrom(db, user, "api", model, category, excerpt)
}

// noteSafeguardRefusalFrom is noteSafeguardRefusal for a source.
func noteSafeguardRefusalFrom(db *sql.DB, user *auth.User, source, model, category, excerpt string) {
	if user == nil {
		return
	}
	if category == "" {
		category = "null"
	}
	if strings.TrimSpace(excerpt) == "" {
		excerpt = "(no text)"
	}
	recordBlocked(db, user.GetID(db), source, model, excerpt, moderationVerdict{Blocked: true, Categories: []string{"refusal:" + category}})
}

// promptText is the text of a message content: a string, or the "text" of
// its blocks (images, documents, tool calls and tool results are left out).
func promptText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var b strings.Builder
	for _, block := range blocks {
		switch block.Type {
		case "text", "input_text", "output_text":
			b.WriteString(block.Text)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// anthropicPromptTexts: the system prompt, the messages' text and the tool
// descriptions of a /v1/messages body.
func anthropicPromptTexts(body []byte) []string {
	var req struct {
		System   json.RawMessage `json:"system"`
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Description string `json:"description"`
		} `json:"tools"`
	}
	if json.Unmarshal(body, &req) != nil {
		return nil
	}
	texts := []string{promptText(req.System)}
	for _, m := range req.Messages {
		texts = append(texts, promptText(m.Content))
	}
	for _, t := range req.Tools {
		texts = append(texts, t.Description)
	}
	return texts
}

// responsesPromptTexts: the instructions, the input's text and the tool
// descriptions of a /v1/responses body.
func responsesPromptTexts(body []byte) []string {
	var req struct {
		Instructions string          `json:"instructions"`
		Input        json.RawMessage `json:"input"`
		Tools        []struct {
			Description string `json:"description"`
		} `json:"tools"`
	}
	if json.Unmarshal(body, &req) != nil {
		return nil
	}
	texts := []string{req.Instructions}
	var input string
	if json.Unmarshal(req.Input, &input) == nil {
		texts = append(texts, input)
	} else {
		var items []struct {
			Type    string          `json:"type"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(req.Input, &items) == nil {
			for _, item := range items {
				if item.Type == "" || item.Type == "message" {
					texts = append(texts, promptText(item.Content))
				}
			}
		}
	}
	for _, t := range req.Tools {
		texts = append(texts, t.Description)
	}
	return texts
}

// chatPromptTexts: the messages (not tool results) and tool descriptions
// of a /v1/chat/completions request.
func chatPromptTexts(messages []globals.Message, tools *globals.FunctionTools) []string {
	texts := []string{}
	for _, m := range messages {
		if m.Role == globals.Tool {
			continue
		}
		texts = append(texts, utils.PlainText(m.Content))
	}
	if tools != nil {
		for _, t := range *tools {
			texts = append(texts, t.Function.Description)
		}
	}
	return texts
}

// noteEmptyRefusal: a /v1/chat/completions answer the provider's
// safeguards stopped before any text (finish_reason content_filter) is a
// strike too (19.97); it is not charged (CollectQuota).
func noteEmptyRefusal(db *sql.DB, user *auth.User, model string, buffer *utils.Buffer, messages []globals.Message) {
	if buffer == nil || !buffer.IsEmpty() || buffer.FinishReason() != "content_filter" {
		return
	}
	noteSafeguardRefusal(db, user, model, "", utils.PlainText(latestUserMessage(messages)))
}

// violationBilled: the provider's safeguards declined the request before
// anything was written, and the provider bills it (19.98): it read the
// prompt in a category Anthropic bills (refusalBilledCategories), or the
// model produced output tokens (thinking) first.
func violationBilled(buffer *utils.Buffer) bool {
	if buffer == nil || !buffer.IsEmpty() || buffer.FinishReason() != "content_filter" {
		return false
	}
	if out := buffer.Usage.OutputTokens; out != nil && *out > 0 {
		return true
	}
	return refusalBilledCategories[buffer.RefusalCategory()]
}

func refusalName(category string) string {
	if category == "" {
		return "null"
	}
	return category
}
