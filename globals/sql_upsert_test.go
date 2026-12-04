package globals

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

// MySQL upserts work on SQLite too (development and tests).
func TestSqliteUpsert(t *testing.T) {
	old := SqliteEngine
	SqliteEngine = true
	defer func() { SqliteEngine = old }()
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "u.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE conversation (user_id INTEGER, conversation_id INTEGER, conversation_name TEXT, data TEXT, UNIQUE(user_id, conversation_id))`); err != nil {
		t.Fatal(err)
	}
	upsert := `
		INSERT INTO conversation (user_id, conversation_id, conversation_name, data) VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE conversation_name = VALUES(conversation_name), data = VALUES(data)
	`
	for _, name := range []string{"first", "second"} {
		if _, err := ExecDb(db, upsert, 1, 7, name, "[]"); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var n int
	var name string
	_ = db.QueryRow(`SELECT COUNT(*), MAX(conversation_name) FROM conversation`).Scan(&n, &name)
	if n != 1 || name != "second" {
		t.Fatalf("rows %d, name %s", n, name)
	}
	// the multi-line quota form (admin points)
	if _, err := db.Exec(`CREATE TABLE quota (user_id INTEGER PRIMARY KEY, quota REAL, used REAL)`); err != nil {
		t.Fatal(err)
	}
	q := `
		INSERT INTO quota (user_id, quota, used) VALUES (?, ?, ?) 
		ON DUPLICATE KEY UPDATE quota = quota + ?
	`
	_, _ = ExecDb(db, q, 1, 5.0, 0.0, 5.0)
	if _, err := ExecDb(db, q, 1, 5.0, 0.0, 5.0); err != nil {
		t.Fatal(err)
	}
	var quota float64
	_ = db.QueryRow(`SELECT quota FROM quota WHERE user_id = 1`).Scan(&quota)
	if quota != 10 {
		t.Fatalf("quota %v", quota)
	}
}
