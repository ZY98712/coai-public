package openai

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func decodedBody(t *testing.T, c *ChatInstance, props *adaptercommon.ChatProps, stream bool) map[string]interface{} {
	t.Helper()
	body, err := json.Marshal(c.GetChatBody(props, stream))
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}

func f32(v float32) *float32 { return &v }
func i(v int) *int           { return &v }

func TestGPT6FamilyRequestParameters(t *testing.T) {
	c := NewChatInstance("https://api.openai.com", "unused")
	for _, model := range []string{"gpt-6-astra", "gpt-6-sol", "gpt-6-luna", "gpt-6.1-sol", "gpt-6.1-terra"} {
		body := decodedBody(t, c, &adaptercommon.ChatProps{
			Model:       model,
			MaxTokens:   i(2000),
			Temperature: f32(0.7),
			TopP:        f32(0.9),
		}, true)

		if body["max_completion_tokens"] != float64(2000) {
			t.Errorf("%s: want max_completion_tokens, got %v", model, body)
		}
		for _, key := range []string{"max_tokens", "temperature", "top_p"} {
			if _, ok := body[key]; ok {
				t.Errorf("%s: %s must be omitted: %v", model, key, body)
			}
		}
		if _, ok := body["stream_options"]; !ok {
			t.Errorf("%s: stream usage should be requested on api.openai.com", model)
		}
	}
}

func TestGrokRequestParameters(t *testing.T) {
	for _, endpoint := range []string{"https://api.x.ai", "https://us.api.x.ai"} {
		c := NewChatInstance(endpoint, "unused")
		body := decodedBody(t, c, &adaptercommon.ChatProps{
			Model:            "grok-4.7",
			MaxTokens:        i(1500),
			Temperature:      f32(0.6),
			PresencePenalty:  f32(0.5),
			FrequencyPenalty: f32(0.5),
		}, true)

		if body["max_completion_tokens"] != float64(1500) {
			t.Errorf("%s: want max_completion_tokens, got %v", endpoint, body)
		}
		for _, key := range []string{"max_tokens", "presence_penalty", "frequency_penalty"} {
			if _, ok := body[key]; ok {
				t.Errorf("%s: %s must be omitted for Grok: %v", endpoint, key, body)
			}
		}
		if body["temperature"] != 0.6 {
			t.Errorf("%s: Grok keeps the user's temperature, got %v", endpoint, body["temperature"])
		}
		if _, ok := body["stream_options"]; !ok {
			t.Errorf("%s: xAI documents stream_options.include_usage", endpoint)
		}
	}
}

func TestOlderModelsUnchanged(t *testing.T) {
	c := NewChatInstance("https://api.openai.com", "unused")
	body := decodedBody(t, c, &adaptercommon.ChatProps{
		Model:            "gpt-4o-mini",
		MaxTokens:        i(1000),
		Temperature:      f32(0.3),
		PresencePenalty:  f32(0.2),
		FrequencyPenalty: f32(0.2),
	}, false)
	if body["max_tokens"] != float64(1000) || body["temperature"] != 0.3 {
		t.Fatalf("gpt-4o-mini request changed: %v", body)
	}
	if _, ok := body["presence_penalty"]; !ok {
		t.Fatalf("gpt-4o-mini keeps penalties: %v", body)
	}

	// GPT-5.x keeps its previous behaviour (temperature fixed to 1).
	body = decodedBody(t, c, &adaptercommon.ChatProps{Model: "gpt-5.6-sol", MaxTokens: i(500), Temperature: f32(0.3)}, false)
	if body["max_completion_tokens"] != float64(500) || body["temperature"] != float64(1) {
		t.Fatalf("gpt-5.6 request changed: %v", body)
	}
}

