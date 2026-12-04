package manager

import (
	"bytes"
	"chat/globals"
	"chat/utils"
	"encoding/base64"
	"fmt"
	"path"
	"strings"
	"unicode/utf8"
)

type Message struct {
	Role         string                `json:"role,omitempty"`
	Content      interface{}           `json:"content"`
	Name         *string               `json:"name,omitempty"`
	FunctionCall *globals.FunctionCall `json:"function_call,omitempty"` // only `function` role
	ToolCallId   *string               `json:"tool_call_id,omitempty"`  // only `tool` role
	ToolCalls    *globals.ToolCalls    `json:"tool_calls,omitempty"`    // only `assistant` role
}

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

// FilePart is the OpenAI "file" content part: file_data is a data URL
// (data:application/pdf;base64,...) or plain base64.
type FilePart struct {
	Filename string `json:"filename"`
	FileData string `json:"file_data"`
	FileId   string `json:"file_id"`
}

type MessageContents []MessageContent

type RelayForm struct {
	Model             string                 `json:"model" binding:"required"`
	Messages          []Message              `json:"messages" binding:"required"`
	Stream            bool                   `json:"stream"`
	MaxTokens         *int                   `json:"max_tokens"`
	PresencePenalty   *float32               `json:"presence_penalty"`
	FrequencyPenalty  *float32               `json:"frequency_penalty"`
	RepetitionPenalty *float32               `json:"repetition_penalty"`
	Temperature       *float32               `json:"temperature"`
	TopP              *float32               `json:"top_p"`
	TopK              *int                   `json:"top_k"`
	Tools             *globals.FunctionTools `json:"tools"`
	ToolChoice        *interface{}           `json:"tool_choice"`
	Official          bool                   `json:"official"`

	// newer OpenAI clients send max_completion_tokens instead of max_tokens
	MaxCompletionTokens *int        `json:"max_completion_tokens"`
	Stop                interface{} `json:"stop"` // a string or a list
	ResponseFormat      interface{} `json:"response_format"`
	ReasoningEffort     *string     `json:"reasoning_effort"`
	ParallelToolCalls   *bool       `json:"parallel_tool_calls"`

	LongCache bool `json:"-"` // the user's long cache switch (set by the handler)
	Knowledge bool `json:"-"` // knowledge passages were added to the last message

	// video models
	VideoSeconds     *int   `json:"video_seconds,omitempty"`
	VideoResolution  string `json:"video_resolution,omitempty"`
	VideoAspectRatio string `json:"video_aspect_ratio,omitempty"`
}

type Choice struct {
	Index        int             `json:"index"`
	Message      globals.Message `json:"message"`
	FinishReason string          `json:"finish_reason"`
}

type StreamMessage struct {
	Role         *string               `json:"role"`
	Content      string                `json:"content"`
	Name         *string               `json:"name,omitempty"`
	FunctionCall *globals.FunctionCall `json:"function_call,omitempty"` // only `function` role
	ToolCallId   *string               `json:"tool_call_id,omitempty"`  // only `tool` role
	ToolCalls    *globals.ToolCalls    `json:"tool_calls,omitempty"`    // only `assistant` role
}

