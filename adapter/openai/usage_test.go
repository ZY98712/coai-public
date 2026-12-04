package openai

import (
	"chat/adapter/common"
	"chat/globals"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStreamOptionsOfficialOnly(t *testing.T) {
	for _, endpoint := range []string{"https://api.openai.com", "https://compatible.example"} {
		c := NewChatInstance(endpoint, "unused")
		for _, stream := range []bool{true, false} {
			for _, model := range []string{"gpt-4", globals.GPT3TurboInstruct} {
				body, _ := json.Marshal(c.GetChatBody(&adaptercommon.ChatProps{Model: model}, stream))
				var decoded map[string]interface{}
				json.Unmarshal(body, &decoded)
				_, found := decoded["stream_options"]
				if found != (stream && endpoint == "https://api.openai.com") {
					t.Fatalf("unexpected options: %s", body)
				}
			}
		}
	}
}

func TestUsageOnlyAndErrorEvents(t *testing.T) {
	c := &ChatInstance{}
	for _, legacy := range []bool{false, true} {
		chunk, err := c.ProcessLine(`{"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20,"prompt_tokens_details":{"cached_tokens":50},"completion_tokens_details":{"reasoning_tokens":15}}}`, legacy)
		if err != nil || chunk.Usage == nil || *chunk.Usage.InputTokens != 100 || *chunk.Usage.OutputTokens != 20 {
			t.Fatalf("usage-only chunk lost: %+v %v", chunk, err)
		}
		if _, err = c.ProcessLine(`{"error":{"message":"overloaded","type":"server_error"}}`, legacy); err == nil {
			t.Fatal("error event swallowed")
		}
	}
}

func TestStreamPublishesUsageOnlyOnSuccess(t *testing.T) {
	for _, fail := range []bool{false, true} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"hello"}}]}`)
			fmt.Fprintln(w, `data: {"choices":[],"usage":{"prompt_tokens":100,"completion_tokens":20}}`)
			if fail {
				fmt.Fprintln(w, `data: {"error":{"message":"failed","type":"server_error"}}`)
			}
			fmt.Fprintln(w, "data: [DONE]")
		}))
		c := NewChatInstance(s.URL, "unused")
		var usage *globals.TokenUsage
		text := ""
		err := c.CreateStreamChatRequest(&adaptercommon.ChatProps{Model: "gpt-4"}, func(chunk *globals.Chunk) error {
			text += chunk.Content
			if chunk.Usage != nil {
				usage = chunk.Usage
			}
			return nil
		})
		s.Close()
		if text != "hello" || (err != nil) != fail || (usage == nil) != fail {
			t.Fatalf("failed=%v text=%q usage=%+v err=%v", fail, text, usage, err)
		}
	}
}

func TestStreamCallbackError(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"hello"}}]}`)
	}))
	defer s.Close()
	want := errors.New("interrupted")
	err := NewChatInstance(s.URL, "unused").CreateStreamChatRequest(&adaptercommon.ChatProps{Model: "gpt-4"}, func(*globals.Chunk) error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("lost callback error: %v", err)
	}
}

func TestMissingUsageDoesNotInventOfficialCounts(t *testing.T) {
	c := &ChatInstance{}
	for _, event := range []string{`{"choices":[{"delta":{"content":"hello"}}]}`, `{"choices":[],"usage":null}`} {
		chunk, err := c.ProcessLine(event, false)
		if err != nil || chunk.Usage != nil {
			t.Fatalf("missing usage treated as official: %v %+v", err, chunk)
		}
	}
}

// TestChatUsageCacheWrites: Chat Completions reports cache writes in
// prompt_tokens_details (GPT-5.6 and later bill them at 1.25x input).
func TestChatUsageCacheWrites(t *testing.T) {
	var u ResponseUsage
	if err := json.Unmarshal([]byte(`{"prompt_tokens":12000,"completion_tokens":100,"total_tokens":12100,"prompt_tokens_details":{"cached_tokens":4000,"cache_write_tokens":7000}}`), &u); err != nil {
		t.Fatal(err)
	}
	got := u.normalized()
	if *got.CacheReadTokens != 4000 || *got.CacheWriteTokens != 7000 || got.CacheWrite1hTokens != nil {
		t.Fatalf("usage: %+v", got)
	}
}