func TestUsageIncludesReasoningOutsideCompletion(t *testing.T) {
	c := &ChatInstance{}

	// xAI example: total = prompt + completion + reasoning.
	chunk, err := c.ProcessLine(`{"choices":[],"usage":{"prompt_tokens":32,"completion_tokens":9,"total_tokens":135,"completion_tokens_details":{"reasoning_tokens":94}}}`, false)
	if err != nil || chunk.Usage == nil || *chunk.Usage.OutputTokens != 103 || *chunk.Usage.InputTokens != 32 {
		t.Fatalf("xAI reasoning must be billed as output: %+v %v", chunk, err)
	}

	// OpenAI: completion already includes reasoning, total = prompt + completion.
	chunk, _ = c.ProcessLine(`{"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120,"completion_tokens_details":{"reasoning_tokens":15}}}`, false)
	if *chunk.Usage.OutputTokens != 20 {
		t.Fatalf("OpenAI reasoning must not be counted twice: %d", *chunk.Usage.OutputTokens)
	}

	// No total reported: unchanged.
	chunk, _ = c.ProcessLine(`{"choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5}}`, false)
	if *chunk.Usage.OutputTokens != 5 {
		t.Fatalf("missing total: %d", *chunk.Usage.OutputTokens)
	}
}

func TestImageModelDetection(t *testing.T) {
	for _, model := range []string{"gpt-image-2", "gpt-image-2.6-sunburst", "gpt-image-2.6-flare", "gpt-image-1.5", "chatgpt-image-latest", "grok-imagine-image", "grok-imagine-image-2.0", "dall-e-3"} {
		if !globals.IsOpenAIDalleModel(model) {
			t.Errorf("%s should use the images API", model)
		}
	}
	for _, model := range []string{"gpt-4o-mini", "gpt-6-astra", "grok-4.7", "gpt-4-dalle"} {
		if globals.IsOpenAIDalleModel(model) {
			t.Errorf("%s is not an image model", model)
		}
	}
}

func TestBuildImageRequest(t *testing.T) {
	r := buildImageRequest("gpt-image-2.6-sunburst", "a cat", nil)
	if r.Size != ImageSize1024 || r.ResponseFormat != "" || r.N != 1 {
		t.Fatalf("GPT image request: %+v", r)
	}
	r = buildImageRequest("grok-imagine-image-2.0", "a cat", nil)
	if r.Size != "" || r.ResponseFormat != "b64_json" {
		t.Fatalf("Grok image request: %+v", r)
	}
	body, _ := json.Marshal(r)
	var decoded map[string]interface{}
	json.Unmarshal(body, &decoded)
	if _, ok := decoded["size"]; ok {
		t.Fatalf("Grok image request must not send size: %s", body)
	}
}

func TestCreateImageReturnsBase64AndUsage(t *testing.T) {
	var got map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/generations" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"b64_json":"aGVsbG8="}],"usage":{"input_tokens":12,"output_tokens":4160,"total_tokens":4172,"input_tokens_details":{"text_tokens":12,"image_tokens":0}}}`))
	}))
	defer server.Close()

	c := NewChatInstance(server.URL, "unused")
	content, usage, err := c.CreateImage(&adaptercommon.ChatProps{
		Model:   "gpt-image-2",
		Message: []globals.Message{{Role: globals.User, Content: "a cat"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got["model"] != "gpt-image-2" || got["size"] != "1024x1024" {
		t.Fatalf("request body: %v", got)
	}
	if _, ok := got["response_format"]; ok {
		t.Fatalf("GPT image models do not accept response_format: %v", got)
	}
	if usage == nil || *usage.InputTokens != 12 || *usage.OutputTokens != 4160 {
		t.Fatalf("usage: %+v", usage)
	}
	if content == "" || content[0] != '!' {
		t.Fatalf("expected image markdown, got %q", content)
	}
}

func TestCreateImageEmptyDataIsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[]}`))
	}))
	defer server.Close()

	c := NewChatInstance(server.URL, "unused")
	if _, _, err := c.CreateImage(&adaptercommon.ChatProps{
		Model:   "gpt-image-2",
		Message: []globals.Message{{Role: globals.User, Content: "a cat"}},
	}); err == nil {
		t.Fatal("an empty image list must be an error, not a crash")
	}
}
