package middleware

import (
	"chat/auth"
	"strings"
	"testing"
)

// An account that never topped up cannot spend points with its keys
// (19.57); counting tokens stays open, and the first top-up opens it.
func TestUnpaidAccountKeysLocked(t *testing.T) {
	f := newFlowServer(t, 0)
	// the rule started before alice registered: only the start marker
	if _, err := f.db.Exec(`CREATE TABLE api_unlock (user_id INTEGER PRIMARY KEY, reason TEXT NOT NULL, created_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Exec(`INSERT INTO api_unlock VALUES (0, 'start', '2026-11-20 00:00:00')`); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{f.key, "sk-main-test-key"} {
		f.key = key
		code, body := f.send("POST", "/v1/messages")
		if code != 403 || !strings.Contains(body, "充值一次后才能使用") || !strings.Contains(body, "permission_error") {
			t.Fatalf("locked account, key %s...: %d %s", key[:8], code, body)
		}
		if code, _ := f.send("POST", "/v1/messages/count_tokens"); code != 200 {
			t.Fatalf("count_tokens refused: %d", code)
		}
	}
	if f.hits["/api/v1/messages"] != 0 {
		t.Fatal("a locked request reached the model")
	}

	auth.UnlockAPI(f.db, 1, "paid")
	if code, body := f.send("POST", "/v1/messages"); code != 200 {
		t.Fatalf("after the top-up: %d %s", code, body)
	}
}

// A suspended account's key is told so (403), not "wrong key" (which would
// also count towards blocking the address).
func TestSuspendedAccountKey(t *testing.T) {
	f := newFlowServer(t, 0)
	if _, err := f.db.Exec(`UPDATE auth SET is_banned = TRUE WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	f.key = "sk-main-test-key"
	code, body := f.send("POST", "/v1/messages")
	if code != 403 || !strings.Contains(body, "暂停使用") {
		t.Fatalf("suspended account key: %d %s", code, body)
	}
	if n := f.cache.Keys(f.cache.Context(), "*").Val(); len(n) > 0 {
		for _, k := range n {
			if strings.Contains(k, "ip") && strings.Contains(k, "black") {
				t.Fatalf("the address was counted as a wrong key: %v", n)
			}
		}
	}
}
