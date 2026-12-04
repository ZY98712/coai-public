package utils

import (
	"chat/globals"
	"strings"
	"testing"
)

func TestStripInlineImageData(t *testing.T) {
	payload := strings.Repeat("QUJD", 100000) // ~400 KB of base64
	content := "here you go\n![image](data:image/png;base64," + payload + ")"
	stripped := StripInlineImageData(content)
	if strings.Contains(stripped, payload) || !strings.Contains(stripped, "here you go") {
		t.Fatalf("payload not stripped: %d bytes left", len(stripped))
	}
}

func TestImageMarkdownNotBilledAsTextTokens(t *testing.T) {
	b := &Buffer{Model: "gpt-image-2", Charge: testCharge(globals.TokenBilling)}
	b.Write("![image](data:image/png;base64," + strings.Repeat("QUJD", 100000) + ")")
	if tokens := b.CountOutputToken(false); tokens > 50 {
		t.Fatalf("a base64 image without upstream usage was counted as %d tokens", tokens)
	}
}

func TestTokenCountIgnoresImageData(t *testing.T) {
	image := "data:image/png;base64," + strings.Repeat("QUJD", 500000) // ~2 MB
	messages := []globals.Message{{Role: globals.User, Content: "what is this?\n" + image}}
	tokens := NumTokensFromMessages(messages, "gpt-4o-mini", false)
	if tokens < EstimatedImageTokens || tokens > EstimatedImageTokens+50 {
		t.Fatalf("an inline image should count as about %d tokens, got %d", EstimatedImageTokens, tokens)
	}
}
