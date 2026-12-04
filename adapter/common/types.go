package adaptercommon

import (
	"chat/globals"
	"chat/utils"
	"context"
)

type RequestProps struct {
	Current int                 `json:"-"`
	Group   string              `json:"-"`
	Proxy   globals.ProxyConfig `json:"-"`
}

type VideoProps struct {
	RequestProps

	Model         string `json:"model,omitempty"`
	OriginalModel string `json:"-"`

	Prompt         string  `json:"prompt"`
	Seconds        *string `json:"seconds,omitempty"`
	Size           *string `json:"size,omitempty"`
	InputReference *string `json:"input_reference,omitempty"`
	Resolution     *string `json:"resolution,omitempty"`   // xAI: 480p, 720p, 1080p
	AspectRatio    *string `json:"aspect_ratio,omitempty"` // xAI: 16:9, 9:16, 1:1, ...

	User    string `json:"-"`
	OwnerID int64  `json:"-"` // user id; generated videos are stored per user

	// Background jobs (/v1/videos): the id the video is stored and shown
	// under, and a callback with the upstream job id once it is known.
	JobID     string             `json:"-"`
	OnStarted func(string) error `json:"-"`

	// the channel and key (a fingerprint, never the key) that started the
	// job, so a restart follows it on the same ones (19.71)
	ChannelID   int    `json:"-"`
	UpstreamKey string `json:"-"`
}

type ChatProps struct {
	RequestProps

	Model         string `json:"model,omitempty"`
	OriginalModel string `json:"-"`
	// NoBackup: the account turned off the backup lines for Claude
	// (Bedrock, Vertex; 19.64)
	NoBackup bool `json:"-"`

	Message           []globals.Message      `json:"messages,omitempty"`
	MaxTokens         *int                   `json:"max_tokens,omitempty"`
	PresencePenalty   *float32               `json:"presence_penalty,omitempty"`
	FrequencyPenalty  *float32               `json:"frequency_penalty,omitempty"`
	RepetitionPenalty *float32               `json:"repetition_penalty,omitempty"`
	Temperature       *float32               `json:"temperature,omitempty"`
	TopP              *float32               `json:"top_p,omitempty"`
	TopK              *int                   `json:"top_k,omitempty"`
	Tools             *globals.FunctionTools `json:"tools,omitempty"`
	ToolChoice        *interface{}           `json:"tool_choice,omitempty"`
	Stop              []string               `json:"stop,omitempty"`
	ResponseFormat    interface{}            `json:"response_format,omitempty"`
	ReasoningEffort   *string                `json:"reasoning_effort,omitempty"`
	ParallelToolCalls *bool                  `json:"parallel_tool_calls,omitempty"`
	// LongCache: the user lets a conversation that comes back after a
	// pause of 5-60 minutes be cached for an hour (Claude).
	LongCache bool `json:"-"`
	// Knowledge: the last message carries passages of the user's knowledge
	// base, which the next request will not repeat (so it is not cached).
	Knowledge    bool          `json:"-"`
	ImageOptions *ImageOptions `json:"image_options,omitempty"`
	Buffer       *utils.Buffer `json:"-"`
	// Ctx ends the upstream request when it is cancelled: the website user
	// pressed stop, or the API client went away. Without it the model kept
	// working (and thinking, paid by the site) until its answer was done.
	Ctx context.Context `json:"-"`
}

// ImageOptions are optional parameters of the OpenAI images API, passed on
// for image models by /v1/images/generations and /v1/images/edits. Empty
// fields are left to the upstream default.
type ImageOptions struct {
	Size          string `json:"size,omitempty"`
	Quality       string `json:"quality,omitempty"`
	Background    string `json:"background,omitempty"`
	OutputFormat  string `json:"output_format,omitempty"`
	InputFidelity string `json:"input_fidelity,omitempty"`
	Mask          string `json:"mask,omitempty"` // data URL, edits only
}

func (c *ChatProps) SetupBuffer(buf *utils.Buffer) {
	buf.SetPrompts(c)
	c.Buffer = buf
}

func CreateChatProps(props *ChatProps, buffer *utils.Buffer) *ChatProps {
	props.SetupBuffer(buffer)
	return props
}

func CreateVideoProps(props *VideoProps) *VideoProps {
	return props
}
