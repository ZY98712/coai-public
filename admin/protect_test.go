package admin

import (
	"chat/globals"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestOnlyRootChangesRootOrOtherAdmins(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, is_admin BOOLEAN DEFAULT FALSE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO auth (id, username, is_admin) VALUES (1, 'root', TRUE), (2, 'helper', TRUE), (3, 'alice', FALSE), (4, 'bob', TRUE)`); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		actor string
		id    int64
		want  bool
	}{
		{"root", 1, true}, {"root", 2, true}, {"root", 3, true},
		{"helper", 1, false}, // a second admin cannot take root over
		{"helper", 4, false}, // or change another admin
		{"helper", 2, true},  // their own account is theirs
		{"helper", 3, true},  // ordinary users are managed as before
		{"helper", 99, true}, // no such account: the action reports it
	}
	for _, c := range cases {
		if got := mayManage(db, c.actor, c.id); got != c.want {
			t.Errorf("%s changing #%d: got %v, want %v", c.actor, c.id, got, c.want)
		}
	}
}
