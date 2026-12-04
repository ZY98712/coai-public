package utils

import (
	crand "crypto/rand"
	"encoding/hex"
	"path"
	"regexp"
	"strings"
)

// downloadHash: the name of a generated download (32 to 64 hex characters).
var downloadHash = regexp.MustCompile(`^[0-9a-f]{32,64}$`)

// IsDownloadHash tells whether a download name is one this site makes (and
// so cannot point at another file, like "../config").
func IsDownloadHash(hash string) bool {
	return downloadHash.MatchString(hash)
}

// RandomHex returns n random bytes as hex (2n characters): a name nobody
// can guess.
func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := crand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// SafeFileName makes a name (a title someone typed, a file name a model
// wrote) usable as one file name: no folders, no "..", no control
// characters. Empty or unusable names become fallback.
func SafeFileName(name, fallback string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|':
			return '_'
		case r < 32 || r == 127:
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	name = strings.Trim(name, ".")
	if len([]rune(name)) > 120 {
		name = string([]rune(name)[:120])
	}
	if name == "" {
		return fallback
	}
	return name
}

// SafeRelativePath cleans a relative path a model wrote (a file of a
// generated project) so it stays inside its folder: "" when it cannot.
func SafeRelativePath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if strings.ContainsRune(p, 0) || strings.HasPrefix(p, "/") {
		return ""
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return ""
	}
	return clean
}

// RandomToken returns n random letters and digits (crypto/rand): for links
// that must not be guessed.
func RandomToken(n int) string {
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	if _, err := crand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		// 248 = 4 × 62: values above it are drawn again, so each
		// character is equally likely
		for b[i] >= 248 {
			var one [1]byte
			if _, err := crand.Read(one[:]); err != nil {
				panic(err)
			}
			b[i] = one[0]
		}
		b[i] = charset[int(b[i])%len(charset)]
	}
	return string(b)
}
