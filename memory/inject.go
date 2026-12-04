package memory

import (
	"chat/globals"
	"encoding/json"
	"strings"
)

// LatestUserText returns the text of the last user message.
func LatestUserText(messages []globals.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == globals.User {
			return messages[i].Content
		}
	}
	return ""
}

// InjectMessages adds the memory prompt to a chat request: appended to the
// first system message, or as a new system message at the start. The input
// slice is not changed.
func InjectMessages(messages []globals.Message, prompt string) []globals.Message {
	if prompt == "" {
		return messages
	}
	out := make([]globals.Message, 0, len(messages)+1)
	if len(messages) > 0 && messages[0].Role == globals.System {
		first := messages[0]
		if strings.TrimSpace(first.Content) == "" {
			first.Content = prompt
		} else {
			first.Content = first.Content + "\n\n" + prompt
		}
		out = append(out, first)
		return append(out, messages[1:]...)
	}
	out = append(out, globals.Message{Role: globals.System, Content: prompt})
	return append(out, messages...)
}

// InjectLatest adds the prompt in front of the latest user message (not to
// the system prompt). The system prompt and the earlier messages then stay
// the same from one message to the next, so the provider's prompt cache
// keeps working: a summary or recalled passages that change each turn
// used to change the very start of the request, and the whole conversation
// was billed at the full input price every time. The input slice is not
// changed; with no user message it falls back to InjectMessages.
func InjectLatest(messages []globals.Message, prompt string) []globals.Message {
	if prompt == "" {
		return messages
	}
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role != globals.User {
			continue
		}
		out := append([]globals.Message{}, messages...)
		out[i].Content = prompt + "\n\n" + out[i].Content
		return out
	}
	return InjectMessages(messages, prompt)
}

// textBlocks returns the plain text parts of a message content that is a
// string or an array of typed blocks. Tool results are skipped.
func textBlocks(raw json.RawMessage) []string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return []string{s}
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil
	}
	var texts []string
	for _, b := range blocks {
		if b.Type == "text" || b.Type == "input_text" {
			texts = append(texts, b.Text)
		}
	}
	return texts
}

// commandText returns the first text part that is a memory command, or the
// last text part when none is (callers re-parse it; nothing happens then).
func commandText(parts []string) string {
	for _, p := range parts {
		if ParseCommand(p).Kind != CommandNone {
			return p
		}
	}
	if len(parts) > 0 {
		return parts[len(parts)-1]
	}
	return ""
}

// LatestAnthropicUserText reads the last user turn of a /v1/messages body.
// Claude Code adds <system-reminder> blocks next to the typed text, so each
// text block is checked on its own.
func LatestAnthropicUserText(body []byte) string {
	var req struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return ""
	}
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "user" {
			return commandText(textBlocks(req.Messages[i].Content))
		}
	}
	return ""
}

// InjectAnthropicBody appends the memory prompt to the "system" field of a
// /v1/messages body. Appending (instead of inserting at the start) keeps
// the client's prompt-cache breakpoints valid. Other fields are kept as
// they are.
func InjectAnthropicBody(body []byte, prompt string) ([]byte, error) {
	if prompt == "" {
		return body, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	system := fields["system"]
	var updated interface{}
	var text string
	var blocks []json.RawMessage
	switch {
	case len(system) == 0 || string(system) == "null":
		updated = prompt
	case json.Unmarshal(system, &text) == nil:
		if strings.TrimSpace(text) == "" {
			updated = prompt
		} else {
			updated = text + "\n\n" + prompt
		}
	case json.Unmarshal(system, &blocks) == nil:
		block, _ := json.Marshal(map[string]string{"type": "text", "text": prompt})
		updated = append(blocks, block)
	default:
		return body, nil // unknown shape: leave the request alone
	}
	encoded, err := json.Marshal(updated)
	if err != nil {
		return nil, err
	}
	fields["system"] = encoded
	return json.Marshal(fields)
}

// LatestResponsesUserText reads the last user message of a /v1/responses
// body ("input" is a string or a list of items).
func LatestResponsesUserText(body []byte) string {
	var req struct {
		Input json.RawMessage `json:"input"`
	}
	if err := json.Unmarshal(body, &req); err != nil || len(req.Input) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(req.Input, &s); err == nil {
		return s
	}
	var items []struct {
		Type    string          `json:"type"`
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(req.Input, &items); err != nil {
		return ""
	}
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Role == "user" && (items[i].Type == "" || items[i].Type == "message") {
			return commandText(textBlocks(items[i].Content))
		}
	}
	return ""
}

// InjectResponsesBody appends the memory prompt to the "instructions" field
// of a /v1/responses body.
func InjectResponsesBody(body []byte, prompt string) ([]byte, error) {
	if prompt == "" {
		return body, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, err
	}
	instructions := prompt
	if raw := fields["instructions"]; len(raw) > 0 && string(raw) != "null" {
		var text string
		if err := json.Unmarshal(raw, &text); err != nil {
			return body, nil // unknown shape: leave the request alone
		}
		if strings.TrimSpace(text) != "" {
			instructions = text + "\n\n" + prompt
		}
	}
	encoded, err := json.Marshal(instructions)
	if err != nil {
		return nil, err
	}
	fields["instructions"] = encoded
	return json.Marshal(fields)
}
