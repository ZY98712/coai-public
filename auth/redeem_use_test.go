package auth

import (
	"sync"
	"testing"
)

func TestRedeemCodeCreditsOnceUnderConcurrency(t *testing.T) {
	db := newTokenTestDB(t)
	for _, stmt := range []string{
		`CREATE TABLE redeem (id INTEGER PRIMARY KEY AUTOINCREMENT, code TEXT UNIQUE, quota REAL, used BOOLEAN DEFAULT FALSE, created_at TEXT DEFAULT CURRENT_TIMESTAMP, updated_at TEXT DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE agent_code (code TEXT PRIMARY KEY, agent_id INTEGER, quota REAL, cost REAL, created_at TEXT)`,
		`INSERT INTO redeem (code, quota) VALUES ('zm-race', 50), ('zm-own', 30)`,
		`INSERT INTO agent_code (code, agent_id, quota, cost, created_at) VALUES ('zm-own', 1, 30, 24, '2026-11-17 00:00:00')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	u := alice(db) // id 1, quota 100

	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := redeemCode(db, &User{Username: "alice"}, "zm-race"); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	var quota float64
	_ = db.QueryRow(`SELECT quota FROM quota WHERE user_id = 1`).Scan(&quota)
	if ok != 1 || quota != 150 {
		t.Fatalf("a code must be credited once: %d successes, quota %v", ok, quota)
	}
	if _, err := redeemCode(db, u, "zm-race"); err == nil {
		t.Fatal("a used code must be refused")
	}
	if _, err := redeemCode(db, u, "zm-own"); err != ErrRedeemOwnCode {
		t.Fatalf("an agent redeeming their own code: %v", err)
	}
	if _, err := redeemCode(db, &User{Username: "bob"}, "zm-own"); err != nil {
		t.Fatalf("someone else redeems the agent's code: %v", err)
	}
	if _, err := redeemCode(db, u, "no-such-code"); err == nil {
		t.Fatal("unknown codes must be refused")
	}
}
