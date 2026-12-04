package utils

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// KeyFingerprint names an upstream key without storing it: the first 12
// hex digits of its SHA-256.
func KeyFingerprint(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])[:12]
}
