package claude

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"chat/utils"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

// Tool use through /v1/chat/completions: agents send OpenAI-style tools,
// assistant messages with tool_calls and "tool" messages with the results.
// Claude takes tools with an input_schema, tool_use blocks in assistant
// messages and tool_result blocks in user messages, and streams its calls
// as tool_use content blocks, which become OpenAI tool_calls deltas.

// toolTokens is the smallest reply limit when tools are offered and the
// client set none (a call that writes a file needs room).
const toolTokens = 8192

func hasTools(props *adaptercommon.ChatProps) bool {
	return props.Tools != nil && len(*props.Tools) > 0
}

func hasToolHistory(messages []globals.Message) bool {
	for _, m := range messages {
		if m.Role == globals.Tool || (m.ToolCalls != nil && len(*m.ToolCalls) > 0) {
			return true
		}
	}
	return false
}

// convertTools turns OpenAI function tools into Claude tools.
func convertTools(tools *globals.FunctionTools) []Tool {
	if tools == nil {
		return nil
	}
	result := make([]Tool, 0, len(*tools))
	for _, tool := range *tools {
		if tool.Type != "" && tool.Type != "function" {
			continue
		}
		schema := map[string]interface{}{}
		if data, err := json.Marshal(tool.Function.Parameters); err == nil {
			_ = json.Unmarshal(data, &schema)
		}
		if schema == nil {
			schema = map[string]interface{}{}
		}
		schema["type"] = "object" // Claude only takes object schemas
		if props, ok := schema["properties"].(map[string]interface{}); !ok || props == nil {
			schema["properties"] = map[string]interface{}{}
		}
		result = append(result, Tool{
			Name:        tool.Function.Name,
			Description: tool.Function.Description,
			InputSchema: schema,
		})
	}
	return result
}

// convertToolChoice maps OpenAI tool_choice ("auto", "none", "required" or
// a named function) to Claude's.
func convertToolChoice(choice *interface{}) interface{} {
	if choice == nil || *choice == nil {
		return nil
	}
	switch v := (*choice).(type) {
	case string:
		switch v {
		case "auto":
			return map[string]string{"type": "auto"}
		case "none":
			return map[string]string{"type": "none"}
		case "required", "any":
			return map[string]string{"type": "any"}
		}
	case map[string]interface{}:
		if fn, ok := v["function"].(map[string]interface{}); ok {
			if name, ok := fn["name"].(string); ok && name != "" {
				return map[string]string{"type": "tool", "name": name}
			}
		}
	}
	return nil
}

// thinksByDefault: models that think unless told not to (a forced tool
// choice is refused with thinking on).
func thinksByDefault(model string) bool {
	m := strings.ToLower(model)
	return globals.ClaudeGeneration(m) >= 5 || strings.HasPrefix(m, "claude-fable-") || strings.HasPrefix(m, "claude-mythos-")
}

// forcedToolNote is the instruction that replaces a forced tool choice on a
// model that thinks by default ("" when the choice can be sent as it is).
func forcedToolNote(model string, choice interface{}) string {
	m, ok := choice.(map[string]string)
	if !ok || !thinksByDefault(model) {
		return ""
	}
	switch m["type"] {
	case "any":
		return "In this turn you must answer by calling one of the provided tools."
	case "tool":
		return fmt.Sprintf("In this turn you must answer by calling the tool %q.", m["name"])
	}
	return ""
}

var invalidToolID = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// toolID makes an id Claude accepts (letters, digits, _ and -), the same
// way for a call and its result.
func toolID(id string, fallback string) string {
	id = invalidToolID.ReplaceAllString(strings.TrimSpace(id), "_")
	if id == "" {
		return fallback
	}
	return id
}

func textBlocks(text string) []MessageContent {
	if strings.TrimSpace(text) == "" {
		return nil // Claude rejects empty text blocks
	}
	return []MessageContent{{Type: "text", Text: &text}}
}

func toolUseBlock(call globals.ToolCall, n int) MessageContent {
	var input interface{} = map[string]interface{}{}
	if args := strings.TrimSpace(call.Function.Arguments); args != "" {
		var parsed map[string]interface{}
		if json.Unmarshal([]byte(args), &parsed) == nil && parsed != nil {
			input = parsed
		}
	}
	return MessageContent{
		Type:  "tool_use",
		Id:    toolID(call.Id, fmt.Sprintf("call_%d", n)),
		Name:  call.Function.Name,
		Input: input,
	}
}

