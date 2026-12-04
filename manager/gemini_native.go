package manager

import (
	"bytes"
	"chat/admin"
	"chat/globals"
	"chat/utils"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Gemini API format (19.108): /v1beta/models/{model}:generateContent,
// :streamGenerateContent and :countTokens, and the Gemini-style model list,
// for Gemini CLI (GOOGLE_GEMINI_BASE_URL), Antigravity in its default mode
// (and its JetBrains / Zed agent mode, which only speaks this format) and
// programs using Google's GenAI SDKs with this site as the base URL.
//
// The request is converted to a Chat Completions body and handled by
// ChatRelayAPI unchanged: the same key checks, moderation, routing, holds
// and billing as /v1/chat/completions, and every chat model on the site
// (Claude and GPT too, not only Gemini). The answer is converted back while
// it is written (geminiWriter).
//
// Formats checked against what the clients send (Gemini CLI 0.72.0 and
// Antigravity CLI 1.5.23, captured 2026-12-03) and the parser of Google's
// GenAI SDK: a stream event must match `^\s*data: (.*)\n\n`, so the SSE
// comments used as keep-alives elsewhere would stall it (a newline is sent
// instead), and an error in a stream is only noticed as a bare JSON
// {"error":{code,message,status}} chunk.

const maxGeminiBodyBytes = 32 << 20 // 32 MB, as /v1/messages

// geminiDummySignature: Google's documented placeholder for function calls
// that did not come from Gemini (an earlier turn on another model), so a
// conversation can move to a Gemini model ("skip_thought_signature_validator",
// thought signatures page, ai.google.dev).
const geminiDummySignature = "skip_thought_signature_validator"

type geminiBlob struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiFileData struct {
	MimeType string `json:"mimeType"`
	FileURI  string `json:"fileUri"`
}

type geminiFunctionCall struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type geminiFunctionResponse struct {
	ID       string          `json:"id,omitempty"`
	Name     string          `json:"name"`
	Response json.RawMessage `json:"response,omitempty"`
	Parts    []geminiPart    `json:"parts,omitempty"`
}

type geminiPart struct {
	Text                *string                 `json:"text,omitempty"`
	Thought             bool                    `json:"thought,omitempty"`
	ThoughtSignature    string                  `json:"thoughtSignature,omitempty"`
	InlineData          *geminiBlob             `json:"inlineData,omitempty"`
	FileData            *geminiFileData         `json:"fileData,omitempty"`
	FunctionCall        *geminiFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse    *geminiFunctionResponse `json:"functionResponse,omitempty"`
	ExecutableCode      json.RawMessage         `json:"executableCode,omitempty"`
	CodeExecutionResult json.RawMessage         `json:"codeExecutionResult,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role"`
	Parts []geminiPart `json:"parts"`
}

type geminiFunctionDeclaration struct {
	Name                 string          `json:"name"`
	Description          string          `json:"description"`
	Parameters           json.RawMessage `json:"parameters"`
	ParametersJsonSchema json.RawMessage `json:"parametersJsonSchema"`
}

type geminiThinkingConfig struct {
	IncludeThoughts bool   `json:"includeThoughts"`
	ThinkingBudget  *int   `json:"thinkingBudget"`
	ThinkingLevel   string `json:"thinkingLevel"`
}

type geminiGenerationConfig struct {
	Temperature        *float32              `json:"temperature"`
	TopP               *float32              `json:"topP"`
	TopK               *int                  `json:"topK"`
	MaxOutputTokens    *int                  `json:"maxOutputTokens"`
	StopSequences      []string              `json:"stopSequences"`
	CandidateCount     *int                  `json:"candidateCount"`
	PresencePenalty    *float32              `json:"presencePenalty"`
	FrequencyPenalty   *float32              `json:"frequencyPenalty"`
	ResponseMimeType   string                `json:"responseMimeType"`
	ResponseSchema     json.RawMessage       `json:"responseSchema"`
	ResponseJsonSchema json.RawMessage       `json:"responseJsonSchema"`
	LegacyJsonSchema   json.RawMessage       `json:"_responseJsonSchema"`
	ResponseModalities []string              `json:"responseModalities"`
	ThinkingConfig     *geminiThinkingConfig `json:"thinkingConfig"`
}

type geminiToolConfig struct {
	FunctionCallingConfig *struct {
		Mode                 string   `json:"mode"`
		AllowedFunctionNames []string `json:"allowedFunctionNames"`
	} `json:"functionCallingConfig"`
}

type geminiRequest struct {
	Contents          []geminiContent              `json:"contents"`
	SystemInstruction *geminiContent               `json:"systemInstruction"`
	Tools             []map[string]json.RawMessage `json:"tools"`
	ToolConfig        *geminiToolConfig            `json:"toolConfig"`
	GenerationConfig  *geminiGenerationConfig      `json:"generationConfig"`
	CachedContent     string                       `json:"cachedContent"`
	// countTokens may wrap the whole request
	GenerateContentRequest *geminiRequest `json:"generateContentRequest"`
}

// geminiChatBody is the Chat Completions request handed to ChatRelayAPI.
type geminiChatBody struct {
	Model            string                   `json:"model"`
	Messages         []Message                `json:"messages"`
	Stream           bool                     `json:"stream"`
	MaxTokens        *int                     `json:"max_tokens,omitempty"`
	Temperature      *float32                 `json:"temperature,omitempty"`
	TopP             *float32                 `json:"top_p,omitempty"`
	TopK             *int                     `json:"top_k,omitempty"`
	PresencePenalty  *float32                 `json:"presence_penalty,omitempty"`
	FrequencyPenalty *float32                 `json:"frequency_penalty,omitempty"`
	Stop             []string                 `json:"stop,omitempty"`
	Tools            []map[string]interface{} `json:"tools,omitempty"`
	ToolChoice       interface{}              `json:"tool_choice,omitempty"`
	ResponseFormat   interface{}              `json:"response_format,omitempty"`
	ReasoningEffort  *string                  `json:"reasoning_effort,omitempty"`
}

// geminiInputError is a request this site cannot serve (400 INVALID_ARGUMENT).
type geminiInputError struct{ msg string }

func (e *geminiInputError) Error() string { return e.msg }

// --- snake_case keys -------------------------------------------------------

// Google's REST examples use snake_case ("system_instruction",
// "inline_data") and its API accepts both spellings; the SDKs send
// camelCase. Known structural keys are renamed; user data (function
// arguments and results, schemas, labels) is left as it is.
var geminiSnakeKeys = map[string]string{
	"system_instruction": "systemInstruction", "generation_config": "generationConfig",
	"tool_config": "toolConfig", "safety_settings": "safetySettings", "cached_content": "cachedContent",
	"function_declarations": "functionDeclarations", "function_calling_config": "functionCallingConfig",
	"allowed_function_names": "allowedFunctionNames", "inline_data": "inlineData", "file_data": "fileData",
	"mime_type": "mimeType", "file_uri": "fileUri", "function_call": "functionCall",
	"function_response": "functionResponse", "thought_signature": "thoughtSignature",
	"executable_code": "executableCode", "code_execution_result": "codeExecutionResult",
	"max_output_tokens": "maxOutputTokens", "top_p": "topP", "top_k": "topK",
	"stop_sequences": "stopSequences", "candidate_count": "candidateCount",
	"presence_penalty": "presencePenalty", "frequency_penalty": "frequencyPenalty",
	"response_mime_type": "responseMimeType", "response_schema": "responseSchema",
	"response_json_schema": "responseJsonSchema", "response_modalities": "responseModalities",
	"thinking_config": "thinkingConfig", "thinking_budget": "thinkingBudget",
	"thinking_level": "thinkingLevel", "include_thoughts": "includeThoughts",
	"parameters_json_schema": "parametersJsonSchema", "google_search": "googleSearch",
	"google_search_retrieval": "googleSearchRetrieval", "code_execution": "codeExecution",
	"url_context": "urlContext", "generate_content_request": "generateContentRequest",
}

// geminiOpaqueKeys hold user data: not walked.
var geminiOpaqueKeys = map[string]bool{
	"args": true, "response": true, "parameters": true, "parametersJsonSchema": true,
	"responseSchema": true, "responseJsonSchema": true, "_responseJsonSchema": true, "labels": true,
}

func geminiCamelKeys(v interface{}) interface{} {
	switch t := v.(type) {
	case map[string]interface{}:
		out := make(map[string]interface{}, len(t))
		for k, item := range t {
			if camel, ok := geminiSnakeKeys[k]; ok {
				k = camel
			}
			if geminiOpaqueKeys[k] {
				out[k] = item
			} else {
				out[k] = geminiCamelKeys(item)
			}
		}
		return out
	case []interface{}:
		for i := range t {
			t[i] = geminiCamelKeys(t[i])
		}
		return t
	}
	return v
}

func parseGeminiRequest(body []byte) (*geminiRequest, error) {
	var raw interface{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, &geminiInputError{"invalid JSON body"}
	}
	normalized, err := json.Marshal(geminiCamelKeys(raw))
	if err != nil {
		return nil, &geminiInputError{"invalid JSON body"}
	}
	var req geminiRequest
	if err := json.Unmarshal(normalized, &req); err != nil {
		return nil, &geminiInputError{"invalid request body: " + err.Error()}
	}
	if req.GenerateContentRequest != nil && len(req.Contents) == 0 {
		return req.GenerateContentRequest, nil
	}
	return &req, nil
}

// --- request: Gemini → Chat Completions -----------------------------------

// geminiSchema turns a Gemini (OpenAPI subset) schema into JSON Schema:
// type names in lower case ("OBJECT" → "object"), without the Gemini-only
// propertyOrdering / nullable. Property names are never touched.
func geminiSchema(v interface{}) interface{} {
	m, ok := v.(map[string]interface{})
	if !ok {
		return v
	}
	out := make(map[string]interface{}, len(m))
	for k, item := range m {
		switch k {
		case "propertyOrdering", "nullable":
			continue
		case "type":
			if s, ok := item.(string); ok {
				out[k] = strings.ToLower(s)
				continue
			}
			out[k] = item
		case "properties", "patternProperties", "$defs", "definitions":
			if props, ok := item.(map[string]interface{}); ok {
				converted := make(map[string]interface{}, len(props))
				for name, schema := range props {
					converted[name] = geminiSchema(schema)
				}
				out[k] = converted
				continue
			}
			out[k] = item
		case "items", "additionalProperties", "not":
			out[k] = geminiSchema(item)
		case "anyOf", "oneOf", "allOf", "prefixItems":
			if list, ok := item.([]interface{}); ok {
				converted := make([]interface{}, len(list))
				for i, schema := range list {
					converted[i] = geminiSchema(schema)
				}
				out[k] = converted
				continue
			}
			out[k] = item
		default:
			out[k] = item
		}
	}
	return out
}

func decodeSchema(raw json.RawMessage) (interface{}, bool) {
	if len(bytes.TrimSpace(raw)) == 0 || string(bytes.TrimSpace(raw)) == "null" {
		return nil, false
	}
	var v interface{}
	if json.Unmarshal(raw, &v) != nil {
		return nil, false
	}
	return geminiSchema(v), true
}

// geminiEffortOf maps Gemini thinking settings to a reasoning_effort, which
// every adapter already maps for its model (Claude effort, OpenAI and
// Gemini reasoning_effort). Nothing set: the model's default, as on
// /v1/chat/completions.
func geminiEffortOf(tc *geminiThinkingConfig) *string {
	if tc == nil {
		return nil
	}
	effort := ""
	switch strings.ToUpper(strings.TrimSpace(tc.ThinkingLevel)) {
	case "MINIMAL", "LOW":
		effort = "low"
	case "MEDIUM":
		effort = "medium"
	case "HIGH":
		effort = "high"
	case "":
		if tc.ThinkingBudget != nil {
			switch b := *tc.ThinkingBudget; {
			case b == 0:
				effort = "none"
			case b < 0:
			case b <= 1024:
				effort = "low"
			case b <= 8192:
				effort = "medium"
			default:
				effort = "high"
			}
		}
	}
	if effort == "" {
		return nil
	}
	return &effort
}

// geminiFileName names an inline file for transformParts.
func geminiFileName(mime string) string {
	mime = strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	switch {
	case mime == "application/pdf":
		return "document.pdf"
	case strings.HasPrefix(mime, "image/"):
		return "image." + strings.TrimPrefix(mime, "image/")
	case mime == "application/json":
		return "file.json"
	case strings.HasPrefix(mime, "text/"):
		return "file.txt"
	}
	return "file"
}

func geminiInlinePart(blob *geminiBlob) map[string]interface{} {
	mime := strings.TrimSpace(blob.MimeType)
	if mime == "" {
		mime = "application/octet-stream"
	}
	return map[string]interface{}{"type": "file", "file": map[string]interface{}{
		"filename":  geminiFileName(mime),
		"file_data": fmt.Sprintf("data:%s;base64,%s", mime, blob.Data),
	}}
}

func geminiFilePart(fd *geminiFileData) (map[string]interface{}, error) {
	uri := strings.TrimSpace(fd.FileURI)
	if (strings.HasPrefix(uri, "https://") || strings.HasPrefix(uri, "http://")) &&
		!strings.Contains(uri, "generativelanguage.googleapis.com") &&
		(fd.MimeType == "" || strings.HasPrefix(fd.MimeType, "image/")) {
		return map[string]interface{}{"type": "image_url", "image_url": map[string]interface{}{"url": uri}}, nil
	}
	return nil, &geminiInputError{"fileData (Google Files API / gs:// links) is not supported on this site: send the file as inlineData (本站不支持 fileData 文件链接，请用 inlineData 直接发送文件内容)"}
}

func textPart(text string) map[string]interface{} {
	return map[string]interface{}{"type": "text", "text": text}
}

// geminiToolResult is the content of a tool message: the "output" string
// Gemini CLI and Antigravity put in response, or the whole object as JSON.
func geminiToolResult(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return ""
	}
	var obj map[string]interface{}
	if json.Unmarshal(trimmed, &obj) == nil && len(obj) == 1 {
		if s, ok := obj["output"].(string); ok {
			return s
		}
	}
	return string(trimmed)
}

