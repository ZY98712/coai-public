package risk

import (
	"chat/monitor"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"
)

func resetSystem() {
	systemMu.Lock()
	systemLast = map[string]time.Time{}
	systemMu.Unlock()
	notifyMu.Lock()
	notifyRejected = map[string][]time.Time{}
	notifyMu.Unlock()
}

func TestSystemAlertOncePerSubject(t *testing.T) {
	db := testDB(t)
	resetSystem()
	SystemAlert(db, KindUpstream, "claude", "a")
	SystemAlert(db, KindUpstream, "claude", "again")
	SystemAlert(db, KindUpstream, "openai", "b")
	if n := alertCount(t, db, KindUpstream, 0); n != 2 {
		t.Fatalf("got %d alerts", n)
	}
	list, _, err := ListAlerts(db, 0, 10, false)
	if err != nil || len(list) != 2 || list[0].Username != "" || list[0].KindName != "上游渠道连续出错" {
		t.Fatalf("list: %+v %v", list, err)
	}
}

func TestNotifyRejectedAtThird(t *testing.T) {
	db := testDB(t)
	resetSystem()
	NotifyRejected(db, "支付宝", "signature does not match")
	NotifyRejected(db, "支付宝", "signature does not match")
	NotifyRejected(db, "虎皮椒", "x")
	if n := alertCount(t, db, KindPayNotify, 0); n != 0 {
		t.Fatalf("early alert: %d", n)
	}
	NotifyRejected(db, "支付宝", "signature does not match")
	if n := alertCount(t, db, KindPayNotify, 0); n != 1 {
		t.Fatalf("got %d", n)
	}
}

func TestFailedOrders(t *testing.T) {
	db := testDB(t)
	resetSystem()
	if _, err := db.Exec(`ALTER TABLE payment_order ADD COLUMN created_at TEXT`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE payment_order ADD COLUMN refund_note TEXT`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		_, _ = db.Exec(`INSERT INTO payment_order (order_id, user_id, state, created_at, refund_note) VALUES (?, 7, 'failed', ?, 'gateway down')`, i, ago(time.Minute))
	}
	_, _ = db.Exec(`INSERT INTO payment_order (order_id, user_id, state, created_at) VALUES ('old', 7, 'failed', ?)`, ago(time.Hour))
	checkFailedOrders(db, time.Now())
	if n := alertCount(t, db, KindPayDown, 0); n != 0 {
		t.Fatalf("early alert: %d", n)
	}
	_, _ = db.Exec(`INSERT INTO payment_order (order_id, user_id, state, created_at, refund_note) VALUES ('3', 8, 'failed', ?, 'gateway down')`, ago(time.Minute))
	checkFailedOrders(db, time.Now())
	if n := alertCount(t, db, KindPayDown, 0); n != 1 {
		t.Fatalf("got %d", n)
	}
}

func TestUpstreamAlerts(t *testing.T) {
	db := testDB(t)
	resetSystem()
	monitor.RecordChannel("anthropic", errors.New("Your credit balance is too low to access the Anthropic API"))
	for i := 0; i < 10; i++ {
		monitor.RecordChannel("relay", errors.New("502 bad gateway"))
	}
	checkUpstream(db)
	if alertCount(t, db, KindUpstreamQuota, 0) != 1 || alertCount(t, db, KindUpstream, 0) != 1 {
		t.Fatal("missing upstream alerts")
	}
}

func TestDiskSpace(t *testing.T) {
	free, total, ok := diskSpace(".")
	if !ok || total == 0 || free > total {
		t.Fatalf("free %d total %d ok %v", free, total, ok)
	}
}

func TestBackupStatus(t *testing.T) {
	db := testDB(t)
	resetSystem()
	dir := t.TempDir()
	old := backupStatusFile
	backupStatusFile = dir + "/backup-status"
	t.Cleanup(func() { backupStatusFile = old })
	now := time.Now()
	write := func(s string) {
		if err := os.WriteFile(backupStatusFile, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	checkBackup(db, now) // no file: backups not set up
	write(fmt.Sprintf("ok %d this server and COS\n", now.Add(-2*time.Hour).Unix()))
	checkBackup(db, now)
	if n := alertCount(t, db, KindBackup, 0); n != 0 {
		t.Fatalf("alert for a good backup: %d", n)
	}
	write(fmt.Sprintf("fail %d COS upload failed\n", now.Unix()))
	checkBackup(db, now)
	write(fmt.Sprintf("ok %d this server\n", now.Add(-40*time.Hour).Unix()))
	checkBackup(db, now)
	if n := alertCount(t, db, KindBackup, 0); n != 2 {
		t.Fatalf("got %d alerts", n)
	}
}
