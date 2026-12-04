package openai

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"chat/utils"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

func (c *ChatInstance) GetChatEndpoint(props *adaptercommon.ChatProps) string {
	if base, ok := geminiBase(c.GetEndpoint()); ok {
		return base + "/chat/completions"
	}
	if props.Model == globals.GPT3TurboInstruct {
		return fmt.Sprintf("%s/v1/completions", c.GetEndpoint())
	}
	return fmt.Sprintf("%s/v1/chat/completions", c.GetEndpoint())
}

func (c *ChatInstance) GetCompletionPrompt(messages []globals.Message) string {
	result := ""
	for _, message := range messages {
		result += fmt.Sprintf("%s: %s\n", message.Role, message.Content)
	}
	return result
}

func (c *ChatInstance) GetLatestPrompt(props *adaptercommon.ChatProps) string {
	if len(props.Message) == 0 {
		return ""
	}
	return props.Message[len(props.Message)-1].Content
}

func (c *ChatInstance) GetChatBody(props *adaptercommon.ChatProps, stream bool) interface{} {
	// This adapter is also used by third-party APIs that may reject this option.
	// Request it on official endpoints that document it; still consume usage
	// from other APIs.
	var streamOptions *StreamOptions
	endpoint, parseErr := url.Parse(c.GetEndpoint())
	if stream && parseErr == nil && supportsStreamUsage(endpoint.Hostname()) {
		streamOptions = &StreamOptions{IncludeUsage: true}
	}
	if props.Model == globals.GPT3TurboInstruct {
		return CompletionRequest{
			StreamOptions: streamOptions,
			Model:         props.Model,
			Prompt:        c.GetCompletionPrompt(props.Message),
			MaxToken:      props.MaxTokens,
			Stream:        stream,
		}
	}

	messages := formatMessages(props)

	// Reasoning models use max_completion_tokens instead of max_tokens.
	// GPT-6 family (Astra, Sol, Luna, 6.1 ...): OpenAI's GPT-6 guide says to
	// remove temperature and top_p when reasoning effort is not none.
	isGPT6Model := isGPT6Family(props.Model)

	// xAI Grok: max_tokens is deprecated in favour of max_completion_tokens,
	// and reasoning models reject presence_penalty, frequency_penalty and stop.
	isGrok := isGrokModel(props.Model)

	isNewModel := (len(props.Model) >= 2 &&
		(props.Model[:2] == "o1" || props.Model[:2] == "o3" || props.Model[:2] == "o4")) ||
		strings.HasPrefix(props.Model, "gpt-5") ||
		isGPT6Model

	var temperature *float32
	if isNewModel {
		temp := float32(1.0)
		temperature = &temp
	} else {
		temperature = props.Temperature
	}

	request := ChatRequest{
		StreamOptions:    streamOptions,
		Model:            props.Model,
		Messages:         messages,
		Stream:           stream,
		PresencePenalty:  props.PresencePenalty,
		FrequencyPenalty: props.FrequencyPenalty,
		Temperature:      temperature,
		TopP:             props.TopP,
		Tools:            props.Tools,
		ToolChoice:       props.ToolChoice,
	}

	// Omit unsupported sampling parameters for the GPT-6 family.
	if isGPT6Model {
		request.Temperature = nil
		request.TopP = nil
	}

	// Omit penalties that Grok reasoning models reject.
	if isGrok {
		request.PresencePenalty = nil
		request.FrequencyPenalty = nil
	}

	if isNewModel || isGrok {
		request.MaxCompletionTokens = props.MaxTokens
	} else {
		request.MaxToken = props.MaxTokens
	}

	if isGeminiModel(props.Model) {
		applyGemini(&request, props)
		return request
	}

	// Options clients set for agents and structured output. stop is left
	// out for reasoning models, which reject it (it used to be dropped for
	// every model); reasoning_effort only goes to OpenAI reasoning models;
	// parallel_tool_calls is only allowed together with tools.
	request.ResponseFormat = props.ResponseFormat
	if !isNewModel && !isGrok {
		request.Stop = props.Stop
	}
	if isNewModel {
		request.ReasoningEffort = props.ReasoningEffort
	}
	if props.Tools != nil && len(*props.Tools) > 0 {
		request.ParallelToolCalls = props.ParallelToolCalls
		// OpenAI refuses function tools with reasoning on Chat Completions
		// for the GPT-6 family ("use /v1/responses or set reasoning_effort
		// to 'none'"), and reasoning is on by default, so agents using the
		// OpenAI format always failed. Tool requests run without reasoning
		// here; agents that need it can use /v1/responses.
		if isGPT6Model {
			if props.ReasoningEffort != nil && *props.ReasoningEffort != "none" {
				globals.Info(fmt.Sprintf("[openai] %s: reasoning_effort %q replaced by \"none\" (function tools need it on chat completions)", props.Model, *props.ReasoningEffort))
			}
			none := "none"
			request.ReasoningEffort = &none
		}
	}

	// OpenAI caches prompts by itself; requests that share a prompt_cache_key
	// are routed to the same cache, so every turn of a conversation (and
	// every step of an agent) gets a key made from how it starts.
	if parseErr == nil && supportsPromptCacheKey(endpoint.Hostname()) && !isGrok {
		request.PromptCacheKey = conversationCacheKey(props)
	}

	return request
}

