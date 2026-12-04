package gift

import (
	"chat/globals"
	"database/sql"
	"path/filepath"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestRecord(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "gift.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	CreateTable(db)

	Record(db, 7, Signup, 10)
	Record(db, 7, Signup, 0)  // nothing given: no row
	Record(nil, 7, Signup, 5) // no database: no panic
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := RecordTx(tx, 8, Commission, 2.5); err != nil {
		t.Fatal(err)
	}
	if err := RecordTx(tx, 8, Commission, -1); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var n int
	var sum float64
	if err := db.QueryRow(`SELECT COUNT(*), SUM(points) FROM quota_gift`).Scan(&n, &sum); err != nil || n != 2 || sum != 12.5 {
		t.Fatalf("rows %d, points %v, %v", n, sum, err)
	}
	var created string
	_ = db.QueryRow(`SELECT created_at FROM quota_gift WHERE user_id = 8`).Scan(&created)
	if len(created) != len(timeLayout) {
		t.Fatalf("created_at %q", created)
	}
}