func thoughtSignatureExtra(sig string) json.RawMessage {
	extra, _ := json.Marshal(map[string]interface{}{"google": map[string]string{"thought_signature": sig}})
	return extra
}

func thoughtSignatureOf(extra json.RawMessage) string {
	if len(extra) == 0 {
		return ""
	}
	var v struct {
		Google struct {
			ThoughtSignature string `json:"thought_signature"`
		} `json:"google"`
	}
	_ = json.Unmarshal(extra, &v)
	return v.Google.ThoughtSignature
}

type geminiPendingCall struct{ id, name string }

// geminiMessages converts contents (and the system instruction) to Chat
// Completions messages. Function calls become tool_calls (with the Gemini
// thought signature in extra_content for Gemini models); function results
// become tool messages matched by id, or by name in order when the client
// sent no ids.
func geminiMessages(req *geminiRequest, model string) ([]Message, error) {
	var out []Message
	toGemini := isGeminiTarget(model)
	if req.SystemInstruction != nil {
		var sys []string
		for _, p := range req.SystemInstruction.Parts {
			if p.Text != nil && *p.Text != "" {
				sys = append(sys, *p.Text)
			}
		}
		if len(sys) > 0 {
			out = append(out, Message{Role: globals.System, Content: strings.Join(sys, "\n")})
		}
	}

	var pending []geminiPendingCall
	callN := 0
	for _, content := range req.Contents {
		switch strings.ToLower(content.Role) {
		case "model", "assistant":
			var text strings.Builder
			var calls globals.ToolCalls
			signed := false
			for _, p := range content.Parts {
				switch {
				case p.FunctionCall != nil:
					callN++
					id := strings.TrimSpace(p.FunctionCall.ID)
					if id == "" {
						id = fmt.Sprintf("call_%d", callN)
					}
					args := strings.TrimSpace(string(p.FunctionCall.Args))
					if args == "" || args == "null" {
						args = "{}"
					}
					call := globals.ToolCall{Type: "function", Id: id,
						Function: globals.ToolCallFunction{Name: p.FunctionCall.Name, Arguments: args}}
					if toGemini && p.ThoughtSignature != "" {
						call.ExtraContent = thoughtSignatureExtra(p.ThoughtSignature)
						signed = true
					}
					calls = append(calls, call)
				case p.Thought:
					// thinking is not sent back (other providers cannot read it)
				case p.Text != nil:
					text.WriteString(*p.Text)
				case p.ExecutableCode != nil:
					text.WriteString("\n" + string(p.ExecutableCode) + "\n")
				}
			}
			// calls made by another model: Google's placeholder on the first
			// one (only the first of parallel calls carries a signature)
			if toGemini && len(calls) > 0 && !signed {
				calls[0].ExtraContent = thoughtSignatureExtra(geminiDummySignature)
			}
			// a turn with only thinking in it is left out (some providers
			// refuse an empty assistant message)
			if text.Len() > 0 || len(calls) > 0 {
				msg := Message{Role: globals.Assistant, Content: text.String()}
				if len(calls) > 0 {
					msg.ToolCalls = &calls
				}
				out = append(out, msg)
			}
			pending = pending[:0]
			for _, c := range calls {
				pending = append(pending, geminiPendingCall{c.Id, c.Function.Name})
			}
		default: // "user", "function", "" (a single-turn request)
			var parts []interface{}
			for _, p := range content.Parts {
				switch {
				case p.FunctionResponse != nil:
					fr := p.FunctionResponse
					id := ""
					for i, c := range pending {
						if (fr.ID != "" && c.id == fr.ID) || (fr.ID == "" && c.name == fr.Name) {
							id = c.id
							pending = append(pending[:i], pending[i+1:]...)
							break
						}
					}
					result := geminiToolResult(fr.Response)
					if id == "" {
						// no call to answer (the history was cut): plain text
						parts = append(parts, textPart(fmt.Sprintf("[result of %s] %s", fr.Name, result)))
						continue
					}
					out = append(out, Message{Role: "tool", ToolCallId: &id, Content: result})
					for _, inner := range fr.Parts {
						if inner.InlineData != nil {
							parts = append(parts, textPart(fmt.Sprintf("[attachment returned by %s]", fr.Name)), geminiInlinePart(inner.InlineData))
						}
					}
				case p.Thought:
				case p.Text != nil:
					if *p.Text != "" {
						parts = append(parts, textPart(*p.Text))
					}
				case p.InlineData != nil:
					parts = append(parts, geminiInlinePart(p.InlineData))
				case p.FileData != nil:
					part, err := geminiFilePart(p.FileData)
					if err != nil {
						return nil, err
					}
					parts = append(parts, part)
				case p.CodeExecutionResult != nil:
					parts = append(parts, textPart(string(p.CodeExecutionResult)))
				}
			}
			if len(parts) > 0 {
				out = append(out, Message{Role: globals.User, Content: parts})
			}
		}
	}
	return out, nil
}

