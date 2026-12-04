package manager

import (
	"chat/auth"
	"chat/channel"
	"chat/connection"
	"chat/globals"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

// A reply may not cost more than the balance: below BalanceCapTokens worth
// of output, the reply is limited to what the balance pays for.
func TestReplyLimitedByBalance(t *testing.T) {
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })
	viper.Set("channel", []map[string]interface{}{{
		"id": 1, "name": "c", "type": "claude", "priority": 0, "weight": 1,
		"models": []string{"claude-sonnet-5-5"}, "retry": 1, "secret": "k", "endpoint": "http://127.0.0.1:9", "state": true, "group": []string{},
	}})
	// 1.272 points per 1,000 output tokens
	viper.Set("charge", []map[string]interface{}{{
		"id": 1, "type": globals.TokenBilling, "models": []string{"claude-sonnet-5-5"}, "input": 0.2544, "output": 1.272,
	}})
	t.Cleanup(func() { viper.Set("channel", nil); viper.Set("charge", nil) })
	channel.InitManager()

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "cap.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	connection.CreateUserTable(db)
	connection.CreateQuotaTable(db)
	connection.CreateSubscriptionTable(db)
	if _, err := db.Exec(`INSERT INTO auth (id, username, password, email, is_admin, bind_id, token) VALUES (2, 'low', 'h', 'l@example.com', 0, 2, 't'), (3, 'rich', 'h', 'r@example.com', 0, 3, 't')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO quota (user_id, quota, used) VALUES (2, 20, 0), (3, 2000, 0)`); err != nil {
		t.Fatal(err)
	}
	msgs := []globals.Message{{Role: globals.User, Content: "写一篇长文"}}

	// 20 points ≈ 15,700 output tokens
	low := auth.AffordableOutputTokens(db, &auth.User{Username: "low"}, "claude-sonnet-5-5", msgs, 0, 0)
	if low < 15000 || low > 16000 {
		t.Fatalf("20 points pay for about 15,700 tokens, got %d", low)
	}
	if rich := auth.AffordableOutputTokens(db, &auth.User{Username: "rich"}, "claude-sonnet-5-5", msgs, 0, 0); rich != 0 {
		t.Fatalf("a well-funded account is not limited, got %d", rich)
	}
	// what this request already holds counts as available
	if held := auth.AffordableOutputTokens(db, &auth.User{Username: "low"}, "claude-sonnet-5-5", msgs, 5, 0); held <= low {
		t.Fatalf("the hold counts: %d vs %d", held, low)
	}
}
