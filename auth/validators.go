package auth

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

func isInRange(content string, min, max int) bool {
	content = strings.TrimSpace(content)
	return len(content) >= min && len(content) <= max
}

func validateUsername(username string) bool {
	// characters, as the page and the VARCHAR(24) column count them (19.71:
	// bytes were counted, so a Chinese name of 9 characters passed the form
	// and failed at the last step); "deleted-..." is the name a deleted
	// account gets (19.71)
	n := utf8.RuneCountInString(strings.TrimSpace(username))
	return n >= 2 && n <= 24 && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(username)), "deleted-")
}

func validateUsernameOrEmail(username string) bool {
	return isInRange(username, 1, 255)
}

func validatePassword(password string) bool {
	return isInRange(password, 6, 36)
}

func validateEmail(email string) bool {
	if !isInRange(email, 1, 255) {
		return false
	}

	exp := regexp.MustCompile(`^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$`)
	return exp.MatchString(email)
}

func validateCode(code string) bool {
	return isInRange(code, 1, 64)
}
