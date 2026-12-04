package manager

import (
	"encoding/base64"
	"strings"
	"testing"
)

func filePart(name, dataURL string) map[string]interface{} {
	return map[string]interface{}{"type": "file", "file": map[string]interface{}{"filename": name, "file_data": dataURL}}
}

func TestTransformFileParts(t *testing.T) {
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4 fake"))
	txt := base64.StdEncoding.EncodeToString([]byte("line one\nline two"))
	content := []interface{}{
		map[string]interface{}{"type": "text", "text": "Summarise these."},
		filePart("report.pdf", "data:application/pdf;base64,"+pdf),
		filePart("notes.md", txt), // plain base64, type from the extension
		filePart("chart.png", "data:image/png;base64,iVBORw0KGgo="),
	}
	messages, err := transformChecked([]Message{{Role: "user", Content: content}})
	if err != nil {
		t.Fatal(err)
	}
	m := messages[0]
	if len(m.Files) != 1 || m.Files[0].Filename != "report.pdf" || m.Files[0].MediaType != "application/pdf" || m.Files[0].Data != pdf {
		t.Fatalf("files: %+v", m.Files)
	}
	if !strings.Contains(m.Content, "Summarise these.") || !strings.Contains(m.Content, "--- notes.md ---\nline one\nline two") ||
		!strings.Contains(m.Content, "data:image/png;base64,iVBORw0KGgo=") {
		t.Fatalf("content: %q", m.Content)
	}

	for name, part := range map[string]map[string]interface{}{
		"file_id": {"type": "file", "file": map[string]interface{}{"file_id": "file-abc"}},
		"docx":    filePart("a.docx", "data:application/vnd.openxmlformats-officedocument.wordprocessingml.document;base64,"+txt),
		"base64":  filePart("a.pdf", "data:application/pdf;base64,@@@"),
	} {
		if _, err := transformChecked([]Message{{Role: "user", Content: []interface{}{part}}}); err == nil {
			t.Errorf("%s must be refused", name)
		}
	}
}

func TestFilesRaiseTheEstimate(t *testing.T) {
	big := base64.StdEncoding.EncodeToString(make([]byte, 120000))
	messages, _ := transformChecked([]Message{{Role: "user", Content: []interface{}{filePart("a.pdf", "data:application/pdf;base64,"+big)}}})
	out := withFilesForEstimate(messages)
	if len(out) != 2 || strings.Count(out[1].Content, "x") != 120000/12+1000 {
		t.Fatalf("estimate message: %d messages", len(out))
	}
	if len(withFilesForEstimate(transform([]Message{{Role: "user", Content: "hi"}}))) != 1 {
		t.Fatal("no files: unchanged")
	}
}
