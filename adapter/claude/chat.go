package claude

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"chat/utils"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// nonStreamingTokens is the reply limit of a request that set none and does
// not stream (a long answer would otherwise keep the connection silent for
// many minutes); streamed requests get the model's maximum.
const nonStreamingTokens = 32000

// GetTokens is max_tokens, which Anthropic requires. Without a limit from
// the caller (the website sets none since 19.51) a streamed request gets the
// model's maximum output, so thinking (on by default on Claude 5) cannot use
// up the reply and leave no answer.
func (c *ChatInstance) GetTokens(props *adaptercommon.ChatProps, stream bool) int {
	if props.MaxTokens != nil && *props.MaxTokens > 0 {
		return *props.MaxTokens
	}
	limit := claudeMaxOutput(props.Model)
	if !stream && limit > nonStreamingTokens {
		return nonStreamingTokens
	}
	return limit
}

// claudeMaxOutput is the largest max_tokens a model accepts (by generation,
// so a new version such as claude-sonnet-6 is covered).
func claudeMaxOutput(model string) int {
	m := strings.ToLower(model)
	gen := globals.ClaudeGeneration(m)
	switch {
	case gen >= 5, strings.HasPrefix(m, "claude-fable-"), strings.HasPrefix(m, "claude-mythos-"),
		strings.HasPrefix(m, "claude-opus-4-6"), strings.HasPrefix(m, "claude-opus-4-7"), strings.HasPrefix(m, "claude-opus-4-8"),
		strings.HasPrefix(m, "claude-sonnet-4-6"):
		return 128000
	case gen == 4:
		return 64000 // Claude 4 / 4.5
	case gen > 0 && gen < 4, strings.HasPrefix(m, "claude-2"), strings.HasPrefix(m, "claude-instant"):
		return 4096
	}
	return 64000
}

func convertMessages(messages []globals.Message) []globals.Message {
	// Anthropic API requires the first message to be a user message.
	// Only user and assistant roles are allowed in the messages array.
	start := false
	result := make([]globals.Message, 0)

	for _, message := range messages {
		if message.Role == globals.System {
			continue
		}

		// The first message must be the user's. A conversation that starts
		// with an answer (a preset's greeting, a shared conversation) gets a
		// short user turn in front; the answer used to be sent as if the
		// user had said it.
		if !start {
			start = true
			if message.Role != globals.User {
				result = append(result, globals.Message{Role: globals.User, Content: "（继续）"})
			}
		}

		// Anthropic does not allow consecutive messages with the same role.
		if len(result) > 0 && result[len(result)-1].Role == message.Role {
			result[len(result)-1].Content += "\n\n" + message.Content
			result[len(result)-1].Files = append(result[len(result)-1].Files, message.Files...)
			continue
		}

		result = append(result, message)
	}

	return result
}

func (c *ChatInstance) GetMessages(props *adaptercommon.ChatProps) []Message {
	if hasTools(props) {
		return c.toolMessages(props)
	}
	if hasToolHistory(props.Message) {
		return c.plainMessages(props, flattenToolHistory(props.Message))
	}
	return c.plainMessages(props, props.Message)
}

// plainMessages converts a conversation without tool blocks.
func (c *ChatInstance) plainMessages(props *adaptercommon.ChatProps, messages []globals.Message) []Message {
	converted := convertMessages(messages)

	return utils.Each(converted, func(message globals.Message) Message {
		if len(message.Files) > 0 && message.Role == globals.User {
			// attached PDFs go first, as document blocks
			return Message{Role: message.Role, Content: append(documentBlocks(message.Files), c.userBlocks(props, message.Content)...)}
		}
		if !globals.IsVisionModel(props.Model) || message.Role != globals.User {
			return Message{
				Role:    message.Role,
				Content: message.Content,
			}
		}

		content, urls := utils.ExtractImages(message.Content, true)

		images := utils.EachNotNil(urls, func(url string) *MessageContent {
			block, ok := imageBlock(props, url)
			if !ok {
				content += "\n" + url // could not be downloaded: keep the link as text
				return nil
			}
			return &block
		})

		return Message{
			Role: message.Role,
			Content: utils.Prepend(images, MessageContent{
				Type: "text",
				Text: &content,
			}),
		}
	})
}

