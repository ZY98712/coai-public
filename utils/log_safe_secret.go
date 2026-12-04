package utils

import (
	"net/url"
	"strings"
)

// secretHeaders are request headers that carry a key: the debug log shows
// only their first characters.
var secretHeaders = map[string]bool{
	"authorization": true, "x-api-key": true, "api-key": true, "x-goog-api-key": true,
	"cookie": true, "proxy-authorization": true, "openai-organization": false,
}

func maskSecret(value string) string {
	if len(value) <= 12 {
		return "***"
	}
	return value[:10] + "***"
}

// LogSafeHeaders prints request headers for the debug log with the keys
// hidden (debug logs end up in support chats and screenshots).
func LogSafeHeaders(headers map[string]string) string {
	safe := make(map[string]string, len(headers))
	for k, v := range headers {
		if secretHeaders[strings.ToLower(k)] {
			v = maskSecret(v)
		}
		safe[k] = v
	}
	return Marshal(safe)
}

// LogSafeURI hides a key passed in the address (Gemini's ?key=).
func LogSafeURI(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.RawQuery == "" {
		return uri
	}
	q := u.Query()
	changed := false
	for _, name := range []string{"key", "api_key", "apikey", "access_token", "token"} {
		if v := q.Get(name); v != "" {
			q.Set(name, maskSecret(v))
			changed = true
		}
	}
	if !changed {
		return uri
	}
	u.RawQuery = q.Encode()
	return u.String()
}