// supportsPromptCacheKey: the official OpenAI API documents
// prompt_cache_key; other OpenAI-compatible APIs may reject it.
func supportsPromptCacheKey(host string) bool {
	return strings.ToLower(host) == "api.openai.com"
}

// conversationCacheKey identifies a conversation by its model, system
// prompt and first user message (a hash: nothing about the user is sent).
func conversationCacheKey(props *adaptercommon.ChatProps) string {
	system, first := "", ""
	for _, m := range props.Message {
		switch {
		case m.Role == globals.System:
			system += m.Content
		case first == "" && m.Role == globals.User:
			first = m.Content
		}
	}
	return "coai-" + utils.PromptKey(props.Model, system, first)[:24]
}

// streamUsageHosts are official endpoints documented to support
// stream_options.include_usage on Chat Completions.
var streamUsageHosts = map[string]bool{
	"api.openai.com":                    true,
	"api.x.ai":                          true,
	"us.api.x.ai":                       true,
	"generativelanguage.googleapis.com": true,
}

func supportsStreamUsage(host string) bool {
	return streamUsageHosts[strings.ToLower(host)]
}

// isGPT6Family: GPT-6 and later generations (gpt-7...), which take the same
// request rules (no sampling parameters, max_completion_tokens, reasoning
// effort), so a new generation does not fall back to the legacy rules.
func isGPT6Family(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(m, "gpt-6") || strings.HasPrefix(m, "gpt-7") || strings.HasPrefix(m, "gpt-8")
}

func isGrokModel(model string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "grok-")
}

// CreateChatRequest is the native http request body for openai.
func (c *ChatInstance) CreateChatRequest(props *adaptercommon.ChatProps) (string, error) {
	if globals.IsOpenAIDalleModel(props.Model) {
		content, usage, err := c.CreateImage(props)
		if err == nil && usage != nil && props.Buffer != nil {
			props.Buffer.WriteChunk(&globals.Chunk{Usage: usage})
		}
		return content, err
	}

	res, err := utils.Post(
		c.GetChatEndpoint(props),
		c.GetHeader(),
		c.GetChatBody(props, false),
		props.Proxy,
	)

	if err != nil {
		return "", fmt.Errorf("openai error: %s", err.Error())
	}
	if res == nil {
		return "", errors.New("openai error: empty response")
	}

	data := utils.MapToStruct[ChatResponse](res)
	if data == nil {
		return "", fmt.Errorf("openai error: cannot parse response")
	} else if data.Error.Message != "" {
		return "", fmt.Errorf("openai error: %s", data.Error.Message)
	}

	if len(data.Choices) == 0 {
		return "", errors.New("openai error: no choices")
	}
	if props.Buffer != nil {
		props.Buffer.WriteChunk(&globals.Chunk{Usage: data.Usage.normalized(), ResponseID: data.ID, ResponseModel: data.Model})
	}
	return data.Choices[0].Message.Content, nil
}

func hideRequestId(message string) string {
	exp := regexp.MustCompile(`\(request id: [a-zA-Z0-9]+\)`)
	return exp.ReplaceAllString(message, "")
}

// CreateStreamChatRequest is the stream response body for openai.
func (c *ChatInstance) CreateStreamChatRequest(props *adaptercommon.ChatProps, callback globals.Hook) error {
	if globals.IsOpenAIDalleModel(props.Model) {
		content, usage, err := c.CreateImage(props)
		if err != nil {
			return err
		}
		if err := callback(&globals.Chunk{Content: content}); err != nil {
			return err
		}
		if usage != nil {
			return callback(&globals.Chunk{Usage: usage})
		}
		return nil
	}

	isCompletionType := props.Model == globals.GPT3TurboInstruct

	ticks := 0
	usage := &globals.TokenUsage{}
	responseID, responseModel := "", ""
	err := utils.EventScanner(&utils.EventScannerProps{
		Ctx:     props.Ctx,
		Method:  "POST",
		Uri:     c.GetChatEndpoint(props),
		Headers: c.GetHeader(),
		Body:    c.GetChatBody(props, true),
		Callback: func(data string) error {
			ticks += 1

			partial, err := c.ProcessLine(data, isCompletionType)
			if err != nil {
				return err
			}
			usage.Merge(partial.Usage)
			partial.Usage = nil
			// the provider's id and model go out with the usage, once the
			// stream has succeeded (19.104)
			if responseID == "" {
				responseID, responseModel = partial.ResponseID, partial.ResponseModel
			}
			partial.ResponseID, partial.ResponseModel = "", ""
			return callback(partial)
		},
	}, props.Proxy)

	if err != nil {
		if form := processChatErrorResponse(err.Body); form != nil {
			if form.Error.Type == "" && form.Error.Message == "" {
				return errors.New(utils.ToMarkdownCode("json", err.Body))
			}

			msg := fmt.Sprintf("%s (type: %s)", form.Error.Message, form.Error.Type)
			return errors.New(hideRequestId(msg))
		}
		return err.Error
	}

	if ticks == 0 {
		return errors.New("no response")
	}

	// Publish one cumulative report only after a successful stream. A failed
	// attempt must not leak its counts into a retry or a different channel.
	return callback(&globals.Chunk{Usage: usage, ResponseID: responseID, ResponseModel: responseModel})
}
