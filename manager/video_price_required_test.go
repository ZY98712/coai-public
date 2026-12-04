package manager

import (
	"chat/auth"
	"chat/channel"
	"chat/connection"
	"chat/globals"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

// 19.71 (the owner's choice): a video is always paid for. A video model
// without a per-second price (set free, or per token) is refused instead of
// running with no hold and no balance check.
func TestVideoNeedsPerSecondPrice(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	viper.Set("channel", []map[string]interface{}{{
		"id": 1, "name": "x", "type": "openai", "priority": 0, "weight": 1,
		"models": []string{"grok-imagine-video", "free-video"}, "retry": 1, "secret": "k", "endpoint": "http://127.0.0.1:9", "state": true, "group": []string{},
	}})
	viper.Set("charge", []map[string]interface{}{
		{"id": 1, "type": globals.TimesBilling, "models": []string{"grok-imagine-video"}, "input": 0, "output": 3.816},
		{"id": 2, "type": globals.NonBilling, "models": []string{"free-video"}, "input": 0, "output": 0},
	})
	t.Cleanup(func() { viper.Set("channel", nil); viper.Set("charge", nil) })
	channel.InitManager()

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "video.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	connection.CreateUserTable(db)
	connection.CreateQuotaTable(db)
	auth.CreateQuotaHoldTable(db)
	if _, err := db.Exec(`INSERT INTO auth (id, username, password, email, is_admin, bind_id, token) VALUES (2, 'u', 'h', 'u@example.com', 0, 2, 't')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO quota (user_id, quota, used) VALUES (2, 100, 0)`); err != nil {
		t.Fatal(err)
	}
	user := &auth.User{ID: 2, Username: "u"}

	r, err := auth.ReserveVideoQuota(db, user, 0, "grok-imagine-video", 6, "", false)
	if err != nil || r == nil || r.Amount() <= 0 {
		t.Fatalf("a priced video must be held: %v %v", r, err)
	}
	r.Release(db)

	if r, err := auth.ReserveVideoQuota(db, user, 0, "free-video", 6, "", false); err == nil || r != nil || !strings.Contains(err.Error(), "按秒计费") {
		t.Fatalf("a video without a per-second price must be refused: %v %v", r, err)
	}
}