func (c *ChatInstance) GetSystemPrompt(
	props *adaptercommon.ChatProps,
) (prompt string) {
	// several system messages (a preset, instructions added by the site)
	// are kept apart by a blank line; they used to run together
	var parts []string
	for _, message := range props.Message {
		if message.Role == globals.System && strings.TrimSpace(message.Content) != "" {
			parts = append(parts, message.Content)
		}
	}

	return strings.Join(parts, "\n\n")
}

func (c *ChatInstance) GetChatBody(
	props *adaptercommon.ChatProps,
	stream bool,
) *ChatBody {
	messages := c.GetMessages(props)

	body := &ChatBody{
		Messages:  messages,
		MaxTokens: c.GetTokens(props, stream),
		Model:     props.Model,
		System:    c.GetSystemPrompt(props),
		Stream:    stream,

		// Do not send temperature, top_p, or top_k.
		// Claude 5 rejects non-default sampling parameters.
	}
	body.StopSequences = stopSequences(props.Stop)
	if note := responseFormatNote(props.ResponseFormat); note != "" {
		// Claude has no response_format: ask for JSON in the system prompt
		if system, _ := body.System.(string); strings.TrimSpace(system) != "" {
			body.System = system + "\n\n" + note
		} else {
			body.System = note
		}
	}
	if hasTools(props) {
		body.Tools = convertTools(props.Tools)
		body.ToolChoice = convertToolChoice(props.ToolChoice)
		if note := forcedToolNote(props.Model, body.ToolChoice); note != "" {
			// Claude 5 / Fable / Mythos think by default, and with thinking
			// Anthropic refuses a forced tool ("any" or one named tool):
			// the request failed. The choice is left to the model, which is
			// told what the caller asked for.
			body.ToolChoice = map[string]string{"type": "auto"}
			if system, _ := body.System.(string); strings.TrimSpace(system) != "" {
				body.System = system + "\n\n" + note
			} else {
				body.System = note
			}
		}
		if props.ParallelToolCalls != nil && !*props.ParallelToolCalls {
			body.ToolChoice = withoutParallelCalls(body.ToolChoice)
		}
		if (props.MaxTokens == nil || *props.MaxTokens <= 0) && body.MaxTokens < toolTokens {
			body.MaxTokens = toolTokens
		}
	}
	if effort := claudeEffort(props.Model, props.ReasoningEffort); effort != "" {
		body.OutputConfig = &OutputConfig{Effort: effort}
	}
	applyPromptCache(props, body)
	return body
}

// claudeEffort maps the thinking strength (the chat page's 省钱 / 深度, or
// reasoning_effort sent to /v1/chat/completions) to Claude's effort, on the
// models that accept it (Claude 5 family, Fable / Mythos, Opus 4.6–4.8,
// Sonnet 4.6). Lower effort means less thinking: faster and cheaper, which
// the voice call relies on. "" leaves the model's default.
func claudeEffort(model string, reasoning *string) string {
	if reasoning == nil {
		return ""
	}
	m := strings.ToLower(model)
	supported := globals.ClaudeGeneration(m) >= 5 || strings.HasPrefix(m, "claude-fable-") || strings.HasPrefix(m, "claude-mythos-")
	for _, prefix := range []string{"claude-opus-4-6", "claude-opus-4-7", "claude-opus-4-8", "claude-sonnet-4-6"} {
		supported = supported || strings.HasPrefix(m, prefix)
	}
	if !supported {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(*reasoning)) {
	case "none", "minimal", "low":
		return "low"
	case "medium":
		return "medium"
	case "high":
		return "high"
	case "xhigh":
		if strings.HasPrefix(m, "claude-opus-4-6") || strings.HasPrefix(m, "claude-sonnet-4-6") {
			return "high" // no xhigh before Opus 4.7
		}
		return "xhigh"
	case "max":
		return "max"
	}
	return ""
}