func toolResultBlock(m globals.Message, n int) MessageContent {
	id := ""
	if m.ToolCallId != nil {
		id = *m.ToolCallId
	}
	block := MessageContent{Type: "tool_result", ToolUseId: toolID(id, fmt.Sprintf("call_%d", n))}
	if strings.TrimSpace(m.Content) != "" {
		block.Content = m.Content
	}
	return block
}

// userBlocks is a user message as content blocks: images (for vision
// models) and the text.
func (c *ChatInstance) userBlocks(props *adaptercommon.ChatProps, text string) []MessageContent {
	if !globals.IsVisionModel(props.Model) {
		return textBlocks(text)
	}
	content, urls := utils.ExtractImages(text, true)
	blocks := make([]MessageContent, 0, len(urls)+1)
	for _, url := range urls {
		block, ok := imageBlock(props, url)
		if !ok {
			content += "\n" + url // could not be downloaded: keep the link as text
			continue
		}
		blocks = append(blocks, block)
	}
	return append(blocks, textBlocks(content)...)
}

// imageBlock turns a picture (a data URL, or a link downloaded with limits)
// into a Claude image block and counts it for billing; false when the link
// cannot be downloaded (dead, not a picture, too large, not public).
func imageBlock(props *adaptercommon.ChatProps, url string) (MessageContent, bool) {
	i := utils.NewImageContent(url)
	data := i.ToRawBase64()
	if data == "" {
		globals.Info(fmt.Sprintf("cannot use image link (kept as text): %s", utils.Extract(url, 48, "...")))
		return MessageContent{}, false
	}
	media := i.GetType()
	if !i.IsBase64() {
		if raw, err := utils.Base64Decode(data); err == nil {
			media = http.DetectContentType(raw)
		}
	}
	obj, err := utils.NewImage("data:" + media + ";base64," + data)
	if err != nil {
		globals.Info(fmt.Sprintf("cannot measure image: %s", err.Error()))
	}
	props.Buffer.AddImage(obj)
	return MessageContent{Type: "image", Source: &MessageImage{Type: "base64", MediaType: media, Data: data}}, true
}

// toolMessages converts a conversation with tool calls into Claude
// messages made of content blocks. Messages of the same role in a row are
// merged (Claude needs user and assistant to alternate), and in a user
// message the tool results come first, as Claude requires.
func (c *ChatInstance) toolMessages(props *adaptercommon.ChatProps) []Message {
	result := make([]Message, 0, len(props.Message))
	add := func(role string, blocks []MessageContent) {
		if len(blocks) == 0 {
			return
		}
		if n := len(result); n > 0 && result[n-1].Role == role {
			result[n-1].Content = append(result[n-1].Content.([]MessageContent), blocks...)
			return
		}
		result = append(result, Message{Role: role, Content: blocks})
	}

	calls, results := 0, 0
	for _, m := range props.Message {
		switch m.Role {
		case globals.System:
			continue
		case globals.Assistant:
			if len(result) == 0 {
				// the conversation must start with the user
				add(globals.User, textBlocks(m.Content))
				continue
			}
			blocks := textBlocks(m.Content)
			if m.ToolCalls != nil {
				for _, call := range *m.ToolCalls {
					blocks = append(blocks, toolUseBlock(call, calls))
					calls++
				}
			}
			add(globals.Assistant, blocks)
		case globals.Tool:
			add(globals.User, []MessageContent{toolResultBlock(m, results)})
			results++
		case globals.Function:
			add(globals.User, textBlocks("[function result] "+m.Content))
		default:
			add(globals.User, append(documentBlocks(m.Files), c.userBlocks(props, m.Content)...))
		}
	}

	for i := range result {
		if result[i].Role != globals.User {
			continue
		}
		blocks := result[i].Content.([]MessageContent)
		sorted := make([]MessageContent, 0, len(blocks))
		for _, b := range blocks {
			if b.Type == "tool_result" {
				sorted = append(sorted, b)
			}
		}
		for _, b := range blocks {
			if b.Type != "tool_result" {
				sorted = append(sorted, b)
			}
		}
		result[i].Content = sorted
	}
	return result
}

