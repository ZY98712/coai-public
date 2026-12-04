package auth

import (
	"chat/globals"
	"testing"
	"time"
)

func TestHoldsAreRecordedAndGivenBackAfterARestart(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	db, user := newQuotaTestDB(t, 100)
	holds := func() (n int) {
		_ = db.QueryRow(`SELECT COUNT(*) FROM quota_hold`).Scan(&n)
		return
	}

	// a request that is billed: its row goes with the bill
	r, err := user.ReserveQuota(db, 30)
	if err != nil || holds() != 1 || ActiveHolds() != 1 {
		t.Fatalf("held: %v, %d rows, %d active", err, holds(), ActiveHolds())
	}
	r.Settle(db, 12)
	if q, u := readQuota(t, db); !near(q, 88) || !near(u, 12) || holds() != 0 || ActiveHolds() != 0 {
		t.Fatalf("settled: %v %v, %d rows", q, u, holds())
	}

	// a run cut off: the hold stays in the table, the points are given back
	// at the next start (a hold made just now is left alone)
	cut, _ := user.ReserveQuota(db, 40)
	if q, _ := readQuota(t, db); !near(q, 48) {
		t.Fatal(q)
	}
	RefundLeftoverHolds(db)
	if q, _ := readQuota(t, db); !near(q, 48) || holds() != 1 {
		t.Fatal("a hold younger than a minute is not touched")
	}
	_, _ = db.Exec(`UPDATE quota_hold SET created_at = datetime('now', '-5 minutes')`)
	RefundLeftoverHolds(db)
	if q, _ := readQuota(t, db); !near(q, 88) || holds() != 0 {
		t.Fatalf("given back: %v, %d rows", q, holds())
	}
	// the request was still running somewhere after all: it is billed for
	// what it used, and the hold is not given back a second time
	cut.Settle(db, 5)
	if q, u := readQuota(t, db); !near(q, 83) || !near(u, 17) {
		t.Fatalf("no double refund: %v %v", q, u)
	}
	again, _ := user.ReserveQuota(db, 10)
	_, _ = db.Exec(`UPDATE quota_hold SET created_at = datetime('now', '-5 minutes')`)
	RefundLeftoverHolds(db)
	again.Release(db)
	if q, _ := readQuota(t, db); !near(q, 83) {
		t.Fatalf("a release after the refund gives nothing more: %v", q)
	}

	// video holds live in the video job table, not here
	video := RestoreReservation(1, 0, 7)
	if holds() != 0 || ActiveHolds() != 1 {
		t.Fatal("restored video hold")
	}
	video.Release(db)
	if ActiveHolds() != 0 || !WaitForHolds(time.Millisecond) {
		t.Fatal("no request holds points")
	}
}

// Holds made in the minute before a restart are given back by the second
// pass a little later; holds made by this run are not (19.71).
func TestYoungLeftoverHoldsGivenBackLater(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	oldPass := leftoverSecondPass
	leftoverSecondPass = 50 * time.Millisecond
	t.Cleanup(func() { leftoverSecondPass = oldPass })
	db, user := newQuotaTestDB(t, 100)

	leftover, err := user.ReserveQuota(db, 40) // left by the last run, 30 s old
	if err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`UPDATE quota_hold SET created_at = datetime('now', '-30 seconds')`)
	RefundLeftoverHolds(db)
	if q, _ := readQuota(t, db); !near(q, 60) {
		t.Fatalf("not yet: %v", q)
	}
	mine, err := user.ReserveQuota(db, 10) // a request of this run
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if q, _ := readQuota(t, db); !near(q, 90) {
		t.Fatalf("the last run's hold is given back, this run's is kept: %v", q)
	}
	mine.Settle(db, 4)
	if q, _ := readQuota(t, db); !near(q, 96) {
		t.Fatalf("this run's request settles normally: %v", q)
	}
	leftover.Release(db)
	if q, _ := readQuota(t, db); !near(q, 96) {
		t.Fatalf("no second refund: %v", q)
	}
}
