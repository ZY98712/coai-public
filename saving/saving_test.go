package saving

import (
	"chat/connection"
	"chat/globals"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestSettingsDefaultAndSave(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	connection.CreateUserSavingTable(db)
	if !LongCache(db, 5) {
		t.Fatal("long cache is on by default")
	}
	if err := Save(db, 5, Settings{LongCache: false}); err != nil {
		t.Fatal(err)
	}
	if LongCache(db, 5) || !LongCache(db, 6) {
		t.Fatal("saved per user")
	}
	if err := Save(db, 5, Settings{LongCache: true}); err != nil || !LongCache(db, 5) {
		t.Fatal("turned back on")
	}
}
