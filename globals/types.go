package globals

type Hook func(data *Chunk) error

type Message struct {
	Role             string        `json:"role"`
	Content          string        `json:"content"`
	Name             *string       `json:"name,omitempty"`
	FunctionCall     *FunctionCall `json:"function_call,omitempty"`     // only `function` role
	ToolCallId       *string       `json:"tool_call_id,omitempty"`      // only `tool` role
	ToolCalls        *ToolCalls    `json:"tool_calls,omitempty"`        // only `assistant` role
	ReasoningContent *string       `json:"reasoning_content,omitempty"` // only for deepseek reasoner models

	// Files are documents (PDFs) attached to a user message with the
	// OpenAI "file" content part; adapters send them as file parts
	// (OpenAI) or document blocks (Claude). Never stored or sent as is.
	Files []FileContent `json:"-"`
	// FileRefs: where the conversation's stored PDFs are (website chat only;
	// the data is read back into Files when the conversation is used)
	FileRefs []FileRef `json:"file_refs,omitempty"`
}

// FileRef points at a stored PDF of a conversation message.
type FileRef struct {
	Name string `json:"name"`
	Hash string `json:"hash"` // sha256 of the file
	Size int    `json:"size"`
}

// FileContent is an attached document: its name, media type and base64
// data.
type FileContent struct {
	Filename  string
	MediaType string
	Data      string
}

type Chunk struct {
	Usage        *TokenUsage   `json:"usage,omitempty"`
	Content      string        `json:"content"`
	ToolCall     *ToolCalls    `json:"tool_call,omitempty"`
	FunctionCall *FunctionCall `json:"function_call,omitempty"`

	// Finish: why the model stopped, in OpenAI words ("length" when cut off
	// by the output limit, "content_filter"); "" when not told
	Finish string `json:"finish,omitempty"`
	// Refusal: the category of a provider safeguard refusal ("cyber",
	// "bio"..., "null" when it names none); "" when not a refusal (19.98)
	Refusal string `json:"refusal,omitempty"`

	// Video results: what the upstream charged (USD) and the seconds made.
	Cost    *float64 `json:"cost,omitempty"`
	Seconds *int     `json:"seconds,omitempty"`

	// ResponseID / ResponseModel: the id and model the provider answered
	// with (msg_..., chatcmpl-..., resp_...), kept with the usage record so
	// users can see the answer came from the provider (19.104). Sent only on
	// the last chunk of a successful attempt; never sent to clients.
	ResponseID    string `json:"-"`
	ResponseModel string `json:"-"`
}

type ChatSegmentResponse struct {
	Conversation int64   `json:"conversation"`
	Quota        float32 `json:"quota"`
	// Frozen is the quota held for this reply while it is generated; the
	// final message's Quota is what was actually charged.
	Frozen  float32 `json:"frozen,omitempty"`
	Keyword string  `json:"keyword"`
	Message string  `json:"message"`
	End     bool    `json:"end"`
	Plan    bool    `json:"plan"`
	// Retry: a Claude request failed on the provider's side (not charged);
	// the website offers to answer again with a GPT or a Gemini model (19.65)
	Retry bool `json:"retry,omitempty"`
	// Regenerate: a video failed after the provider had started it (not
	// charged, not made again automatically); the website asks the user
	// whether to make it again (19.66)
	Regenerate bool `json:"regenerate,omitempty"`
}

type GenerationSegmentResponse struct {
	Quota   float32 `json:"quota"`
	Message string  `json:"message"`
	Hash    string  `json:"hash"`
	End     bool    `json:"end"`
	Error   string  `json:"error"`
}

type ListModels struct {
	Object string           `json:"object"`
	Data   []ListModelsItem `json:"data"`
}

type ListModelsItem struct {
	Id      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

type ProxyConfig struct {
	ProxyType int    `json:"proxy_type" mapstructure:"proxytype"`
	Proxy     string `json:"proxy" mapstructure:"proxy"`
	Username  string `json:"username" mapstructure:"username"`
	Password  string `json:"password" mapstructure:"password"`
}