// flattenToolHistory writes earlier tool calls and results as text, for a
// request that offers no tools (Claude refuses tool blocks without tools).
func flattenToolHistory(messages []globals.Message) []globals.Message {
	result := make([]globals.Message, 0, len(messages))
	for _, m := range messages {
		switch {
		case m.Role == globals.Tool:
			result = append(result, globals.Message{Role: globals.User, Content: "[tool result] " + m.Content})
		case m.ToolCalls != nil && len(*m.ToolCalls) > 0:
			text := m.Content
			for _, call := range *m.ToolCalls {
				if text != "" {
					text += "\n"
				}
				text += fmt.Sprintf("[tool call] %s(%s)", call.Function.Name, call.Function.Arguments)
			}
			result = append(result, globals.Message{Role: m.Role, Content: text})
		default:
			result = append(result, m)
		}
	}
	return result
}

// toolStream turns Claude's streamed tool_use blocks into OpenAI tool_calls
// deltas: the first piece of each call has its index, id and name, the
// next pieces only the index and more arguments.
type toolStream struct {
	blocks map[int]int  // content block index -> tool call index
	args   map[int]bool // tool call index -> arguments sent
	count  int
}

func newToolStream() *toolStream {
	return &toolStream{blocks: map[int]int{}, args: map[int]bool{}}
}

// process returns the chunk for a tool event, or nil for other events.
func (s *toolStream) process(event *ChatStreamResponse) *globals.Chunk {
	switch event.Type {
	case "content_block_start":
		if event.ContentBlock.Type != "tool_use" {
			return nil
		}
		idx := s.count
		s.count++
		s.blocks[event.Index] = idx
		return &globals.Chunk{ToolCall: &globals.ToolCalls{{
			Index:    utils.ToPtr(idx),
			Type:     "function",
			Id:       event.ContentBlock.Id,
			Function: globals.ToolCallFunction{Name: event.ContentBlock.Name},
		}}}
	case "content_block_delta":
		idx, ok := s.blocks[event.Index]
		if !ok || event.Delta.Type != "input_json_delta" {
			return nil
		}
		if event.Delta.PartialJson == "" {
			return &globals.Chunk{}
		}
		s.args[idx] = true
		return &globals.Chunk{ToolCall: &globals.ToolCalls{{
			Index:    utils.ToPtr(idx),
			Function: globals.ToolCallFunction{Arguments: event.Delta.PartialJson},
		}}}
	case "content_block_stop":
		idx, ok := s.blocks[event.Index]
		if !ok {
			return nil
		}
		if s.args[idx] {
			return &globals.Chunk{}
		}
		// a call without input: send "{}" so clients can parse it
		s.args[idx] = true
		return &globals.Chunk{ToolCall: &globals.ToolCalls{{
			Index:    utils.ToPtr(idx),
			Function: globals.ToolCallFunction{Arguments: "{}"},
		}}}
	}
	return nil
}

