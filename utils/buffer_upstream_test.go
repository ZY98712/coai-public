package utils

import (
	"chat/globals"
	"testing"
)

// 19.104: the provider's id and model are kept from the first chunk that
// carries them.
func TestBufferKeepsTheFirstProviderID(t *testing.T) {
	b := NewBuffer("claude-sonnet-5-5", nil, testCharge(globals.TokenBilling))
	b.WriteChunk(&globals.Chunk{Content: "hi"})
	if id, model := b.Upstream(); id != "" || model != "" {
		t.Fatalf("nothing yet: %q %q", id, model)
	}
	b.WriteChunk(&globals.Chunk{ResponseID: "msg_01", ResponseModel: "claude-sonnet-5-5"})
	b.WriteChunk(&globals.Chunk{ResponseID: "msg_02", ResponseModel: "other"})
	b.SetUpstream("  ", "")
	if id, model := b.Upstream(); id != "msg_01" || model != "claude-sonnet-5-5" {
		t.Fatalf("first one stays: %q %q", id, model)
	}
}
