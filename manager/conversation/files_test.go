package conversation

import (
	"strings"
	"testing"
)

func TestOriginalPDFStaysWithTheMessage(t *testing.T) {
	c := NewAnonymousConversation()
	big := "data:application/pdf;base64," + strings.Repeat("A", 44<<20) // 33 MB
	err := c.AddMessageFromForm(&FormMessage{Message: "what is in it?", Knowledge: true, Files: []FormFile{
		{Name: "a.pdf", Data: "data:application/pdf;base64,JVBERi0="},
		{Name: "x.png", Data: "data:image/png;base64,AAAA"},
		{Name: "big.pdf", Data: big},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Knowledge {
		t.Fatal("knowledge switch")
	}
	files := c.Message[len(c.Message)-1].Files
	if len(files) != 1 || files[0].Filename != "a.pdf" || files[0].Data != "JVBERi0=" || files[0].MediaType != "application/pdf" {
		t.Fatalf("only the PDF within the limit: %+v", files)
	}
	// the copies made for each request keep it (it is never serialized)
	for _, restart := range []bool{false, true} {
		cp := CopyMessage(c.GetChatMessage(restart))
		if got := cp[len(cp)-1].Files; len(got) != 1 || got[0].Data != "JVBERi0=" {
			t.Fatalf("restart=%v: lost the PDF: %+v", restart, got)
		}
	}
	if strings.Contains(c.GetMessageById(len(c.Message)-1).Content, "JVBERi0=") {
		t.Fatal("the PDF is not in the stored text")
	}
}