// stopSequences are OpenAI's stop strings; Claude rejects blank ones.
func stopSequences(stop []string) []string {
	result := make([]string, 0, len(stop))
	for _, s := range stop {
		if strings.TrimSpace(s) != "" {
			result = append(result, s)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// responseFormatNote asks for JSON in words, as Claude has no
// response_format ("json_object", or "json_schema" with the schema).
func responseFormatNote(format interface{}) string {
	spec, ok := format.(map[string]interface{})
	if !ok {
		return ""
	}
	switch spec["type"] {
	case "json_object":
		return "Respond with a single valid JSON object only, with no markdown fences or other text."
	case "json_schema":
		schema := spec["json_schema"]
		if inner, ok := schema.(map[string]interface{}); ok && inner["schema"] != nil {
			schema = inner["schema"]
		}
		data, err := json.Marshal(schema)
		if err != nil {
			return "Respond with a single valid JSON object only, with no markdown fences or other text."
		}
		return "Respond with a single valid JSON object only, with no markdown fences or other text. It must match this JSON schema: " + string(data)
	}
	return ""
}

// withoutParallelCalls asks Claude for one tool call at a time
// (parallel_tool_calls: false).
func withoutParallelCalls(choice interface{}) interface{} {
	result := map[string]interface{}{"type": "auto", "disable_parallel_tool_use": true}
	if m, ok := choice.(map[string]string); ok {
		if m["type"] == "none" {
			return choice
		}
		for k, v := range m {
			result[k] = v
		}
	}
	return result
}

var ephemeral = &CacheControl{Type: "ephemeral"}

// promptCacheMinChars is about 1,000 tokens: shorter prompts are not worth
// a cache breakpoint (and are below Claude's minimum cacheable length).
const promptCacheMinChars = 4000

// applyPromptCache adds cache breakpoints (at most Claude's four):
//   - requests with tools (agents) cache the tools, the system prompt, the
//     previous step and the conversation: an agent resends all of it
//     within seconds, every step, and the breakpoint on the previous step
//     still finds the last cache when one step adds more than the 20
//     blocks Claude looks back over (many parallel tool calls);
//   - other requests cache a long system prompt once it came back within
//     five minutes, and a long conversation once its previous turn was
//     seen within five minutes (so one-off prompts and clients that trim
//     old messages do not pay for cache writes nobody reads);
//   - with the user's long cache on, a conversation that comes back after a
//     pause of 5-60 minutes is cached for an hour from then on.
func applyPromptCache(props *adaptercommon.ChatProps, body *ChatBody) {
	system, _ := body.System.(string)
	turns, chars := 0, 0
	first := ""
	for _, m := range props.Message {
		if m.Role == globals.System {
			continue
		}
		if turns < 2 {
			first += m.Role + ":" + m.Content + "\n"
		}
		turns++
		chars += len(m.Content)
	}
	systemKey := utils.PromptKey("claude", props.Model, system)
	conversationKey := utils.PromptKey("claude", props.Model, system, first)
	systemGap, systemSeen := utils.SeenPromptGap(systemKey)
	conversationGap, conversationSeen := utils.SeenPromptGap(conversationKey)
	systemRecent := systemSeen && systemGap <= utils.PromptShortTTL
	conversationRecent := conversationSeen && conversationGap <= utils.PromptShortTTL

	long := false
	if props.LongCache {
		long = utils.LongCacheFor(conversationKey, conversationGap, conversationSeen)
		if long {
			conversationRecent = true // back after a pause: worth caching for the hour
		}
		if utils.LongCacheFor(systemKey, systemGap, systemSeen) {
			long, systemRecent = true, true
		}
	}

	agent := hasTools(props)
	cacheSystem := strings.TrimSpace(system) != "" && (agent || (systemRecent && len(system) >= promptCacheMinChars))
	cacheConversation := agent || (conversationRecent && turns >= 3 && chars+len(system) >= promptCacheMinChars)
	if !cacheSystem && !cacheConversation {
		return
	}

	mark := ephemeral
	if long {
		mark = &CacheControl{Type: "ephemeral", TTL: "1h"} // every breakpoint the same, as Claude requires
	}
	if agent {
		if n := len(body.Tools); n > 0 {
			body.Tools[n-1].CacheControl = mark
		}
	}
	if cacheSystem {
		body.System = []MessageContent{{Type: "text", Text: &system, CacheControl: mark}}
	}
	if cacheConversation {
		if agent {
			markPreviousUserMessage(body.Messages, mark)
		}
		if props.Knowledge && !agent {
			// the knowledge passages change every turn: cache up to the
			// answer before them, where the next request will look
			markBeforeLastMessage(body.Messages, mark)
		} else {
			markLastMessage(body.Messages, mark)
		}
	}
}

// markBeforeLastMessage puts a breakpoint on the message before the last.
func markBeforeLastMessage(messages []Message, mark *CacheControl) {
	if len(messages) >= 2 {
		markMessage(&messages[len(messages)-2], mark)
	}
}

// markPreviousUserMessage puts a breakpoint on the user message before the
// last one: where the previous request of an agent put its last breakpoint.
func markPreviousUserMessage(messages []Message, mark *CacheControl) {
	for i := len(messages) - 2; i >= 0; i-- {
		if messages[i].Role != globals.User {
			continue
		}
		markMessage(&messages[i], mark)
		return
	}
}

// markLastMessage puts a breakpoint on the last block of the last message
// (a plain string becomes one text block).
func markLastMessage(messages []Message, mark *CacheControl) {
	if len(messages) == 0 {
		return
	}
	markMessage(&messages[len(messages)-1], mark)
}

func markMessage(m *Message, mark *CacheControl) {
	switch content := m.Content.(type) {
	case []MessageContent:
		if len(content) > 0 {
			content[len(content)-1].CacheControl = mark
		}
	case string:
		if strings.TrimSpace(content) != "" {
			text := content
			m.Content = []MessageContent{{Type: "text", Text: &text, CacheControl: mark}}
		}
	}
}

// documentBlocks turns attached PDFs into Claude document blocks.
func documentBlocks(files []globals.FileContent) []MessageContent {
	blocks := make([]MessageContent, 0, len(files))
	for _, f := range files {
		blocks = append(blocks, MessageContent{
			Type:   "document",
			Source: &MessageImage{Type: "base64", MediaType: f.MediaType, Data: f.Data},
			Title:  f.Filename,
		})
	}
	return blocks
}
