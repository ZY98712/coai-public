package utils

import (
	"chat/globals"
	"encoding/json"
	"testing"
)

func TestToolCallSignatureKeptAcrossChunks(t *testing.T) {
	b := &Buffer{}
	first := globals.ToolCalls{{Id: "call_1", Type: "function", Function: globals.ToolCallFunction{Name: "weather", Arguments: `{"ci`}}}
	second := globals.ToolCalls{{Function: globals.ToolCallFunction{Arguments: `ty":"x"}`}, ExtraContent: json.RawMessage(`{"google":{"thought_signature":"c2ln"}}`)}}
	b.AddToolCalls(&first)
	b.AddToolCalls(&second)
	calls := *b.GetToolCalls()
	if len(calls) != 1 || calls[0].Function.Arguments != `{"city":"x"}` || string(calls[0].ExtraContent) != `{"google":{"thought_signature":"c2ln"}}` {
		t.Fatalf("%+v", calls)
	}
}
