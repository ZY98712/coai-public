package connection

import (
	"chat/globals"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestSqliteMigrationAddsRateLimitOnce(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// api_token as created by v7.2 (no rate_limit) and a conversation table
	// that already has task_id, as on every existing install.
	for _, stmt := range []string{
		`CREATE TABLE api_token (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INTEGER, name TEXT)`,
		`CREATE TABLE conversation (id INTEGER PRIMARY KEY, task_id TEXT)`,
		`INSERT INTO api_token (user_id, name) VALUES (1, 'old key')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}

	for i := 0; i < 2; i++ {
		if err := doMigration(db); err != nil {
			t.Fatalf("migration run %d: %v", i+1, err)
		}
	}
	var limit int
	if err := db.QueryRow(`SELECT rate_limit FROM api_token WHERE name = 'old key'`).Scan(&limit); err != nil || limit != 0 {
		t.Fatalf("existing keys must get rate_limit 0: %d %v", limit, err)
	}
	var mode int
	if err := db.QueryRow(`SELECT memory_mode FROM api_token WHERE name = 'old key'`).Scan(&mode); err != nil || mode != 0 {
		t.Fatalf("existing keys must get memory_mode 0 (no memory): %d %v", mode, err)
	}

	CreateMemoryTables(db)
	CreateMemoryTables(db)
	if _, err := db.Exec(`INSERT INTO user_memory (user_id, token_id, content, created_at) VALUES (1, 0, '记住', '2026-11-17 10:00:00')`); err != nil {
		t.Fatal(err)
	}

	CreateUsageLogTable(db)
	CreateUsageLogTable(db)
	if _, err := db.Exec(`INSERT INTO usage_log (user_id, model, created_at) VALUES (1, 'm', '2026-11-16 10:00:00')`); err != nil {
		t.Fatal(err)
	}
}

func TestRateLimitMigrationRunsEvenIfAnOlderStepFails(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "m2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// No conversation table: the older task_id step fails.
	if _, err := db.Exec(`CREATE TABLE api_token (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := doMigration(db); err == nil {
		t.Fatal("the failing older step must still be reported")
	}
	if _, err := db.Exec(`SELECT rate_limit, memory_mode, billing_note, knowledge FROM api_token`); err != nil {
		t.Fatalf("rate_limit, memory_mode and billing_note must be added anyway: %v", err)
	}
}
