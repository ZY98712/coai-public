package claude

// ChatBody is the request body for anthropic claude

type Message struct {
	Role    string      `json:"role"`
	Content interface{} `json:"content"`
}

type MessageImage struct {
	Type      string      `json:"type"`
	MediaType interface{} `json:"media_type"`
	Data      interface{} `json:"data"`
}

type MessageContent struct {
	Type   string        `json:"type"`
	Text   *string       `json:"text,omitempty"`
	Source *MessageImage `json:"source,omitempty"`
	Title  string        `json:"title,omitempty"` // document

	// tool_use
	Id    string      `json:"id,omitempty"`
	Name  string      `json:"name,omitempty"`
	Input interface{} `json:"input,omitempty"`

	// tool_result
	ToolUseId string      `json:"tool_use_id,omitempty"`
	Content   interface{} `json:"content,omitempty"`

	CacheControl *CacheControl `json:"cache_control,omitempty"`
}

type Tool struct {
	Name         string        `json:"name"`
	Description  string        `json:"description,omitempty"`
	InputSchema  interface{}   `json:"input_schema"`
	CacheControl *CacheControl `json:"cache_control,omitempty"`
}

// CacheControl marks the end of a prompt prefix for Claude to cache.
type CacheControl struct {
	Type string `json:"type"`
	TTL  string `json:"ttl,omitempty"` // "1h"; empty is Claude's default 5 minutes
}

type ChatBody struct {
	Messages      []Message   `json:"messages"`
	MaxTokens     int         `json:"max_tokens"`
	Model         string      `json:"model"`
	System        interface{} `json:"system"` // a string, or text blocks when cached
	Stream        bool        `json:"stream"`
	Tools         []Tool      `json:"tools,omitempty"`
	StopSequences []string    `json:"stop_sequences,omitempty"`
	ToolChoice    interface{} `json:"tool_choice,omitempty"`
	Temperature   *float32    `json:"temperature,omitempty"`
	TopP          *float32    `json:"top_p,omitempty"`
	TopK          *int        `json:"top_k,omitempty"`
	// OutputConfig carries the effort (how much the model thinks), set
	// from the thinking strength (reasoning_effort) on models that take it.
	OutputConfig *OutputConfig `json:"output_config,omitempty"`
}

type OutputConfig struct {
	Effort string `json:"effort,omitempty"`
}

type ChatStreamResponse struct {
	Usage   *ResponseUsage `json:"usage"`
	Message struct {
		Id    string         `json:"id"`
		Model string         `json:"model"`
		Usage *ResponseUsage `json:"usage"`
	} `json:"message"`
	Type  string `json:"type"`
	Index int    `json:"index"`
	Delta struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		PartialJson string `json:"partial_json"`
		StopReason  string `json:"stop_reason"` // message_delta
		StopDetails *struct {
			Category *string `json:"category"`
		} `json:"stop_details"` // message_delta of a refusal (19.98)
	} `json:"delta"`
	ContentBlock struct {
		Type string `json:"type"`
		Id   string `json:"id"`
		Name string `json:"name"`
	} `json:"content_block"`
}

type ChatErrorResponse struct {
	Error struct {
		Type    string `json:"type" binding:"required"`
		Message string `json:"message"`
	} `json:"error"`
}
