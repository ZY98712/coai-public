package memory

import (
	"chat/globals"
	"testing"
)

func TestNotesGoInTheLatestMessage(t *testing.T) {
	in := []globals.Message{
		{Role: globals.System, Content: "preset"},
		{Role: globals.User, Content: "first"},
		{Role: globals.Assistant, Content: "answer"},
		{Role: globals.User, Content: "second"},
	}
	out := InjectLatest(in, "[用户备忘录] x")
	if out[0].Content != "preset" || out[1].Content != "first" || out[3].Content != "[用户备忘录] x\n\nsecond" {
		t.Fatalf("%+v", out)
	}
	if in[3].Content != "second" {
		t.Fatal("the conversation itself is not changed")
	}
	if got := InjectLatest([]globals.Message{{Role: globals.System, Content: "s"}}, "p"); got[0].Content != "s\n\np" {
		t.Fatal("no user message: the system prompt")
	}
}
