package auth

import (
	"chat/globals"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// Registration sources (19.103): each promotion channel gets its own link,
// e.g. https://site/?from=zhihu, and the admin page counts how many
// accounts, first uses and top-ups each one brought.

const (
	SourceDirect = "direct" // no tag and no other site: typed in, bookmarked, or the app
	SourceInvite = "invite" // came by a user's invite link (?aff=)
	sourceRefTag = "ref:"   // another site sent the visitor: ref:zhihu.com
)

// CleanSource keeps a tag to letters (Chinese too, e.g. ?from=小红书),
// digits, "-", "_" and ".", lowercased, at most 32 characters.
func CleanSource(tag string) string {
	tag = strings.ToLower(strings.TrimSpace(tag))
	var b strings.Builder
	n := 0
	for _, r := range tag {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
			if n++; n >= 32 {
				break
			}
		}
	}
	return b.String()
}

// cleanHost keeps the host of a referring site without "www." / "m.".
func cleanHost(ref string) string {
	ref = strings.ToLower(strings.TrimSpace(ref))
	if ref == "" {
		return ""
	}
	if !strings.Contains(ref, "://") {
		ref = "https://" + ref
	}
	u, err := url.Parse(ref)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	host := u.Hostname()
	for _, prefix := range []string{"www.", "m.", "mobile."} {
		host = strings.TrimPrefix(host, prefix)
	}
	if len(host) > 64 || !strings.Contains(host, ".") {
		return ""
	}
	for _, r := range host {
		if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '.') {
			return ""
		}
	}
	return host
}

func cleanLanding(landing string) string {
	landing = strings.TrimSpace(landing)
	if u, err := url.Parse(landing); err == nil {
		landing = u.Path // no query: it can hold codes
	}
	if !strings.HasPrefix(landing, "/") {
		return ""
	}
	if len(landing) > 120 {
		landing = landing[:120]
	}
	return landing
}

// SourceOf decides the source an account is counted under: the link's tag,
// else an invite link, else the site that sent the visitor, else direct.
func SourceOf(from, ref string, invited bool, self string) (source, host string) {
	host = cleanHost(ref)
	if host != "" && host == cleanHost(self) {
		host = "" // moving between this site's own pages
	}
	if tag := CleanSource(from); tag != "" {
		return tag, host
	}
	if invited {
		return SourceInvite, host
	}
	if host != "" {
		return sourceRefTag + host, host
	}
	return SourceDirect, host
}

// RecordSource stores where a new account came from; a failure never
// blocks registration.
func RecordSource(db *sql.DB, userID int64, from, ref, landing string, invited bool, self string) {
	if userID <= 0 {
		return
	}
	source, host := SourceOf(from, ref, invited, self)
	if _, err := globals.ExecDb(db, `INSERT INTO user_source (user_id, source, referrer, landing, created_at) VALUES (?, ?, ?, ?, ?)`,
		userID, source, host, cleanLanding(landing), time.Now().Format(tokenTimeLayout)); err != nil {
		globals.Warn(fmt.Sprintf("[source] cannot record the source of user %d: %s", userID, err.Error()))
	}
}
