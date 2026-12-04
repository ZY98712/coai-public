package middleware

import "testing"

func TestRealtimeProtocolKey(t *testing.T) {
	cases := map[string]string{
		"realtime, openai-insecure-api-key.sk-abc123, openai-beta.realtime-v1": "sk-abc123",
		"openai-insecure-api-key.sk-x":                                         "sk-x",
		"realtime":                                                             "",
		"openai-insecure-api-key.not-a-key":                                    "",
		"":                                                                     "",
	}
	for header, want := range cases {
		if got := realtimeProtocolKey(header); got != want {
			t.Errorf("realtimeProtocolKey(%q) = %q, want %q", header, got, want)
		}
	}
}
