package openai

import "chat/globals"

type ImageUrl struct {
	Url    string  `json:"url"`
	Detail *string `json:"detail,omitempty"`
}

type MessageContent struct {
	Type     string    `json:"type"`
	Text     *string   `json:"text,omitempty"`
	ImageUrl *ImageUrl `json:"image_url,omitempty"`
	File     *FilePart `json:"file,omitempty"`
}

// FilePart is a document sent inline (a PDF as a data URL).
type FilePart struct {
	Filename string `json:"filename,omitempty"`
	FileData string `json:"file_data"`
}

type MessageContents []MessageContent

type Message struct {
	Role             string                `json:"role"`
	Content          MessageContents       `json:"content"`
	Name             *string               `json:"name,omitempty"`
	FunctionCall     *globals.FunctionCall `json:"function_call,omitempty"` // only `function` role
	ToolCallId       *string               `json:"tool_call_id,omitempty"`  // only `tool` role
	ToolCalls        *globals.ToolCalls    `json:"tool_calls,omitempty"`    // only `assistant` role
	ReasoningContent *string               `json:"reasoning,omitempty"`     // only for claude reasoning models
}

// ChatRequest is the request body for openai
type ChatRequest struct {
	StreamOptions       *StreamOptions         `json:"stream_options,omitempty"`
	Model               string                 `json:"model"`
	Messages            interface{}            `json:"messages"`
	MaxToken            *int                   `json:"max_tokens,omitempty"`
	MaxCompletionTokens *int                   `json:"max_completion_tokens,omitempty"`
	Stream              bool                   `json:"stream"`
	PresencePenalty     *float32               `json:"presence_penalty,omitempty"`
	FrequencyPenalty    *float32               `json:"frequency_penalty,omitempty"`
	Temperature         *float32               `json:"temperature,omitempty"`
	TopP                *float32               `json:"top_p,omitempty"`
	Tools               *globals.FunctionTools `json:"tools,omitempty"`
	ToolChoice          *interface{}           `json:"tool_choice,omitempty"` // string or object
	ParallelToolCalls   *bool                  `json:"parallel_tool_calls,omitempty"`
	Stop                []string               `json:"stop,omitempty"`
	ResponseFormat      interface{}            `json:"response_format,omitempty"`
	ReasoningEffort     *string                `json:"reasoning_effort,omitempty"`
	PromptCacheKey      string                 `json:"prompt_cache_key,omitempty"`
}

// CompletionRequest is the request body for openai completion
type CompletionRequest struct {
	StreamOptions *StreamOptions `json:"stream_options,omitempty"`
	Model         string         `json:"model"`
	Prompt        string         `json:"prompt"`
	MaxToken      *int           `json:"max_tokens,omitempty"`
	Stream        bool           `json:"stream"`
}

// ChatResponse is the native http request body for openai
type ChatResponse struct {
	Usage   *ResponseUsage `json:"usage,omitempty"`
	ID      string         `json:"id"`
	Object  string         `json:"object"`
	Created int64          `json:"created"`
	Model   string         `json:"model"`
	Choices []struct {
		Index        int             `json:"index"`
		Message      globals.Message `json:"message"`
		FinishReason string          `json:"finish_reason"`
	} `json:"choices"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

// ChatStreamResponse is the stream response body for openai
type ChatStreamResponse struct {
	Usage   *ResponseUsage `json:"usage,omitempty"`
	ID      string         `json:"id"`
	Object  string         `json:"object"`
	Created int64          `json:"created"`
	Model   string         `json:"model"`
	Choices []struct {
		Delta        globals.Message `json:"delta"`
		Index        int             `json:"index"`
		FinishReason string          `json:"finish_reason"`
	} `json:"choices"`
}

// CompletionResponse is the native http request body / stream response body for openai completion
type CompletionResponse struct {
	Usage   *ResponseUsage `json:"usage,omitempty"`
	ID      string         `json:"id"`
	Object  string         `json:"object"`
	Created int64          `json:"created"`
	Model   string         `json:"model"`
	Choices []struct {
		Text  string `json:"text"`
		Index int    `json:"index"`
	} `json:"choices"`
}

type ChatStreamErrorResponse struct {
	Error struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

type ImageSize string

// ImageRequest is the request body for openai dalle image generation
type ImageRequest struct {
	Model          string    `json:"model"`
	Prompt         string    `json:"prompt"`
	Size           ImageSize `json:"size,omitempty"`
	N              int       `json:"n"`
	ResponseFormat string    `json:"response_format,omitempty"`
	Quality        string    `json:"quality,omitempty"`
	Background     string    `json:"background,omitempty"`
	OutputFormat   string    `json:"output_format,omitempty"`
}

// ImageUsage is the token usage reported by GPT image models.
type ImageUsage struct {
	InputTokens  *int `json:"input_tokens"`
	OutputTokens *int `json:"output_tokens"`
	TotalTokens  *int `json:"total_tokens"`
}

type ImageResponse struct {
	Data []struct {
		Url     string `json:"url,omitempty"`
		B64Json string `json:"b64_json,omitempty"`
	} `json:"data"`
	Usage *ImageUsage `json:"usage,omitempty"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

var (
	ImageSize256  ImageSize = "256x256"
	ImageSize512  ImageSize = "512x512"
	ImageSize1024 ImageSize = "1024x1024"
)
