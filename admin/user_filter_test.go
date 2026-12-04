package admin

import (
	"chat/globals"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

// The admin user list applies the filter dialog (19.71: it was ignored).
func TestUserListFilter(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "u.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, stmt := range []string{
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, email TEXT, is_admin BOOLEAN DEFAULT FALSE, is_banned BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE test_account (user_id INTEGER PRIMARY KEY, created_at TEXT)`,
		`CREATE TABLE quota (user_id INT, quota REAL, used REAL)`,
		`CREATE TABLE subscription (user_id INT, expired_at TEXT, total_month INT, enterprise BOOLEAN, level INT)`,
		`INSERT INTO auth (id, username, is_admin, is_banned) VALUES (1, 'root', TRUE, FALSE), (2, 'bad', FALSE, TRUE), (3, 'rich', FALSE, FALSE)`,
		`INSERT INTO quota VALUES (1, 5, 0), (2, 1, 9), (3, 500, 1)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(f UserFilter) []int64 {
		form := getUsersForm(db, 0, "", f)
		if !form.Status {
			t.Fatalf("%+v: %s", f, form.Message)
		}
		var out []int64
		for _, u := range form.Data {
			out = append(out, u.(UserData).Id)
		}
		return out
	}
	same := func(a []int64, b ...int64) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}
	if got := ids(UserFilter{Ban: "yes"}); !same(got, 2) {
		t.Fatalf("banned: %v", got)
	}
	if got := ids(UserFilter{Admin: "no", Ban: "no"}); !same(got, 3) {
		t.Fatalf("not admin, not banned: %v", got)
	}
	if got := ids(UserFilter{Sort: "quota-desc"}); !same(got, 3, 1, 2) {
		t.Fatalf("by balance: %v", got)
	}
	if got := ids(UserFilter{Sort: "used-quota-desc"}); !same(got, 2, 3, 1) {
		t.Fatalf("by used: %v", got)
	}
	if got := ids(UserFilter{Sort: "1; DROP TABLE auth"}); !same(got, 1, 2, 3) {
		t.Fatalf("unknown values are ignored: %v", got)
	}
}
