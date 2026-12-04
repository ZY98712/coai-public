package manager

import (
	"chat/globals"
	"testing"
)

// finish_reason tells a cut-off answer from a finished one (it was always
// "stop").
func TestFinishReasonOf(t *testing.T) {
	buffer := testBuffer("gpt-6.2-sol")
	buffer.WriteChunk(&globals.Chunk{Content: "部分回答"})
	if got := finishReasonOf(buffer, false); got != "stop" {
		t.Fatalf("no reason: %s", got)
	}
	buffer.WriteChunk(&globals.Chunk{Finish: "length"})
	if got := finishReasonOf(buffer, false); got != "length" {
		t.Fatalf("length: %s", got)
	}
	if got := finishReasonOf(buffer, true); got != "tool_calls" {
		t.Fatalf("tools: %s", got)
	}
	filtered := testBuffer("m")
	filtered.WriteChunk(&globals.Chunk{Finish: "content_filter"})
	if got := finishReasonOf(filtered, false); got != "content_filter" {
		t.Fatalf("filter: %s", got)
	}
	if got := getFinishReason(buffer, false); got != nil {
		t.Fatalf("not the end yet: %v", got)
	}
}
