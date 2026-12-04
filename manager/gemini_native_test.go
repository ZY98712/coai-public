package manager

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func geminiBody(t *testing.T, body, model string, stream bool) *geminiChatBody {
	t.Helper()
	req, err := parseGeminiRequest([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	chat, err := geminiChatRequest(req, model, stream)
	if err != nil {
		t.Fatal(err)
	}
	return chat
}

// A first turn as Gemini CLI 0.72.0 sends it (shortened).
func TestGeminiRequestFromGeminiCLI(t *testing.T) {
	body := `{"contents":[{"role":"user","parts":[{"text":"<session_context>..."},{"text":"say hi"}]}],
	  "systemInstruction":{"role":"user","parts":[{"text":"You are a CLI agent."}]},
	  "tools":[{"functionDeclarations":[{"name":"read_file","description":"Reads a file",
	    "parametersJsonSchema":{"type":"object","properties":{"file_path":{"type":"string"}},"required":["file_path"]}}]}],
	  "generationConfig":{"temperature":1,"topP":0.95,"topK":64,"thinkingConfig":{"includeThoughts":true}}}`
	chat := geminiBody(t, body, "gemini-4-neon", true)
	if !chat.Stream || chat.Model != "gemini-4-neon" || chat.ReasoningEffort != nil {
		t.Fatalf("basics: %+v", chat)
	}
	if len(chat.Messages) != 2 || chat.Messages[0].Role != "system" || chat.Messages[0].Content != "You are a CLI agent." {
		t.Fatalf("system: %+v", chat.Messages)
	}
	parts, _ := chat.Messages[1].Content.([]interface{})
	if chat.Messages[1].Role != "user" || len(parts) != 2 {
		t.Fatalf("user: %+v", chat.Messages[1])
	}
	if len(chat.Tools) != 1 {
		t.Fatalf("tools: %+v", chat.Tools)
	}
	fn := chat.Tools[0]["function"].(map[string]interface{})
	params := fn["parameters"].(map[string]interface{})
	if fn["name"] != "read_file" || params["type"] != "object" || params["properties"].(map[string]interface{})["file_path"] == nil {
		t.Fatalf("tool: %+v", fn)
	}
	// the converted body is what ChatRelayAPI reads
	encoded, _ := json.Marshal(chat)
	var form RelayForm
	if err := json.Unmarshal(encoded, &form); err != nil || form.Tools == nil || len(*form.Tools) != 1 || !form.Stream {
		t.Fatalf("relay form: %v %+v", err, form)
	}
	if _, err := transformChecked(form.Messages); err != nil {
		t.Fatal(err)
	}
}

func TestGeminiToolRoundTrip(t *testing.T) {
	body := `{"contents":[
	  {"role":"user","parts":[{"text":"read it"}]},
	  {"role":"model","parts":[{"text":"Reading."},{"functionCall":{"name":"read_file","args":{"file_path":"a.md"}},"thoughtSignature":"SIG1"},
	                           {"functionCall":{"name":"glob","args":{"pattern":"*"}}}]},
	  {"role":"user","parts":[{"functionResponse":{"name":"glob","response":{"output":"a.md"}}},
	                          {"functionResponse":{"name":"read_file","response":{"output":"hello"}}}]}]}`
	chat := geminiBody(t, body, "gemini-4-neon", false)
	if len(chat.Messages) != 4 {
		t.Fatalf("messages: %+v", chat.Messages)
	}
	assistant := chat.Messages[1]
	if assistant.Role != "assistant" || assistant.Content != "Reading." || assistant.ToolCalls == nil || len(*assistant.ToolCalls) != 2 {
		t.Fatalf("assistant: %+v", assistant)
	}
	calls := *assistant.ToolCalls
	if calls[0].Id == "" || calls[0].Id == calls[1].Id || calls[0].Function.Arguments != `{"file_path":"a.md"}` {
		t.Fatalf("calls: %+v", calls)
	}
	if thoughtSignatureOf(calls[0].ExtraContent) != "SIG1" || len(calls[1].ExtraContent) != 0 {
		t.Fatalf("signatures: %s / %s", calls[0].ExtraContent, calls[1].ExtraContent)
	}
	// results without ids are matched by name, in any order
	if chat.Messages[2].Role != "tool" || *chat.Messages[2].ToolCallId != calls[1].Id || chat.Messages[2].Content != "a.md" {
		t.Fatalf("glob result: %+v", chat.Messages[2])
	}
	if *chat.Messages[3].ToolCallId != calls[0].Id || chat.Messages[3].Content != "hello" {
		t.Fatalf("read result: %+v", chat.Messages[3])
	}

	// the same history to Claude: no Google fields
	claudeChat := geminiBody(t, body, "claude-opus-5-5", false)
	for _, c := range *claudeChat.Messages[1].ToolCalls {
		if len(c.ExtraContent) != 0 {
			t.Fatalf("extra_content must only go to Gemini: %s", c.ExtraContent)
		}
	}

	// calls made by another model, continued on Gemini: placeholder on the first
	unsigned := strings.Replace(body, `,"thoughtSignature":"SIG1"`, "", 1)
	moved := geminiBody(t, unsigned, "gemini-4-neon", false)
	mc := *moved.Messages[1].ToolCalls
	if thoughtSignatureOf(mc[0].ExtraContent) != geminiDummySignature || len(mc[1].ExtraContent) != 0 {
		t.Fatalf("placeholder: %s / %s", mc[0].ExtraContent, mc[1].ExtraContent)
	}
}

func TestGeminiToolIDsKept(t *testing.T) {
	body := `{"contents":[{"role":"user","parts":[{"text":"x"}]},
	  {"role":"model","parts":[{"functionCall":{"id":"toolu_01","name":"f","args":{}}}]},
	  {"role":"user","parts":[{"functionResponse":{"id":"toolu_01","name":"f","response":{"error":"boom"}}},{"text":"and now?"}]}]}`
	chat := geminiBody(t, body, "claude-sonnet-5-5", false)
	if len(chat.Messages) != 4 || (*chat.Messages[1].ToolCalls)[0].Id != "toolu_01" || *chat.Messages[2].ToolCallId != "toolu_01" {
		t.Fatalf("ids: %+v", chat.Messages)
	}
	if chat.Messages[2].Content != `{"error":"boom"}` || chat.Messages[3].Role != "user" {
		t.Fatalf("result / text: %+v", chat.Messages[2:])
	}
	// a result whose call is gone becomes text instead of a dangling tool message
	orphan := `{"contents":[{"role":"user","parts":[{"functionResponse":{"name":"f","response":{"output":"ok"}}}]}]}`
	o := geminiBody(t, orphan, "claude-sonnet-5-5", false)
	if len(o.Messages) != 1 || o.Messages[0].Role != "user" {
		t.Fatalf("orphan: %+v", o.Messages)
	}
}

func TestGeminiSnakeCaseAndSchemas(t *testing.T) {
	body := `{"system_instruction":{"parts":[{"text":"sys"}]},
	  "contents":[{"parts":[{"text":"hi"},{"inline_data":{"mime_type":"image/png","data":"iVBORw0KGgo="}}]}],
	  "tools":[{"function_declarations":[{"name":"f","parameters":{"type":"OBJECT","propertyOrdering":["max_tokens"],
	    "properties":{"max_tokens":{"type":"INTEGER"},"nullable":{"type":"BOOLEAN","nullable":true},
	      "items_list":{"type":"ARRAY","items":{"type":"STRING"}}}}}]}],
	  "tool_config":{"function_calling_config":{"mode":"ANY","allowed_function_names":["f"]}},
	  "generation_config":{"max_output_tokens":77,"stop_sequences":["END"],"response_mime_type":"application/json",
	    "response_schema":{"type":"OBJECT","properties":{"a":{"type":"STRING"}}},"thinking_config":{"thinking_budget":0}}}`
	chat := geminiBody(t, body, "gpt-6.2-sol", false)
	if chat.Messages[0].Content != "sys" || chat.MaxTokens == nil || *chat.MaxTokens != 77 || len(chat.Stop) != 1 {
		t.Fatalf("snake_case: %+v", chat)
	}
	if chat.ReasoningEffort == nil || *chat.ReasoningEffort != "none" {
		t.Fatalf("thinking_budget 0: %v", chat.ReasoningEffort)
	}
	parts := chat.Messages[1].Content.([]interface{})
	file := parts[1].(map[string]interface{})["file"].(map[string]interface{})
	if file["file_data"] != "data:image/png;base64,iVBORw0KGgo=" || file["filename"] != "image.png" {
		t.Fatalf("inline image: %+v", file)
	}
	params := chat.Tools[0]["function"].(map[string]interface{})["parameters"].(map[string]interface{})
	props := params["properties"].(map[string]interface{})
	if params["type"] != "object" || params["propertyOrdering"] != nil || props["max_tokens"] == nil || props["nullable"] == nil {
		t.Fatalf("schema: %+v", params)
	}
	if props["nullable"].(map[string]interface{})["nullable"] != nil || props["items_list"].(map[string]interface{})["items"].(map[string]interface{})["type"] != "string" {
		t.Fatalf("nested schema: %+v", props)
	}
	choice, _ := json.Marshal(chat.ToolChoice)
	if string(choice) != `{"function":{"name":"f"},"type":"function"}` {
		t.Fatalf("tool choice: %s", choice)
	}
	format, _ := json.Marshal(chat.ResponseFormat)
	if !strings.Contains(string(format), `"json_schema"`) || !strings.Contains(string(format), `"type":"string"`) {
		t.Fatalf("response format: %s", format)
	}
}

func TestGeminiEffort(t *testing.T) {
	n := func(v int) *int { return &v }
	cases := []struct {
		tc   *geminiThinkingConfig
		want string
	}{
		{nil, ""}, {&geminiThinkingConfig{IncludeThoughts: true}, ""},
		{&geminiThinkingConfig{ThinkingLevel: "HIGH"}, "high"}, {&geminiThinkingConfig{ThinkingLevel: "low"}, "low"},
		{&geminiThinkingConfig{ThinkingLevel: "MINIMAL"}, "low"}, {&geminiThinkingConfig{ThinkingLevel: "MEDIUM"}, "medium"},
		{&geminiThinkingConfig{ThinkingBudget: n(0)}, "none"}, {&geminiThinkingConfig{ThinkingBudget: n(-1)}, ""},
		{&geminiThinkingConfig{ThinkingBudget: n(512)}, "low"}, {&geminiThinkingConfig{ThinkingBudget: n(8192)}, "medium"},
		{&geminiThinkingConfig{ThinkingBudget: n(24576)}, "high"},
	}
	for _, c := range cases {
		got := geminiEffortOf(c.tc)
		if (got == nil && c.want != "") || (got != nil && *got != c.want) {
			t.Errorf("%+v: got %v want %q", c.tc, got, c.want)
		}
	}
}

func TestGeminiRefusesWhatItCannotServe(t *testing.T) {
	for _, body := range []string{
		`{"contents":[{"parts":[{"text":"x"}]}],"tools":[{"googleSearch":{}}]}`,
		`{"contents":[{"parts":[{"text":"x"}]}],"tools":[{"urlContext":{}}]}`,
		`{"contents":[{"parts":[{"text":"x"}]}],"cachedContent":"cachedContents/1"}`,
		`{"contents":[{"parts":[{"fileData":{"mimeType":"application/pdf","fileUri":"https://generativelanguage.googleapis.com/v1beta/files/x"}}]}]}`,
		`{"contents":[{"parts":[{"text":"x"}]}],"generationConfig":{"responseModalities":["IMAGE"]}}`,
		`{"contents":[{"parts":[{"text":"x"}]}],"generationConfig":{"candidateCount":2}}`,
		`{"contents":[]}`,
	} {
		req, err := parseGeminiRequest([]byte(body))
		if err == nil {
			_, err = geminiChatRequest(req, "gemini-4-neon", false)
		}
		if _, ok := err.(*geminiInputError); !ok {
			t.Errorf("%s: want a 400, got %v", body, err)
		}
	}
}

func TestGeminiModelAction(t *testing.T) {
	for in, want := range map[string][2]string{
		"/gemini-4-neon:streamGenerateContent": {"gemini-4-neon", "streamGenerateContent"},
		"models/gpt-6.2-sol:generateContent":   {"gpt-6.2-sol", "generateContent"},
		"claude-opus-5-5:countTokens":          {"claude-opus-5-5", "countTokens"},
	} {
		model, action, ok := geminiModelAction(in)
		if !ok || model != want[0] || action != want[1] {
			t.Errorf("%s: %s %s %v", in, model, action, ok)
		}
	}
	for _, in := range []string{"gemini-4-neon", ":generateContent", "x:"} {
		if _, _, ok := geminiModelAction(in); ok {
			t.Errorf("%s must be refused", in)
		}
	}
}

var sdkEvent = regexp.MustCompile(`^\s*data: (.*)(?:\n\n|\r\r|\r\n\r\n)`)

// sdkChunks splits a body the way Google's GenAI SDK does.
func sdkChunks(t *testing.T, body string) []map[string]interface{} {
	t.Helper()
	var out []map[string]interface{}
	for {
		m := sdkEvent.FindStringSubmatch(body)
		if m == nil {
			break
		}
		var chunk map[string]interface{}
		if err := json.Unmarshal([]byte(m[1]), &chunk); err != nil {
			t.Fatalf("chunk %q: %v", m[1], err)
		}
		out = append(out, chunk)
		body = body[len(m[0]):]
	}
	if strings.TrimSpace(body) != "" {
		t.Fatalf("the SDK would fail on what is left: %q", body)
	}
	return out
}

func testGeminiWriter(t *testing.T) (*geminiWriter, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	return newGeminiWriter(c.Writer, "gemini-4-neon"), rec
}

// What writeChatStream writes for a reply with a text and a tool call.
func TestGeminiWriterStream(t *testing.T) {
	w, rec := testGeminiWriter(t)
	w.Header().Set("Content-Type", "text/event-stream")
	events := []string{
		": keep-alive",
		`data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"Let me "},"finish_reason":null}],"usage":{"prompt_tokens":10,"completion_tokens":1,"total_tokens":11}}`,
		`data: {"choices":[{"index":0,"delta":{"content":"look."},"finish_reason":null}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_9","type":"function","function":{"name":"read_file","arguments":""},"extra_content":{"google":{"thought_signature":"Q2lRQnNpZw=="}}}]},"finish_reason":null}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"file_"}}]},"finish_reason":null}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"path\":\"a.md\"}"}}]},"finish_reason":null}]}`,
		": keep-alive",
		`data: {"choices":[{"index":0,"delta":{"content":""},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":7,"total_tokens":17}}`,
		"data: [DONE]",
	}
	for _, e := range events {
		// written in two pieces, as the event renderer may do
		half := len(e) / 2
		w.Write([]byte(e[:half]))
		w.Write([]byte(e[half:] + "\n\n"))
	}
	w.finish()
	body := rec.Body.String()
	if strings.Contains(body, ":") && strings.Contains(body, ": keep-alive") {
		t.Fatal("SSE comments stall the GenAI SDK")
	}
	chunks := sdkChunks(t, body)
	if len(chunks) != 3 {
		t.Fatalf("chunks: %d\n%s", len(chunks), body)
	}
	text := func(c map[string]interface{}) string {
		cand := c["candidates"].([]interface{})[0].(map[string]interface{})
		parts := cand["content"].(map[string]interface{})["parts"].([]interface{})
		return parts[0].(map[string]interface{})["text"].(string)
	}
	if text(chunks[0])+text(chunks[1]) != "Let me look." {
		t.Fatalf("text: %s", body)
	}
	last := chunks[2]["candidates"].([]interface{})[0].(map[string]interface{})
	if last["finishReason"] != "STOP" {
		t.Fatalf("finish: %v", last)
	}
	part := last["content"].(map[string]interface{})["parts"].([]interface{})[0].(map[string]interface{})
	call := part["functionCall"].(map[string]interface{})
	if call["name"] != "read_file" || call["id"] != "call_9" || call["args"].(map[string]interface{})["file_path"] != "a.md" || part["thoughtSignature"] != "Q2lRQnNpZw==" {
		t.Fatalf("function call: %v", part)
	}
	usage := chunks[2]["usageMetadata"].(map[string]interface{})
	if usage["promptTokenCount"] != 10.0 || usage["candidatesTokenCount"] != 7.0 || usage["totalTokenCount"] != 17.0 {
		t.Fatalf("usage: %v", usage)
	}
}

func TestGeminiWriterStreamError(t *testing.T) {
	w, rec := testGeminiWriter(t)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Write([]byte(`data: {"choices":[{"index":0,"delta":{"content":"par"},"finish_reason":null}]}` + "\n\n"))
	w.Write([]byte(`data: {"error":{"message":"upstream overloaded","type":"chatnio_api_error"}}` + "\n\n"))
	w.Write([]byte("data: [DONE]\n\n"))
	body := rec.Body.String()
	i := strings.Index(body, `{"error"`)
	if i < 0 {
		t.Fatalf("no bare error chunk: %s", body)
	}
	var e map[string]map[string]interface{}
	if err := json.Unmarshal([]byte(body[i:]), &e); err != nil || e["error"]["code"] != 502.0 || e["error"]["status"] != "UNAVAILABLE" ||
		e["error"]["message"] != "upstream overloaded" {
		t.Fatalf("error chunk: %v %v", err, body[i:])
	}
}

func TestGeminiWriterWhole(t *testing.T) {
	w, rec := testGeminiWriter(t)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	w.Write([]byte(" ")) // waitWhole keep-alive
	w.Write([]byte(`{"id":"chatcmpl-1","choices":[{"index":0,"message":{"role":"assistant","content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"f","arguments":"{\"a\":1}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`))
	w.finish()
	body := rec.Body.String()
	if !strings.HasPrefix(body, " ") {
		t.Fatal("keep-alive spaces are passed on")
	}
	var resp map[string]interface{}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatal(err)
	}
	cand := resp["candidates"].([]interface{})[0].(map[string]interface{})
	part := cand["content"].(map[string]interface{})["parts"].([]interface{})[0].(map[string]interface{})
	if part["functionCall"].(map[string]interface{})["args"].(map[string]interface{})["a"] != 1.0 || cand["finishReason"] != "STOP" {
		t.Fatalf("whole: %s", body)
	}

	// a model the site lacks: 400, which Gemini CLI does not retry (a 404
	// starts its model fallback loop)
	w3, rec3 := testGeminiWriter(t)
	w3.Header().Set("Content-Type", "application/json")
	w3.WriteHeader(404)
	w3.Write([]byte(`{"error":{"message":"cannot find channel for model gemini-3-flash-preview","type":"invalid_request_error"}}`))
	w3.finish()
	if rec3.Code != 400 || !strings.Contains(rec3.Body.String(), `"INVALID_ARGUMENT"`) {
		t.Fatalf("missing model: %d %s", rec3.Code, rec3.Body.String())
	}
	// the setup hint is for Google names Gemini CLI asks for by itself, not
	// for a model the user picked that is only out of channels
	if strings.Contains(rec3.Body.String(), "-m") {
		t.Fatalf("a site model gets the plain message: %s", rec3.Body.String())
	}
	w4, rec4 := testGeminiWriter(t)
	w4.model = "gemini-3-flash-preview"
	w4.Header().Set("Content-Type", "application/json")
	w4.WriteHeader(404)
	w4.Write([]byte(`{"error":{"message":"cannot find channel for model gemini-3-flash-preview","type":"invalid_request_error"}}`))
	w4.finish()
	if rec4.Code != 400 || !strings.Contains(rec4.Body.String(), "/v1beta/models") {
		t.Fatalf("a Google preview name gets the setup hint: %d %s", rec4.Code, rec4.Body.String())
	}
	for name, want := range map[string]bool{"gemini-3-flash-preview": true, "gemini-3-pro-preview": true, "flash-lite": true,
		"auto-gemini-3": true, "gemini-4-hydrogen": false, "claude-sonnet-5-5": false} {
		if geminiGoogleOnlyName(name) != want {
			t.Errorf("geminiGoogleOnlyName(%s) != %v", name, want)
		}
	}

	// an error from the relay (403, balance)
	w2, rec2 := testGeminiWriter(t)
	w2.Header().Set("Content-Type", "application/json")
	w2.WriteHeader(403)
	w2.Write([]byte(`{"error":{"message":"余额不足","type":"quota_exceeded_error"}}`))
	w2.finish()
	var e map[string]map[string]interface{}
	if err := json.Unmarshal(rec2.Body.Bytes(), &e); err != nil || rec2.Code != 403 || e["error"]["status"] != "PERMISSION_DENIED" || e["error"]["message"] != "余额不足" {
		t.Fatalf("error: %d %s", rec2.Code, rec2.Body.String())
	}
}

func TestGeminiSignatureMustBeBase64(t *testing.T) {
	ok := &geminiCallAcc{name: "f", extra: thoughtSignatureExtra("Q2lRQnNpZw==")}
	if ok.part()["thoughtSignature"] != "Q2lRQnNpZw==" {
		t.Fatal("a base64 signature is passed on")
	}
	bad := &geminiCallAcc{name: "f", extra: thoughtSignatureExtra("not base64!")}
	if _, has := bad.part()["thoughtSignature"]; has {
		t.Fatal("protobuf clients fail on a signature that is not base64")
	}
}
