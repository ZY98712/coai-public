package channel

import "testing"

func TestGetRandomSecretIgnoresBlankLinesAndSpaces(t *testing.T) {
	c := &Channel{Secret: "  xai-abc123 \r\n\n"}
	for i := 0; i < 50; i++ {
		if got := c.GetRandomSecret(); got != "xai-abc123" {
			t.Fatalf("got %q", got)
		}
	}

	c = &Channel{Secret: "key-a\nkey-b\n"}
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		seen[c.GetRandomSecret()] = true
	}
	if len(seen) != 2 || !seen["key-a"] || !seen["key-b"] {
		t.Fatalf("expected both keys and no empty key, got %v", seen)
	}

	if (&Channel{Secret: " \n "}).GetRandomSecret() != "" {
		t.Fatal("only blank lines should give an empty secret")
	}
}
