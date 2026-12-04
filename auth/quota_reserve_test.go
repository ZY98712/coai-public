package auth

import (
	"chat/globals"
	"database/sql"
	"math"
	"path/filepath"
	"sync"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func newQuotaTestDB(t *testing.T, balance float64) (*sql.DB, *User) {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true // the SQL dialect (no FOR UPDATE)
	t.Cleanup(func() { globals.SqliteEngine = old })
	path := filepath.Join(t.TempDir(), "quota.db")
	db, err := sql.Open("sqlite3", "file:"+path+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	for _, stmt := range []string{
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT UNIQUE)`,
		`CREATE TABLE quota (id INTEGER PRIMARY KEY, user_id INTEGER UNIQUE, quota DECIMAL(24, 6), used DECIMAL(24, 6))`,
		`INSERT INTO auth (id, username) VALUES (1, 'alice')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO quota (user_id, quota, used) VALUES (1, ?, 0)`, balance); err != nil {
		t.Fatal(err)
	}
	user := &User{Username: "alice"}
	user.GetID(db) // resolve once, as the auth middleware does per request
	return db, user
}

func readQuota(t *testing.T, db *sql.DB) (quota, used float64) {
	t.Helper()
	if err := db.QueryRow(`SELECT quota, used FROM quota WHERE user_id = 1`).Scan(&quota, &used); err != nil {
		t.Fatal(err)
	}
	return
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-4 }

func TestReserveQuotaNeverOverdraws(t *testing.T) {
	db, user := newQuotaTestDB(t, 10)

	var mu sync.Mutex
	var held []*QuotaReservation
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := user.ReserveQuota(db, 1)
			if err == nil && r != nil {
				mu.Lock()
				held = append(held, r)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	if len(held) != 10 {
		t.Fatalf("expected exactly 10 reservations from a balance of 10, got %d", len(held))
	}
	if q, _ := readQuota(t, db); !near(q, 0) {
		t.Fatalf("balance should be fully held, got %v", q)
	}

	// Each request really cost 0.4: the rest is returned.
	for _, r := range held {
		if !r.Settle(db, 0.4) {
			t.Fatal("settle failed")
		}
	}
	q, used := readQuota(t, db)
	if !near(q, 6) || !near(used, 4) {
		t.Fatalf("after settlement want quota 6 / used 4, got %v / %v", q, used)
	}
}

func TestReserveQuotaInsufficient(t *testing.T) {
	db, user := newQuotaTestDB(t, 1)
	if r, err := user.ReserveQuota(db, 1.5); err == nil || r != nil {
		t.Fatal("reserving more than the balance must fail")
	}
	if q, _ := readQuota(t, db); !near(q, 1) {
		t.Fatalf("failed reservation must not change the balance, got %v", q)
	}
}

func TestReleaseAndSettleHappenOnce(t *testing.T) {
	db, user := newQuotaTestDB(t, 10)

	r, err := user.ReserveQuota(db, 3)
	if err != nil {
		t.Fatal(err)
	}
	if q, _ := readQuota(t, db); !near(q, 7) {
		t.Fatalf("want 7 after reserving 3, got %v", q)
	}

	r.Release(db)
	r.Release(db)        // second release must not refund again
	if r.Settle(db, 2) { // settle after release must do nothing
		t.Fatal("settle after release should be ignored")
	}
	q, used := readQuota(t, db)
	if !near(q, 10) || !near(used, 0) {
		t.Fatalf("want 10 / 0 after release, got %v / %v", q, used)
	}

	// Settle first, then the deferred Release is a no-op.
	r, _ = user.ReserveQuota(db, 3)
	r.Settle(db, 1)
	r.Release(db)
	q, used = readQuota(t, db)
	if !near(q, 9) || !near(used, 1) {
		t.Fatalf("want 9 / 1 after settle, got %v / %v", q, used)
	}
}

func TestSettleChargesMoreThanReserved(t *testing.T) {
	db, user := newQuotaTestDB(t, 10)
	r, _ := user.ReserveQuota(db, 2)
	r.Settle(db, 5) // the real cost was higher than the estimate
	q, used := readQuota(t, db)
	if !near(q, 5) || !near(used, 5) {
		t.Fatalf("want 5 / 5, got %v / %v", q, used)
	}
}

// 19.70 (the owner's choice): a balance never goes below 0. A cost higher
// than the balance plus the hold takes what is there; Charged says how much.
func TestSettleNeverBelowZero(t *testing.T) {
	db, user := newQuotaTestDB(t, 3)
	r, err := user.ReserveQuota(db, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Settle(db, 10) {
		t.Fatal("settle failed")
	}
	q, used := readQuota(t, db)
	if !near(q, 0) || !near(used, 3) || !near(float64(r.Charged()), 3) {
		t.Fatalf("want 0 / 3 (charged 3), got %v / %v (charged %v)", q, used, r.Charged())
	}

	// already at 0 (an old negative balance stays where it is): nothing more
	db2, user2 := newQuotaTestDB(t, 0)
	if got := user2.UseQuotaUpTo(db2, 4); got != 0 {
		t.Fatalf("charged %v from an empty balance", got)
	}
	db3, user3 := newQuotaTestDB(t, 2.5)
	if got := user3.UseQuotaUpTo(db3, 4); !near(float64(got), 2.5) {
		t.Fatalf("charged %v, want 2.5", got)
	}
	if q, used := readQuota(t, db3); !near(q, 0) || !near(used, 2.5) {
		t.Fatalf("after: %v / %v", q, used)
	}
}

func TestNilReservationIsSafe(t *testing.T) {
	db, user := newQuotaTestDB(t, 10)
	r, err := user.ReserveQuota(db, 0)
	if err != nil || r != nil {
		t.Fatal("reserving 0 should hold nothing")
	}
	r.Release(db)
	if r.Settle(db, 1) {
		t.Fatal("nil reservation cannot settle")
	}
	if r.Amount() != 0 {
		t.Fatal("nil reservation amount should be 0")
	}
	if q, _ := readQuota(t, db); !near(q, 10) {
		t.Fatalf("balance changed: %v", q)
	}
}

func TestPayedQuotaConcurrentPurchases(t *testing.T) {
	db, user := newQuotaTestDB(t, 10)

	var wg sync.WaitGroup
	results := make(chan bool, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- user.PayedQuota(db, 6)
		}()
	}
	wg.Wait()
	close(results)

	ok := 0
	for r := range results {
		if r {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("only one purchase of 6 fits in a balance of 10, got %d", ok)
	}
	q, used := readQuota(t, db)
	if !near(q, 4) || !near(used, 6) {
		t.Fatalf("want 4 / 6, got %v / %v", q, used)
	}
}

func TestFrozenQuotaFollowsHolds(t *testing.T) {
	db, user := newQuotaTestDB(t, 100)
	if FrozenQuota(1) != 0 {
		t.Fatal("nothing held yet")
	}
	a, err := user.ReserveQuota(db, 30)
	if err != nil {
		t.Fatal(err)
	}
	b, err := user.ReserveQuota(db, 20)
	if err != nil {
		t.Fatal(err)
	}
	if !near(float64(FrozenQuota(1)), 50) {
		t.Fatalf("two holds: %v", FrozenQuota(1))
	}
	if q, _ := readQuota(t, db); !near(q, 50) {
		t.Fatalf("balance shows the holds taken out: %v", q)
	}
	a.Settle(db, 2.5)
	a.Release(db) // only the first finish counts
	if !near(float64(FrozenQuota(1)), 20) {
		t.Fatalf("settled hold is no longer frozen: %v", FrozenQuota(1))
	}
	b.Release(db)
	if FrozenQuota(1) != 0 {
		t.Fatalf("all holds finished: %v", FrozenQuota(1))
	}
	if q, used := readQuota(t, db); !near(q, 97.5) || !near(used, 2.5) {
		t.Fatalf("only the actual cost is charged: %v %v", q, used)
	}
	r := RestoreReservation(1, 0, 7)
	if !near(float64(FrozenQuota(1)), 7) {
		t.Fatal("a restored hold counts as frozen")
	}
	r.Release(db)
	if FrozenQuota(1) != 0 {
		t.Fatal("restored hold released")
	}
}