// isGeminiTarget: the model is served by Gemini (thought signatures apply).
func isGeminiTarget(model string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "gemini-")
}

// geminiTools converts function declarations. Google's built-in tools
// (Search, code execution, URL context, ...) run inside Google and are not
// available here: refused with a clear message (Gemini CLI then falls back,
// e.g. web_fetch fetches the page itself).
func geminiTools(tools []map[string]json.RawMessage) ([]map[string]interface{}, error) {
	var out []map[string]interface{}
	for _, tool := range tools {
		for kind, raw := range tool {
			if kind != "functionDeclarations" {
				return nil, &geminiInputError{fmt.Sprintf("the Google built-in tool %q is not available on this site; only function declarations are supported (本站不支持 Google 内置工具 %s，只支持自定义函数)", kind, kind)}
			}
			var decls []geminiFunctionDeclaration
			if err := json.Unmarshal(raw, &decls); err != nil {
				return nil, &geminiInputError{"invalid functionDeclarations"}
			}
			for _, d := range decls {
				params, ok := decodeSchema(d.ParametersJsonSchema)
				if !ok {
					params, ok = decodeSchema(d.Parameters)
				}
				if !ok {
					params = map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
				}
				if m, isMap := params.(map[string]interface{}); isMap {
					if _, has := m["type"]; !has {
						m["type"] = "object"
					}
					if _, has := m["properties"]; !has && m["type"] == "object" {
						m["properties"] = map[string]interface{}{}
					}
				}
				out = append(out, map[string]interface{}{"type": "function", "function": map[string]interface{}{
					"name": d.Name, "description": d.Description, "parameters": params,
				}})
			}
		}
	}
	return out, nil
}

