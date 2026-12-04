package notice

import (
	"chat/auth"
	"chat/globals"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

type sentMail struct{ to, subject, html, text string }

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	viper.Set("secret", "test-secret")
	viper.Set("payment.notifybase", "https://chat.example.org")
	viper.Set("serve_static", true)
	t.Cleanup(func() { viper.Set("payment.notifybase", ""); viper.Set("serve_static", false) })
	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "n.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, stmt := range []string{
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT, email TEXT, is_banned BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE quota (user_id INTEGER PRIMARY KEY, quota REAL, used REAL DEFAULT 0)`,
		`CREATE TABLE payment_order (id INTEGER PRIMARY KEY AUTOINCREMENT, user_id INT, state TEXT)`,
		`CREATE TABLE user_plan (user_id INTEGER PRIMARY KEY, plan_id TEXT, plan_name TEXT, points REAL, used_start REAL, expires_at TEXT, settled BOOLEAN DEFAULT FALSE)`,
		// 1 paid, 2 never paid, 3 paid with a placeholder address
		`INSERT INTO auth (id, username, email) VALUES (1, 'alice', 'alice@qq.com'), (2, 'bob', 'bob@qq.com'), (3, 'carol', 'carol@example.com')`,
		`INSERT INTO quota (user_id, quota, used) VALUES (1, 50, 100), (2, 50, 0), (3, 50, 0)`,
		`INSERT INTO payment_order (user_id, state) VALUES (1, 'paid'), (3, 'paid'), (2, 'pending')`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	CreateTable(db)
	return db
}

func collect(list *[]sentMail) mailer {
	return func(to, subject, h, text string) error {
		*list = append(*list, sentMail{to, subject, h, text})
		return nil
	}
}

var noon = time.Date(2026, 11, 20, 4, 0, 0, 0, time.UTC) // 12:00 in Beijing

func TestLowBalanceOnceUntilTopUp(t *testing.T) {
	db := testDB(t)
	var sent []sentMail
	send := collect(&sent)

	round(db, noon, send) // first sight: armed, nothing sent
	if len(sent) != 0 {
		t.Fatalf("sent on first sight: %v", sent)
	}
	_, _ = db.Exec(`UPDATE quota SET quota = 3.5 WHERE user_id IN (1, 2, 3)`)
	round(db, noon, send)
	if len(sent) != 1 || sent[0].to != "alice@qq.com" || !strings.Contains(sent[0].subject, "3.50") {
		t.Fatalf("got %+v", sent)
	}
	if !strings.Contains(sent[0].text, "https://chat.example.org/api/notice/unsubscribe?") || !strings.Contains(sent[0].text, "https://chat.example.org/wallet") {
		t.Fatalf("links: %s", sent[0].text)
	}
	round(db, noon, send) // not again
	_, _ = db.Exec(`UPDATE quota SET quota = 1 WHERE user_id = 1`)
	round(db, noon, send)
	if len(sent) != 1 {
		t.Fatalf("sent again before a top-up: %d", len(sent))
	}
	// top up, then down again: one more
	_, _ = db.Exec(`UPDATE quota SET quota = 100 WHERE user_id = 1`)
	round(db, noon, send)
	_, _ = db.Exec(`UPDATE quota SET quota = 9.99 WHERE user_id = 1`)
	round(db, noon, send)
	if len(sent) != 2 {
		t.Fatalf("after top-up: %d", len(sent))
	}
}

func TestLowBalanceWaitsForDaytimeAndRespectsOff(t *testing.T) {
	db := testDB(t)
	var sent []sentMail
	send := collect(&sent)
	round(db, noon, send)
	_, _ = db.Exec(`UPDATE quota SET quota = 2 WHERE user_id = 1`)
	night := time.Date(2026, 11, 20, 16, 0, 0, 0, time.UTC) // 0:00 in Beijing
	round(db, night, send)
	if len(sent) != 0 {
		t.Fatal("sent at night")
	}
	if err := SaveSettings(db, 1, Settings{Low: false, Expiry: true}); err != nil {
		t.Fatal(err)
	}
	round(db, noon, send)
	if len(sent) != 0 {
		t.Fatal("sent while turned off")
	}
	if s := GetSettings(db, 1); s.Low || !s.Expiry {
		t.Fatalf("settings: %+v", s)
	}
}

func TestExpiryReminder(t *testing.T) {
	db := testDB(t)
	var sent []sentMail
	send := collect(&sent)
	ends := noon.Add(50 * time.Hour).In(time.Local).Format("2006-01-02 15:04:05")
	later := noon.Add(5 * 24 * time.Hour).In(time.Local).Format("2006-01-02 15:04:05")
	_, _ = db.Exec(`INSERT INTO user_plan (user_id, plan_id, plan_name, points, used_start, expires_at) VALUES (1, 'pro', '进阶月卡', 300, 80, ?), (3, 'pro', '进阶月卡', 300, 0, ?)`, ends, ends)
	round(db, noon, send)
	if len(sent) != 1 || sent[0].to != "alice@qq.com" || !strings.Contains(sent[0].text, "280.00 点没用完") {
		t.Fatalf("got %+v", sent)
	}
	round(db, noon, send)
	if len(sent) != 1 {
		t.Fatal("sent twice for the same end")
	}
	// extended past the window: nothing; when it comes close again: one more
	_, _ = db.Exec(`UPDATE user_plan SET expires_at = ? WHERE user_id = 1`, later)
	round(db, noon, send)
	if len(sent) != 1 {
		t.Fatal("sent for a far end")
	}
	round(db, noon.Add(3*24*time.Hour), send)
	if len(sent) != 2 {
		t.Fatalf("extended card: %d", len(sent))
	}
}

func TestUnsubscribeSignature(t *testing.T) {
	db := testDB(t)
	s := sign(1, KindLow)
	if !validSign(1, KindLow, s) || validSign(2, KindLow, s) || validSign(1, KindExpiry, s) {
		t.Fatal("signature checks")
	}
	if err := setOff(db, 1, KindExpiry); err != nil {
		t.Fatal(err)
	}
	if st := GetSettings(db, 1); !st.Low || st.Expiry {
		t.Fatalf("settings %+v", st)
	}
}

// Points held by a running answer still count (19.71: a big answer holding
// most of the balance set off a false reminder).
func TestLowBalanceCountsHeldPoints(t *testing.T) {
	db := testDB(t)
	var sent []sentMail
	send := collect(&sent)
	round(db, noon, send) // armed at the starting balance
	_, _ = db.Exec(`UPDATE quota SET quota = 4 WHERE user_id = 1`)
	held := auth.RestoreReservation(1, 0, 26) // an answer holds 26 points
	round(db, noon, send)
	if len(sent) != 0 {
		t.Fatalf("4 points free + 26 held is not low: %+v", sent)
	}
	held.Release(db)
}