type Usage struct {
	Source           string `json:"source,omitempty"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	TotalTokens      int    `json:"total_tokens"`
}

type RelayResponse struct {
	Id      string   `json:"id"`
	Object  string   `json:"object"`
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
	Usage   Usage    `json:"usage"`
	Quota   *float32 `json:"quota,omitempty"`
}

type ChoiceDelta struct {
	Index        int         `json:"index"`
	Delta        Message     `json:"delta"`
	FinishReason interface{} `json:"finish_reason"`
}

type RelayStreamResponse struct {
	Id      string        `json:"id"`
	Object  string        `json:"object"`
	Created int64         `json:"created"`
	Model   string        `json:"model"`
	Choices []ChoiceDelta `json:"choices"`
	Usage   Usage         `json:"usage"`
	Quota   *float32      `json:"quota,omitempty"`
	Error   error         `json:"error,omitempty"`
}

type RelayErrorResponse struct {
	Error TranshipmentError `json:"error"`
}

type TranshipmentError struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

type RelayImageForm struct {
	Model         string `json:"model"`
	Prompt        string `json:"prompt"`
	N             *int   `json:"n,omitempty"`
	Size          string `json:"size,omitempty"`
	Quality       string `json:"quality,omitempty"`
	Background    string `json:"background,omitempty"`
	OutputFormat  string `json:"output_format,omitempty"`
	InputFidelity string `json:"input_fidelity,omitempty"` // edits only
	Mask          string `json:"-"`                        // edits only, data URL
}

type RelayImageData struct {
	Url     string `json:"url,omitempty"`
	B64Json string `json:"b64_json,omitempty"`
}

type RelayImageResponse struct {
	Created int64            `json:"created"`
	Data    []RelayImageData `json:"data"`
}

type RelayVideoForm struct {
	Model          string  `json:"model"`
	Prompt         string  `json:"prompt" binding:"required"`
	Seconds        *string `json:"seconds,omitempty"`
	Duration       *int    `json:"duration,omitempty"` // xAI name for seconds
	Size           *string `json:"size,omitempty"`
	Resolution     *string `json:"resolution,omitempty"`   // 480p, 720p, 1080p
	AspectRatio    *string `json:"aspect_ratio,omitempty"` // 16:9, 9:16, 1:1, ...
	InputReference *string `json:"input_reference,omitempty"`
}

type RelayVideoError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type RelayVideoJob struct {
	CompletedAt        *int64           `json:"completed_at,omitempty"`
	CreatedAt          int64            `json:"created_at"`
	Error              *RelayVideoError `json:"error,omitempty"`
	ExpiresAt          *int64           `json:"expires_at,omitempty"`
	Id                 string           `json:"id"`
	Model              string           `json:"model"`
	Object             string           `json:"object"`
	Progress           *int             `json:"progress,omitempty"`
	Prompt             string           `json:"prompt"`
	RemixedFromVideoId *string          `json:"remixed_from_video_id,omitempty"`
	Seconds            string           `json:"seconds"`
	Size               string           `json:"size"`
	Status             string           `json:"status"`
}

func transformContent(content interface{}) string {
	text, _, _ := transformParts(content)
	return text
}

const (
	maxFileBytes  = 32 << 20 // per attached file
	maxFilesBytes = 48 << 20 // all files of a request
)

// transformParts flattens a message's content into text (image URLs
// inline, as the adapters expect) and its attached files. PDFs are kept
// as files; text files (txt, md, csv, json, code ...) are written into the
// text, so every model can read them; image files go the image way.
func transformParts(content interface{}) (string, []globals.FileContent, error) {
	switch v := content.(type) {
	case string:
		return v, nil, nil
	case nil:
		return "", nil, nil
	}
	data := utils.MapToStruct[MessageContents](content)
	if data == nil || len(*data) == 0 {
		return "", nil, nil
	}
	var result strings.Builder
	var files []globals.FileContent
	for _, part := range *data {
		if part.Text != nil {
			result.WriteString(*part.Text)
		}
		if part.ImageUrl != nil {
			result.WriteString(fmt.Sprintf(" %s ", part.ImageUrl.Url))
		}
		if part.File == nil {
			continue
		}
		f := part.File
		if f.FileId != "" && f.FileData == "" {
			return "", nil, fmt.Errorf("file_id is not supported here: send the file itself as file_data (base64) (不支持 file_id，请直接用 file_data 发送文件内容)")
		}
		mediaType, payload := splitDataURL(f.FileData)
		if mediaType == "" {
			mediaType = mediaTypeOf(f.Filename)
		}
		raw, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return "", nil, fmt.Errorf("file %q: file_data is not valid base64", f.Filename)
		}
		if len(raw) > maxFileBytes {
			return "", nil, fmt.Errorf("file %q is larger than 32 MB (文件超过 32 MB)", f.Filename)
		}
		switch {
		case mediaType == "application/pdf" || bytes.HasPrefix(raw, []byte("%PDF")):
			files = append(files, globals.FileContent{Filename: f.Filename, MediaType: "application/pdf", Data: payload})
		case strings.HasPrefix(mediaType, "image/"):
			result.WriteString(fmt.Sprintf(" data:%s;base64,%s ", mediaType, payload))
		case isTextType(mediaType):
			if !utf8.Valid(raw) {
				return "", nil, fmt.Errorf("file %q is not UTF-8 text", f.Filename)
			}
			name := f.Filename
			if name == "" {
				name = "file"
			}
			result.WriteString(fmt.Sprintf("\n\n--- %s ---\n%s\n--- end of %s ---\n", name, raw, name))
		default:
			return "", nil, fmt.Errorf("file %q (%s) is not supported: send PDF, text or image files (只支持 PDF、文本和图片文件；Word / Excel 请先另存为 PDF)", f.Filename, mediaType)
		}
	}
	return result.String(), files, nil
}

func splitDataURL(value string) (mediaType, payload string) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "data:") {
		if comma := strings.Index(value, ","); comma > 0 {
			meta := value[5:comma]
			mediaType = strings.ToLower(strings.TrimSuffix(strings.Split(meta, ";")[0], ";"))
			return mediaType, value[comma+1:]
		}
	}
	return "", value
}

var textExtensions = map[string]bool{
	".txt": true, ".md": true, ".markdown": true, ".csv": true, ".tsv": true, ".json": true, ".jsonl": true,
	".xml": true, ".html": true, ".htm": true, ".yaml": true, ".yml": true, ".log": true, ".ini": true, ".toml": true,
	".py": true, ".go": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true, ".java": true, ".c": true,
	".h": true, ".cpp": true, ".cs": true, ".rb": true, ".php": true, ".rs": true, ".sh": true, ".sql": true, ".css": true,
}

func mediaTypeOf(filename string) string {
	ext := strings.ToLower(path.Ext(filename))
	switch {
	case ext == ".pdf":
		return "application/pdf"
	case ext == ".png":
		return "image/png"
	case ext == ".jpg" || ext == ".jpeg":
		return "image/jpeg"
	case ext == ".webp":
		return "image/webp"
	case ext == ".gif":
		return "image/gif"
	case textExtensions[ext]:
		return "text/plain"
	}
	return "application/octet-stream"
}

func isTextType(mediaType string) bool {
	return strings.HasPrefix(mediaType, "text/") || mediaType == "application/json" || mediaType == "application/xml" ||
		mediaType == "application/x-yaml" || mediaType == "application/yaml" || mediaType == "application/javascript"
}

// transformChecked is transform that reports bad file parts.
func transformChecked(m []Message) ([]globals.Message, error) {
	messages := make([]globals.Message, 0, len(m))
	total := 0
	for _, v := range m {
		content, files, err := transformParts(v.Content)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			total += len(f.Data) * 3 / 4
		}
		if total > maxFilesBytes {
			return nil, fmt.Errorf("the attached files are larger than 48 MB in total (附件合计超过 48 MB)")
		}
		role := v.Role
		if role == "developer" {
			role = globals.System
		}
		messages = append(messages, globals.Message{
			Role:         role,
			Content:      content,
			Name:         v.Name,
			FunctionCall: v.FunctionCall,
			ToolCallId:   v.ToolCallId,
			ToolCalls:    v.ToolCalls,
			Files:        files,
		})
	}
	return messages, nil
}

// withFilesForEstimate adds the attached documents to the messages used to
// estimate the hold (upstreams bill each PDF page as text plus an image, a
// few thousand tokens): about one token per 12 bytes, at most 300,000.
func withFilesForEstimate(messages []globals.Message) []globals.Message {
	size := 0
	for _, m := range messages {
		for _, f := range m.Files {
			size += len(f.Data) * 3 / 4
		}
	}
	if size == 0 {
		return messages
	}
	tokens := size/12 + 1000
	if tokens > 300000 {
		tokens = 300000
	}
	out := append([]globals.Message{}, messages...)
	return append(out, globals.Message{Role: globals.User, Content: strings.Repeat(" x", tokens)})
}

// stopList reads OpenAI's stop (a string or a list of strings).
func stopList(stop interface{}) []string {
	var list []string
	switch v := stop.(type) {
	case string:
		list = []string{v}
	case []interface{}:
		for _, item := range v {
			if s, ok := item.(string); ok {
				list = append(list, s)
			}
		}
	}
	result := make([]string, 0, len(list))
	for _, s := range list {
		if s != "" {
			result = append(result, s)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func transform(m []Message) []globals.Message {
	messages, _ := transformChecked(m)
	return messages
}