func geminiToolChoice(tc *geminiToolConfig) interface{} {
	if tc == nil || tc.FunctionCallingConfig == nil {
		return nil
	}
	switch strings.ToUpper(tc.FunctionCallingConfig.Mode) {
	case "NONE":
		return "none"
	case "ANY":
		if names := tc.FunctionCallingConfig.AllowedFunctionNames; len(names) == 1 {
			return map[string]interface{}{"type": "function", "function": map[string]string{"name": names[0]}}
		}
		return "required"
	}
	return nil // AUTO / VALIDATED: the default
}

// geminiChatRequest builds the Chat Completions body for model.
func geminiChatRequest(req *geminiRequest, model string, stream bool) (*geminiChatBody, error) {
	if strings.TrimSpace(req.CachedContent) != "" {
		return nil, &geminiInputError{"cachedContent is not supported on this site; send the full contents (本站不支持 cachedContent)"}
	}
	messages, err := geminiMessages(req, model)
	if err != nil {
		return nil, err
	}
	if len(messages) == 0 {
		return nil, &geminiInputError{"contents is required"}
	}
	tools, err := geminiTools(req.Tools)
	if err != nil {
		return nil, err
	}
	body := &geminiChatBody{Model: model, Messages: messages, Stream: stream, Tools: tools}
	if len(tools) > 0 {
		body.ToolChoice = geminiToolChoice(req.ToolConfig)
	}
	if gc := req.GenerationConfig; gc != nil {
		if gc.CandidateCount != nil && *gc.CandidateCount > 1 {
			return nil, &geminiInputError{"candidateCount above 1 is not supported"}
		}
		for _, m := range gc.ResponseModalities {
			if u := strings.ToUpper(m); u != "TEXT" && u != "" {
				return nil, &geminiInputError{fmt.Sprintf("responseModalities %s is not supported here; use the image or speech APIs (/v1/images/generations, /v1/audio/speech)", m)}
			}
		}
		body.MaxTokens = gc.MaxOutputTokens
		body.Temperature, body.TopP, body.TopK = gc.Temperature, gc.TopP, gc.TopK
		body.PresencePenalty, body.FrequencyPenalty = gc.PresencePenalty, gc.FrequencyPenalty
		body.Stop = gc.StopSequences
		body.ReasoningEffort = geminiEffortOf(gc.ThinkingConfig)
		if strings.EqualFold(strings.TrimSpace(gc.ResponseMimeType), "application/json") {
			schema, ok := decodeSchema(gc.ResponseJsonSchema)
			if !ok {
				schema, ok = decodeSchema(gc.LegacyJsonSchema)
			}
			if !ok {
				schema, ok = decodeSchema(gc.ResponseSchema)
			}
			if ok {
				body.ResponseFormat = map[string]interface{}{"type": "json_schema", "json_schema": map[string]interface{}{
					"name": "response", "schema": schema, "strict": false,
				}}
			} else {
				body.ResponseFormat = map[string]interface{}{"type": "json_object"}
			}
		}
	}
	return body, nil
}

