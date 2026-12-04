package auth

import (
	"chat/globals"
	"database/sql"
	"strings"
)

// NormalizeEmail is the mailbox an address delivers to, for telling whether
// two addresses belong to the same person: case does not matter, "+tag" is
// dropped (name+1@x.com reaches name@x.com at most providers), and for
// Gmail the dots in the name too (a.b.c@gmail.com is abc@gmail.com).
// Used to stop one person registering again and again for the sign-up
// bonus, or inviting themselves for the rebate.
func NormalizeEmail(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return email
	}
	local, domain := email[:at], email[at+1:]
	if plus := strings.Index(local, "+"); plus > 0 {
		local = local[:plus]
	}
	if domain == "googlemail.com" {
		domain = "gmail.com"
	}
	if domain == "gmail.com" {
		local = strings.ReplaceAll(local, ".", "")
	}
	return local + "@" + domain
}

// escapeLike escapes a LIKE pattern with "!" (a backslash is read
// differently by MySQL and SQLite).
func escapeLike(s string) string {
	return strings.NewReplacer(`!`, `!!`, `%`, `!%`, `_`, `!_`).Replace(s)
}

// IsEmailTaken tells whether an account already uses this mailbox, written
// the same way or another way (see NormalizeEmail).
func IsEmailTaken(db *sql.DB, email string) bool {
	if IsEmailExist(db, email) {
		return true
	}
	norm := NormalizeEmail(email)
	at := strings.LastIndex(norm, "@")
	if at <= 0 {
		return false
	}
	local, domain := norm[:at], norm[at+1:]
	var rows *sql.Rows
	var err error
	if domain == "gmail.com" {
		rows, err = globals.QueryDb(db, `SELECT email FROM auth WHERE email LIKE '%@gmail.com' OR email LIKE '%@googlemail.com'`)
	} else {
		rows, err = globals.QueryDb(db, `SELECT email FROM auth WHERE email = ? OR email LIKE ? ESCAPE '!'`,
			norm, escapeLike(local)+"+%@"+escapeLike(domain))
	}
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var other sql.NullString
		if rows.Scan(&other) == nil && other.Valid && NormalizeEmail(other.String) == norm {
			return true
		}
	}
	return false
}

// sameMailbox tells whether two accounts registered with the same mailbox.
func sameMailbox(db *sql.DB, a, b int64) bool {
	var ea, eb sql.NullString
	if globals.QueryRowDb(db, `SELECT email FROM auth WHERE id = ?`, a).Scan(&ea) != nil ||
		globals.QueryRowDb(db, `SELECT email FROM auth WHERE id = ?`, b).Scan(&eb) != nil {
		return false
	}
	return ea.String != "" && NormalizeEmail(ea.String) == NormalizeEmail(eb.String)
}