func (c *ChatInstance) ProcessLine(
	data string,
) (*globals.Chunk, error) {
	if form := processChatErrorResponse(data); form != nil && form.Error.Type != "" {
		return nil, fmt.Errorf("anthropic error: %s (type: %s)", form.Error.Message, form.Error.Type)
	}
	if form := processChatResponse(data); form != nil {
		return &globals.Chunk{
			Content: form.Delta.Text,
		}, nil
	}

	if form := processChatErrorResponse(data); form != nil {
		return &globals.Chunk{
				Content: "",
			}, fmt.Errorf(
				"anthropic error: %s (type: %s)",
				form.Error.Message,
				form.Error.Type,
			)
	}

	return &globals.Chunk{Content: ""}, nil
}

func processChatErrorResponse(data string) *ChatErrorResponse {
	if form := utils.UnmarshalForm[ChatErrorResponse](data); form != nil {
		return form
	}

	return nil
}

func processChatResponse(data string) *ChatStreamResponse {
	if form := utils.UnmarshalForm[ChatStreamResponse](data); form != nil {
		return form
	}

	return nil
}

// CreateStreamChatRequest is the stream request for Anthropic Claude.
func (c *ChatInstance) CreateStreamChatRequest(
	props *adaptercommon.ChatProps,
	hook globals.Hook,
) error {
	usage := &ResponseUsage{}
	responseID, responseModel := "", "" // what Anthropic answered with (19.104)
	complete := false
	tools := newToolStream()
	// the same Messages body goes to the Claude API or a backup line
	// (Bedrock, Vertex: platform.go), each with its address and sign-in
	body, merr := json.Marshal(c.GetChatBody(props, true))
	if merr != nil {
		return merr
	}
	ctx := props.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	request, perr := c.upstream().Prepare(ctx, props.Model, body, true, "", "", "")
	if perr != nil {
		return perr
	}
	err := utils.EventScanner(
		&utils.EventScannerProps{
			Ctx:     props.Ctx,
			Method:  "POST",
			Uri:     request.URL,
			Headers: request.Headers,
			Body:    json.RawMessage(request.Body),
			Callback: func(data string) error {
				if event := processChatResponse(data); event != nil {
					switch event.Type {
					case "message_start":
						usage.merge(event.Message.Usage)
						responseID, responseModel = event.Message.Id, event.Message.Model
					case "message_delta":
						usage.merge(event.Usage)
						if finish := finishReason(event.Delta.StopReason); finish != "" {
							chunk := &globals.Chunk{Finish: finish}
							if event.Delta.StopReason == "refusal" {
								// the safeguard category, for billing (19.98)
								chunk.Refusal = "null"
								if d := event.Delta.StopDetails; d != nil && d.Category != nil && *d.Category != "" {
									chunk.Refusal = *d.Category
								}
							}
							if err := hook(chunk); err != nil {
								return err
							}
						}
					case "message_stop":
						complete = true
					case "content_block_start", "content_block_delta", "content_block_stop":
						if chunk := tools.process(event); chunk != nil {
							return hook(chunk)
						}
					}
				}
				partial, err := c.ProcessLine(data)
				if err != nil {
					return err
				}

				return hook(partial)
			},
		},
		props.Proxy,
	)

	if err != nil {
		if form := processChatErrorResponse(err.Body); form != nil {
			if form.Error.Type == "" && form.Error.Message == "" {
				return errors.New(utils.ToMarkdownCode("json", err.Body))
			}

			return fmt.Errorf(
				"%s (type: %s)",
				form.Error.Message,
				form.Error.Type,
			)
		}

		if strings.TrimSpace(err.Body) == "" {
			// a callback error (stop, an error event in the stream) or a
			// connection error: passed on unchanged — it used to get an
			// empty code block appended and lose its identity (19.67)
			return err.Error
		}
		return fmt.Errorf("%w\n%s", err.Error, utils.ToMarkdownCode("json", err.Body))
	}

	if !complete {
		return errors.New("anthropic error: stream ended before message_stop")
	}
	return hook(&globals.Chunk{Usage: usage.normalized(), ResponseID: responseID, ResponseModel: responseModel})
}

// finishReason turns Anthropic's stop_reason into OpenAI's finish_reason
// (only the ones a client needs to know about).
func finishReason(stop string) string {
	switch stop {
	case "max_tokens", "model_context_window_exceeded":
		return "length"
	case "refusal":
		return "content_filter"
	}
	return ""
}