// --- response: Chat Completions → Gemini ---------------------------------

var geminiStatusNames = map[int]string{
	400: "INVALID_ARGUMENT", 401: "UNAUTHENTICATED", 402: "FAILED_PRECONDITION", 403: "PERMISSION_DENIED",
	404: "NOT_FOUND", 409: "ABORTED", 413: "INVALID_ARGUMENT", 429: "RESOURCE_EXHAUSTED", 499: "CANCELLED",
	500: "INTERNAL", 501: "UNIMPLEMENTED", 502: "UNAVAILABLE", 503: "UNAVAILABLE", 504: "DEADLINE_EXCEEDED",
}

func geminiErrorBody(status int, message string) gin.H {
	name, ok := geminiStatusNames[status]
	if !ok {
		name = "UNKNOWN"
		if status >= 500 {
			name = "INTERNAL"
		}
	}
	return gin.H{"error": gin.H{"code": status, "message": message, "status": name}}
}

func geminiError(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, geminiErrorBody(status, message))
}

// geminiFinish maps a Chat Completions finish_reason.
func geminiFinish(reason string) string {
	switch reason {
	case "length", "max_tokens":
		return "MAX_TOKENS"
	case "content_filter":
		return "SAFETY"
	}
	return "STOP" // stop, tool_calls (Gemini reports function calls as STOP)
}

func geminiUsageOf(u *Usage) gin.H {
	if u == nil {
		return nil
	}
	return gin.H{"promptTokenCount": u.PromptTokens, "candidatesTokenCount": u.CompletionTokens, "totalTokenCount": u.TotalTokens}
}

// geminiCallAcc collects the pieces of one streamed tool call.
type geminiCallAcc struct {
	id, name string
	args     strings.Builder
	extra    json.RawMessage
}

func (a *geminiCallAcc) part() gin.H {
	var args interface{} = map[string]interface{}{}
	if s := strings.TrimSpace(a.args.String()); s != "" {
		var v interface{}
		if json.Unmarshal([]byte(s), &v) == nil {
			if _, isObject := v.(map[string]interface{}); isObject {
				args = v
			} else {
				args = map[string]interface{}{"value": v}
			}
		}
	}
	call := gin.H{"name": a.name, "args": args}
	if a.id != "" {
		call["id"] = a.id
	}
	part := gin.H{"functionCall": call}
	if sig := thoughtSignatureOf(a.extra); sig != "" && isBase64(sig) {
		part["thoughtSignature"] = sig
	}
	return part
}

