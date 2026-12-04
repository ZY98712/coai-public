package cli

import (
	"chat/globals"
	"database/sql"
	"math"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

func bonusDB(t *testing.T) *sql.DB {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, stmt := range []string{
		`CREATE TABLE quota (id INTEGER PRIMARY KEY, user_id INTEGER UNIQUE, quota DECIMAL(24, 6), used DECIMAL(24, 6))`,
		`INSERT INTO quota (user_id, quota, used) VALUES (1, 100, 5), (2, 0, 0), (3, -4, 9), (4, 12.5, 0)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func quotas(t *testing.T, db *sql.DB) map[int]float64 {
	t.Helper()
	rows, err := db.Query(`SELECT user_id, quota FROM quota`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[int]float64{}
	for rows.Next() {
		var id int
		var q float64
		_ = rows.Scan(&id, &q)
		out[id] = q
	}
	return out
}

func TestBalanceBonus(t *testing.T) {
	db := bonusDB(t)
	now := time.Now()
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

	if err := runBalanceBonus(db, false, false, now); err != nil {
		t.Fatal(err)
	}
	if q := quotas(t, db); !near(q[1], 100) {
		t.Fatalf("preview changed balances: %v", q)
	}

	if err := runBalanceBonus(db, true, false, now); err != nil {
		t.Fatal(err)
	}
	q := quotas(t, db)
	if !near(q[1], 120) || !near(q[2], 0) || !near(q[3], -4) || !near(q[4], 15) {
		t.Fatalf("after bonus: %v", q)
	}

	// A second run changes nothing.
	if err := runBalanceBonus(db, true, false, now); err != nil {
		t.Fatal(err)
	}
	if q2 := quotas(t, db); !near(q2[1], 120) || !near(q2[4], 15) {
		t.Fatalf("applied twice: %v", q2)
	}

	// Undo takes exactly the bonus back, keeping what was spent meanwhile.
	if _, err := db.Exec(`UPDATE quota SET quota = quota - 7 WHERE user_id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := runBalanceBonus(db, false, true, now); err != nil {
		t.Fatal(err)
	}
	if q3 := quotas(t, db); !near(q3[1], 93) || !near(q3[4], 12.5) || !near(q3[3], -4) {
		t.Fatalf("after undo: %v", q3)
	}
	// After an undo it can be applied again.
	if err := runBalanceBonus(db, true, false, now); err != nil {
		t.Fatal(err)
	}
	if q4 := quotas(t, db); !near(q4[1], 93*1.2) {
		t.Fatalf("re-apply: %v", q4)
	}
}
