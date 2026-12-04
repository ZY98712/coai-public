package manager

import (
	"bytes"
	"chat/utils"
	"encoding/json"
	"net/url"
	"strings"
)

var (
	ephemeralCache = json.RawMessage(`{"type":"ephemeral"}`)
	hourCache      = json.RawMessage(`{"type":"ephemeral","ttl":"1h"}`)
)

// addPromptCache adds Claude cache breakpoints to a /v1/messages request
// that has no cache_control of its own (Claude Code marks its own; many
// other clients do not), following the same rules as /v1/chat/completions
// (see utils.SeenPrompt): requests with tools (agents) cache the tools,
// the system prompt and the conversation, because an agent resends all of
// it at every step; other requests cache a long system prompt or a long
// conversation once it came back within five minutes. Cache hits cost
// 5-10% of the input price, a write 125%. Anything unexpected leaves the
// body unchanged.
func addPromptCache(body []byte, longCache bool, knowledge ...bool) []byte {
	if bytes.Contains(body, []byte(`"cache_control"`)) {
		return body
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return body
	}
	var messages []json.RawMessage
	if json.Unmarshal(fields["messages"], &messages) != nil {
		return body
	}
	var model string
	_ = json.Unmarshal(fields["model"], &model)
	first := ""
	for i := 0; i < len(messages) && i < 2; i++ {
		first += string(messages[i])
	}
	system := string(fields["system"])
	systemKey := utils.PromptKey("messages", model, system)
	conversationKey := utils.PromptKey("messages", model, system, first)
	systemGap, systemSeen := utils.SeenPromptGap(systemKey)
	conversationGap, conversationSeen := utils.SeenPromptGap(conversationKey)
	systemRecent := systemSeen && systemGap <= utils.PromptShortTTL
	conversationRecent := conversationSeen && conversationGap <= utils.PromptShortTTL
	long := false
	if longCache {
		if utils.LongCacheFor(conversationKey, conversationGap, conversationSeen) {
			long, conversationRecent = true, true
		}
		if utils.LongCacheFor(systemKey, systemGap, systemSeen) {
			long, systemRecent = true, true
		}
	}

	var tools []map[string]json.RawMessage
	agent := json.Unmarshal(fields["tools"], &tools) == nil && len(tools) > 0
	const minBytes = 4000 // about 1,000 tokens
	cacheSystem := agent || (systemRecent && len(system) >= minBytes)
	cacheConversation := agent || (conversationRecent && len(messages) >= 3 && len(fields["messages"])+len(system) >= minBytes)
	if !cacheSystem && !cacheConversation {
		return body
	}
	mark := ephemeralCache
	if long {
		mark = hourCache
	}

	if agent {
		// the last tool definition, but not a toolset entry (the computer
		// toolset, MCP toolsets: whether they take cache_control is not
		// documented); the system and message marks cache the tools too
		for i := len(tools) - 1; i >= 0; i-- {
			if isToolset(tools[i]) {
				continue
			}
			tools[i]["cache_control"] = mark
			if encoded, err := json.Marshal(tools); err == nil {
				fields["tools"] = encoded
			}
			break
		}
	}
	if cacheSystem {
		if marked, ok := cachedBlocks(fields["system"], mark); ok {
			fields["system"] = marked
		}
	}
	if cacheConversation && len(messages) > 0 {
		targets := []int{len(messages) - 1}
		if len(knowledge) > 0 && knowledge[0] && !agent && len(messages) >= 2 {
			// the knowledge passages in the last message change every turn:
			// cache up to the answer before them
			targets = []int{len(messages) - 2}
		}
		if agent {
			// the previous step too: an agent step can add more than the
			// 20 blocks Claude looks back over
			for i := len(messages) - 2; i >= 0; i-- {
				var m struct {
					Role string `json:"role"`
				}
				if json.Unmarshal(messages[i], &m) == nil && m.Role == "user" {
					targets = append(targets, i)
					break
				}
			}
		}
		for _, i := range targets {
			var msg map[string]json.RawMessage
			if json.Unmarshal(messages[i], &msg) != nil {
				continue
			}
			if content, ok := cachedBlocks(msg["content"], mark); ok {
				msg["content"] = content
				if data, err := json.Marshal(msg); err == nil {
					messages[i] = data
				}
			}
		}
		if data, err := json.Marshal(messages); err == nil {
			fields["messages"] = data
		}
	}

	out, err := json.Marshal(fields)
	if err != nil {
		return body
	}
	return out
}

// isOfficialOpenAI: only the official API documents prompt_cache_key.
func isOfficialOpenAI(endpoint string) bool {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	return err == nil && strings.ToLower(u.Hostname()) == "api.openai.com"
}

// addResponsesCacheKey gives a Responses request without a
// prompt_cache_key one made from its model, instructions and first input
// item, so the turns of a conversation reach the same OpenAI cache. Codex
// and other clients that set their own keep it.
func addResponsesCacheKey(body []byte) []byte {
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return body
	}
	if _, ok := fields["prompt_cache_key"]; ok {
		return body
	}
	first := string(fields["input"])
	var items []json.RawMessage
	if json.Unmarshal(fields["input"], &items) == nil && len(items) > 0 {
		first = string(items[0])
	}
	key, _ := json.Marshal("coai-" + utils.PromptKey(string(fields["model"]), string(fields["instructions"]), first)[:24])
	fields["prompt_cache_key"] = key
	out, err := json.Marshal(fields)
	if err != nil {
		return body
	}
	return out
}

// cachedBlocks marks the last block of a system prompt or message content
// (a string becomes one text block). ok is false when there is nothing to
// mark.
func cachedBlocks(raw json.RawMessage, mark json.RawMessage) (json.RawMessage, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		if strings.TrimSpace(text) == "" {
			return nil, false
		}
		data, err := json.Marshal([]map[string]interface{}{{"type": "text", "text": text, "cache_control": mark}})
		return data, err == nil
	}
	var blocks []map[string]json.RawMessage
	if json.Unmarshal(raw, &blocks) != nil || len(blocks) == 0 {
		return nil, false
	}
	last := blocks[len(blocks)-1]
	var kind string
	_ = json.Unmarshal(last["type"], &kind)
	if kind == "thinking" || kind == "redacted_thinking" {
		return nil, false // thinking blocks cannot carry a breakpoint
	}
	last["cache_control"] = mark
	data, err := json.Marshal(blocks)
	return data, err == nil
}

// isToolset: a tools entry that stands for a group of tools
// ({"type": "computer_toolset_20260801"}, {"type": "mcp_toolset", ...}).
func isToolset(tool map[string]json.RawMessage) bool {
	var kind string
	_ = json.Unmarshal(tool["type"], &kind)
	return strings.Contains(kind, "toolset")
}