// isBase64: thoughtSignature is a bytes field; clients that parse responses
// with protobuf (Antigravity) fail on a value that is not base64. Google's
// signatures always are.
func isBase64(s string) bool {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if _, err := enc.DecodeString(s); err == nil {
			return true
		}
	}
	return false
}

func (a *geminiCallAcc) add(tc globals.ToolCall) {
	if tc.Id != "" {
		a.id = tc.Id
	}
	if tc.Function.Name != "" {
		a.name += tc.Function.Name
	}
	a.args.WriteString(tc.Function.Arguments)
	if len(tc.ExtraContent) > 0 {
		a.extra = tc.ExtraContent
	}
}

const (
	geminiModeUnknown = iota
	geminiModeStream
	geminiModeWhole
)

// geminiWriter sits in front of the response writer while ChatRelayAPI
// runs and rewrites what it writes: stream events become Gemini stream
// chunks as they arrive, a whole answer (or an error) is converted once it
// is complete (finish).
type geminiWriter struct {
	gin.ResponseWriter
	model string
	id    string
	mode  int
	buf   []byte
	inner bool // something reached the client

	calls    []*geminiCallAcc
	byIndex  map[int]*geminiCallAcc
	ended    bool
	errored  bool
	wroteAny bool
	missing  bool // the model is not offered here (WriteHeader)
}

// geminiMissingHint follows the error for a Google model name the site lacks:
// Gemini CLI's helpers (web fetch, edit fixing, history compression) and its
// default model ask for Google preview names by themselves. A model the user
// picked that is only out of channels keeps the plain message.
const geminiMissingHint = "（Gemini CLI 会自己调用谷歌的模型名，请按本站「一键接入」里 Gemini CLI 的说明设置，并用 -m 选本站的模型；可用模型见 /v1beta/models。Gemini CLI asks for Google model names by itself: follow this site's setup guide and pick a model with -m.）"

// geminiGoogleOnlyName: names Gemini CLI asks for by itself (preview models,
// the flash-lite helper alias), none of which this site lists.
func geminiGoogleOnlyName(model string) bool {
	m := strings.ToLower(model)
	return strings.Contains(m, "preview") || strings.HasSuffix(m, "flash-lite") || strings.HasPrefix(m, "auto")
}

func newGeminiWriter(w gin.ResponseWriter, model string) *geminiWriter {
	return &geminiWriter{ResponseWriter: w, model: model,
		id: utils.Md5Encrypt(fmt.Sprintf("%s-%d", model, time.Now().UnixNano()))[:20], byIndex: map[int]*geminiCallAcc{}}
}

func (w *geminiWriter) raw(p []byte) error {
	_, err := w.ResponseWriter.Write(p)
	if err == nil {
		w.inner = true
		w.ResponseWriter.Flush()
	}
	return err
}

func (w *geminiWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }

// WriteHeader: a model this site does not offer is answered with 400, not
// 404. Gemini CLI takes a 404 for "model not found" and runs its model
// fallback, which starts the retries over each time: one call to a Google
// model the site lacks (its web_fetch helper asks for
// gemini-3-flash-preview) became 989 requests in two minutes (local test,
// 2026-12-03). A 400 is never retried; the message says which models to use.
func (w *geminiWriter) WriteHeader(code int) {
	if code == http.StatusNotFound {
		code = http.StatusBadRequest
		w.missing = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *geminiWriter) Flush() {
	if w.inner {
		w.ResponseWriter.Flush()
	}
}

func (w *geminiWriter) Write(p []byte) (int, error) {
	if w.mode == geminiModeUnknown {
		if strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
			w.mode = geminiModeStream
		} else {
			w.mode = geminiModeWhole
		}
	}
	if w.mode == geminiModeWhole {
		if len(w.buf) == 0 {
			// spaces sent while a whole answer is awaited (waitWhole) keep
			// the connection open: passed on, JSON parsers skip them
			trimmed := bytes.TrimLeft(p, " \t\r\n")
			if lead := len(p) - len(trimmed); lead > 0 {
				if err := w.raw(p[:lead]); err != nil {
					return 0, err
				}
			}
			w.buf = append(w.buf, trimmed...)
			return len(p), nil
		}
		w.buf = append(w.buf, p...)
		return len(p), nil
	}
	w.buf = append(w.buf, p...)
	for {
		i := bytes.Index(w.buf, []byte("\n\n"))
		if i < 0 {
			return len(p), nil
		}
		event := string(w.buf[:i])
		w.buf = w.buf[i+2:]
		if err := w.event(event); err != nil {
			return len(p), err
		}
	}
}

func (w *geminiWriter) chunk(parts []gin.H, finish string, usage *Usage) error {
	candidate := gin.H{"index": 0}
	if len(parts) > 0 {
		candidate["content"] = gin.H{"role": "model", "parts": parts}
	}
	if finish != "" {
		candidate["finishReason"] = finish
	}
	resp := gin.H{"candidates": []gin.H{candidate}, "modelVersion": w.model, "responseId": w.id}
	if usage != nil {
		resp["usageMetadata"] = geminiUsageOf(usage)
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}
	w.wroteAny = true
	return w.raw([]byte("data: " + string(data) + "\r\n\r\n"))
}

type openAIStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content   string             `json:"content"`
			ToolCalls []globals.ToolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *Usage          `json:"usage"`
	Error json.RawMessage `json:"error"`
}

