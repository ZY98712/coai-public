package claude

import (
	"chat/adapter/common"
	"chat/globals"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClaudeCumulativeCacheUsage(t *testing.T) {
	for _, finish := range []string{"stop", "error", "truncated"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintln(w, `data: {"type":"message_start","message":{"usage":{"input_tokens":10,"output_tokens":1,"cache_read_input_tokens":90,"cache_creation_input_tokens":20}}}`)
			fmt.Fprintln(w, `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"hello"}}`)
			fmt.Fprintln(w, `data: {"type":"message_delta","usage":{"output_tokens":5}}`)
			fmt.Fprintln(w, `data: {"type":"message_delta","usage":{"output_tokens":7}}`)
			switch finish {
			case "stop":
				fmt.Fprintln(w, `data: {"type":"message_stop"}`)
			case "error":
				fmt.Fprintln(w, `data: {"type":"error","error":{"type":"overloaded_error","message":"overloaded"}}`)
			}
		}))
		var usage *globals.TokenUsage
		text := ""
		err := NewChatInstance(s.URL, "unused").CreateStreamChatRequest(&adaptercommon.ChatProps{Model: "claude-test"}, func(chunk *globals.Chunk) error {
			text += chunk.Content
			if chunk.Usage != nil {
				usage = chunk.Usage
			}
			return nil
		})
		s.Close()
		if text != "hello" {
			t.Fatal(text)
		}
		if finish != "stop" {
			if err == nil || usage != nil {
				t.Fatalf("incomplete usage accepted: %s %v %+v", finish, err, usage)
			}
		} else if err != nil || usage == nil || *usage.InputTokens != 120 || *usage.OutputTokens != 7 {
			t.Fatalf("bad cumulative report: %v %+v", err, usage)
		}
	}
}

func TestFinishReasonFromStopReason(t *testing.T) {
	for stop, want := range map[string]string{"max_tokens": "length", "model_context_window_exceeded": "length", "refusal": "content_filter", "end_turn": "", "tool_use": "", "": ""} {
		if got := finishReason(stop); got != want {
			t.Errorf("%q: got %q, want %q", stop, got, want)
		}
	}
}
