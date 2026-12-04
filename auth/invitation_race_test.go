package auth

import (
	"chat/connection"
	"sync"
	"testing"
)

func TestInvitationCodeIsUsedOnce(t *testing.T) {
	db := newTokenTestDB(t)
	connection.CreateInvitationTable(db)
	if _, err := db.Exec(`INSERT INTO invitation (code, quota, type, used) VALUES ('GIFT-1', 50, 'gift', FALSE)`); err != nil {
		t.Fatal(err)
	}

	// both accounts send the code at the same moment
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for _, name := range []string{"alice", "bob"} {
		u := &User{Username: name}
		u.GetID(db)
		inv, err := GetInvitation(db, "GIFT-1")
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func(u *User, inv *Invitation) {
			defer wg.Done()
			if inv.UseInvitation(db, *u) == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}(u, inv)
	}
	wg.Wait()

	var total float64
	_ = db.QueryRow(`SELECT SUM(quota) FROM quota`).Scan(&total)
	if won != 1 || total != 250 {
		t.Fatalf("the code gave points %d times (balance total %v)", won, total)
	}
}