// errorMessageOf reads {"message": ...} or a plain string.
func errorMessageOf(raw json.RawMessage) string {
	var obj struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &obj) == nil && obj.Message != "" {
		return obj.Message
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return ""
}

func (w *geminiWriter) event(event string) error {
	event = strings.TrimSpace(event)
	if event == "" || w.ended || w.errored {
		return nil
	}
	if strings.HasPrefix(event, ":") {
		return w.raw([]byte("\n")) // keep-alive the GenAI SDK can parse
	}
	var payload []string
	for _, line := range strings.Split(event, "\n") {
		if data, ok := strings.CutPrefix(line, "data:"); ok {
			payload = append(payload, strings.TrimPrefix(data, " "))
		}
	}
	data := strings.Join(payload, "\n")
	if data == "" || data == "[DONE]" {
		return nil
	}
	var chunk openAIStreamChunk
	if json.Unmarshal([]byte(data), &chunk) != nil {
		return nil
	}
	if msg := errorMessageOf(chunk.Error); msg != "" {
		w.errored = true
		// a bare JSON error, the only form the GenAI SDK reports mid-stream
		out, _ := json.Marshal(geminiErrorBody(http.StatusBadGateway, msg))
		return w.raw(out)
	}
	if len(chunk.Choices) == 0 {
		return nil
	}
	choice := chunk.Choices[0]
	for _, tc := range choice.Delta.ToolCalls {
		index := len(w.calls)
		if tc.Index != nil {
			index = *tc.Index
		}
		acc, ok := w.byIndex[index]
		if !ok {
			acc = &geminiCallAcc{}
			w.byIndex[index] = acc
			w.calls = append(w.calls, acc)
		}
		acc.add(tc)
	}
	if choice.Delta.Content != "" {
		if err := w.chunk([]gin.H{{"text": choice.Delta.Content}}, "", nil); err != nil {
			return err
		}
	}
	if choice.FinishReason != nil && *choice.FinishReason != "" {
		w.ended = true
		var parts []gin.H
		for _, acc := range w.calls {
			parts = append(parts, acc.part())
		}
		if len(parts) == 0 && !w.wroteAny {
			parts = []gin.H{{"text": ""}}
		}
		return w.chunk(parts, geminiFinish(*choice.FinishReason), chunk.Usage)
	}
	return nil
}

