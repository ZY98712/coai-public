package utils

import (
	"bufio"
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestUpstreamHTMLMessage(t *testing.T) {
	page := `<!DOCTYPE html><html><head><title>api.example.com | 524: A timeout occurred</title></head><body>...</body></html>`
	if !LooksLikeHTML(page) || !LooksLikeHTML("  <html><body>x</body></html>") {
		t.Fatal("pages not recognised")
	}
	if LooksLikeHTML(`{"error":{"message":"bad"}}`) || LooksLikeHTML("") || LooksLikeHTML("<not a page") {
		t.Fatal("non-pages recognised")
	}
	msg := UpstreamHTMLMessage(524, page)
	if !strings.Contains(msg, "HTTP 524") || !strings.Contains(msg, "524: A timeout occurred") || !strings.Contains(msg, "网关故障或超时") || strings.Contains(msg, "<") {
		t.Fatalf("message: %s", msg)
	}
	var body struct {
		Error struct{ Type, Message string } `json:"error"`
	}
	if err := json.Unmarshal([]byte(UpstreamHTMLErrorBody(502, page)), &body); err != nil || body.Error.Message == "" || body.Error.Type != "upstream_unavailable" {
		t.Fatalf("body: %v %+v", err, body)
	}
	if m := UpstreamHTMLMessage(403, "<html><body>blocked</body></html>"); !strings.Contains(m, "防火墙") {
		t.Fatalf("403: %s", m)
	}
}

// An event line longer than 64KB (a picture in base64) is read whole.
func TestLongSSELine(t *testing.T) {
	long := strings.Repeat("A", 300*1024)
	stream := "data: {\"x\":\"" + long + "\"}\n\ndata: [DONE]\n\n"
	var got []string
	err := processFullSSE(io.NopCloser(bufio.NewReader(strings.NewReader(stream))), func(s string) error {
		got = append(got, s)
		return nil
	})
	if err != nil {
		t.Fatalf("error: %v", err.Error)
	}
	if len(got) == 0 || len(got[0]) < 300*1024 {
		t.Fatalf("events: %d", len(got))
	}
	got = nil
	if err := processLegacySSE(io.NopCloser(strings.NewReader(stream)), func(s string) error {
		got = append(got, s)
		return nil
	}); err != nil {
		t.Fatalf("legacy error: %v", err.Error)
	}
	total := 0
	for _, g := range got {
		total += len(g)
	}
	if total < 300*1024 {
		t.Fatalf("legacy lost data: %d bytes", total)
	}
}