type openAIWholeResponse struct {
	Choices []struct {
		Message struct {
			Content   string             `json:"content"`
			ToolCalls []globals.ToolCall `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage   *Usage          `json:"usage"`
	Error   json.RawMessage `json:"error"`
	Message string          `json:"message"`
}

// finish converts a whole answer or an error once ChatRelayAPI is done.
func (w *geminiWriter) finish() {
	if w.mode != geminiModeWhole {
		return
	}
	body := bytes.TrimSpace(w.buf)
	w.buf = nil
	if len(body) == 0 {
		return
	}
	status := w.Status()
	var resp openAIWholeResponse
	parsed := json.Unmarshal(body, &resp) == nil
	msg := ""
	if parsed {
		msg = errorMessageOf(resp.Error)
		if msg == "" && status >= 400 {
			msg = resp.Message
		}
	}
	var out interface{}
	switch {
	case msg != "" || status >= 400 || !parsed || len(resp.Choices) == 0:
		if msg == "" {
			msg = strings.TrimSpace(string(body))
			if len(msg) > 500 {
				msg = msg[:500]
			}
		}
		code := status
		if code < 400 {
			code = http.StatusBadGateway
		}
		if w.missing && geminiGoogleOnlyName(w.model) {
			msg += geminiMissingHint
		}
		out = geminiErrorBody(code, msg)
	default:
		choice := resp.Choices[0]
		var parts []gin.H
		if choice.Message.Content != "" {
			parts = append(parts, gin.H{"text": choice.Message.Content})
		}
		for _, tc := range choice.Message.ToolCalls {
			acc := &geminiCallAcc{}
			acc.add(tc)
			parts = append(parts, acc.part())
		}
		if len(parts) == 0 {
			parts = []gin.H{{"text": ""}}
		}
		candidate := gin.H{"index": 0, "content": gin.H{"role": "model", "parts": parts}, "finishReason": geminiFinish(choice.FinishReason)}
		out = gin.H{"candidates": []gin.H{candidate}, "usageMetadata": geminiUsageOf(resp.Usage),
			"modelVersion": w.model, "responseId": w.id}
	}
	data, err := json.Marshal(out)
	if err != nil {
		return
	}
	if !w.inner {
		w.Header().Del("Content-Length")
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	_ = w.raw(data)
}

// --- handlers -------------------------------------------------------------

// geminiModelAction splits "gemini-4-neon:streamGenerateContent".
func geminiModelAction(param string) (model, action string, ok bool) {
	param = strings.TrimPrefix(param, "/")
	i := strings.LastIndex(param, ":")
	if i <= 0 || i == len(param)-1 {
		return "", "", false
	}
	return strings.TrimPrefix(strings.TrimSpace(param[:i]), "models/"), param[i+1:], true
}

// GeminiNativeAPI serves POST /v1beta/models/{model}:{action}.
func GeminiNativeAPI(c *gin.Context) {
	model, action, ok := geminiModelAction(c.Param("action"))
	if !ok || model == "" {
		geminiError(c, http.StatusNotFound, fmt.Sprintf("unknown api path: %s", c.Request.URL.Path))
		return
	}
	stream := false
	switch action {
	case "generateContent":
	case "streamGenerateContent":
		stream = true
	case "countTokens":
		geminiCountTokens(c, model)
		return
	default:
		geminiError(c, http.StatusNotFound, fmt.Sprintf("method %s is not supported on this site (supported: generateContent, streamGenerateContent, countTokens)", action))
		return
	}
	if utils.GetUserFromContext(c) == "" || utils.GetAgentFromContext(c) != "api" {
		geminiError(c, http.StatusUnauthorized, "API Key 无效，请检查是否填写正确（invalid api key）")
		return
	}

	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxGeminiBodyBytes+1))
	if err != nil {
		geminiError(c, http.StatusBadRequest, "cannot read request body")
		return
	}
	if len(body) > maxGeminiBodyBytes {
		geminiError(c, http.StatusRequestEntityTooLarge, "request body is too large")
		return
	}
	req, err := parseGeminiRequest(body)
	if err == nil {
		var chat *geminiChatBody
		if chat, err = geminiChatRequest(req, model, stream); err == nil {
			body, err = json.Marshal(chat)
		}
	}
	if err != nil {
		geminiError(c, http.StatusBadRequest, err.Error())
		return
	}

	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	c.Request.ContentLength = int64(len(body))
	c.Request.Header.Set("Content-Type", "application/json")

	original := c.Writer
	writer := newGeminiWriter(original, model)
	c.Writer = writer
	defer func() { c.Writer = original }()
	ChatRelayAPI(c)
	writer.finish()
}

// geminiCountTokens answers :countTokens with an estimate made the way
// holds are estimated (free; nothing is sent to a model).
func geminiCountTokens(c *gin.Context, model string) {
	if utils.GetUserFromContext(c) == "" || utils.GetAgentFromContext(c) != "api" {
		geminiError(c, http.StatusUnauthorized, "API Key 无效，请检查是否填写正确（invalid api key）")
		return
	}
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxGeminiBodyBytes+1))
	if err != nil || len(body) > maxGeminiBodyBytes {
		geminiError(c, http.StatusBadRequest, "cannot read request body")
		return
	}
	req, err := parseGeminiRequest(body)
	var chat *geminiChatBody
	if err == nil {
		chat, err = geminiChatRequest(req, model, false)
	}
	if err != nil {
		geminiError(c, http.StatusBadRequest, err.Error())
		return
	}
	messages, err := transformChecked(chat.Messages)
	if err != nil {
		geminiError(c, http.StatusBadRequest, err.Error())
		return
	}
	var tools *globals.FunctionTools
	if len(chat.Tools) > 0 {
		if encoded, err := json.Marshal(chat.Tools); err == nil {
			var parsed globals.FunctionTools
			if json.Unmarshal(encoded, &parsed) == nil {
				tools = &parsed
			}
		}
	}
	total := utils.NumTokensFromMessages(withFilesForEstimate(withToolsForEstimate(messages, tools)), model, false)
	c.JSON(http.StatusOK, gin.H{"totalTokens": total})
}

// geminiListable: chat models (the Gemini format generates text here).
func geminiListable(id string) bool {
	m := strings.ToLower(id)
	if globals.IsVideoModel(m) || globals.IsImageEditModel(m) || globals.IsOpenAIDalleModel(m) || globals.IsGoogleImagenModel(m) {
		return false
	}
	for _, s := range []string{"embedding", "tts", "transcribe", "whisper", "realtime", "moderation", "imagine", "speech", "audio", "sora"} {
		if strings.Contains(m, s) {
			return false
		}
	}
	return true
}

func geminiModelEntry(id, name, description string) gin.H {
	if name == "" {
		name = id
	}
	return gin.H{
		"name": "models/" + id, "baseModelId": id, "version": "001", "displayName": name,
		"description":                description,
		"supportedGenerationMethods": []string{"generateContent", "streamGenerateContent", "countTokens"},
	}
}

func geminiModelList() []gin.H {
	names := map[string][2]string{}
	for _, m := range admin.MarketInstance.GetModels() {
		names[m.Id] = [2]string{m.Name, m.Description}
	}
	var list []gin.H
	for _, item := range withoutRetired(globals.V1ListModels).Data {
		if geminiListable(item.Id) {
			n := names[item.Id]
			list = append(list, geminiModelEntry(item.Id, n[0], n[1]))
		}
	}
	return list
}

// GeminiModelsAPI serves GET /v1beta/models (public, like /v1/models).
func GeminiModelsAPI(c *gin.Context) {
	list := geminiModelList()
	if list == nil {
		list = []gin.H{}
	}
	c.JSON(http.StatusOK, gin.H{"models": list})
}

// GeminiModelAPI serves GET /v1beta/models/{model}.
func GeminiModelAPI(c *gin.Context) {
	id := strings.TrimPrefix(strings.TrimPrefix(c.Param("action"), "/"), "models/")
	for _, m := range geminiModelList() {
		if m["baseModelId"] == id {
			c.JSON(http.StatusOK, m)
			return
		}
	}
	geminiError(c, http.StatusNotFound, fmt.Sprintf("model %s is not available on this site", id))
}
