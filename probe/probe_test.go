package probe

import (
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/risk"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

func TestLineCheck(t *testing.T) {
	var fail atomic.Bool
	var seen atomic.Value
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen.Store(string(body))
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `{"error":{"message":"service unavailable","type":"server_error"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"pong\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":8,\"completion_tokens\":1,\"total_tokens\":9}}\n\ndata: [DONE]\n\n")
	}))
	defer upstream.Close()

	old := globals.SqliteEngine
	globals.SqliteEngine = true
	defer func() { globals.SqliteEngine = old }()
	viper.Set("channel", []map[string]interface{}{{
		"id": 1, "name": "openai-main", "type": "openai", "priority": 0, "weight": 1,
		"models": []string{"gpt-6.2-sol", "gpt-6-luna", "gpt-image-2", "gpt-realtime-2.1"}, "retry": 1, "secret": "sk-x",
		"endpoint": upstream.URL, "state": true, "group": []string{},
	}})
	viper.Set("charge", []map[string]interface{}{
		{"id": 1, "type": globals.TokenBilling, "models": []string{"gpt-6.2-sol"}, "input": 5, "output": 20},
		{"id": 2, "type": globals.TokenBilling, "models": []string{"gpt-6-luna"}, "input": 0.5, "output": 2},
	})
	defer func() { viper.Set("channel", nil); viper.Set("charge", nil) }()
	channel.InitManager()

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "p.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	auth.CreateLossTable(db)
	risk.CreateTables(db)

	if c := Current(); c.Enabled || c.Interval != 30 {
		t.Fatalf("off by default, every 30 minutes: %+v", c)
	}
	results := RunOnce(db)
	if len(results) != 1 || !results[0].Ok || results[0].Model != "gpt-6-luna" {
		t.Fatalf("the cheapest chat model is checked: %+v", results)
	}
	if body, _ := seen.Load().(string); !strings.Contains(body, `"gpt-6-luna"`) || !strings.Contains(body, "ping") {
		t.Fatalf("request: %s", body)
	}
	var kind string
	var points float64
	if err := db.QueryRow(`SELECT kind, points FROM usage_loss`).Scan(&kind, &points); err != nil || kind != "probe" || points <= 0 {
		t.Fatalf("the cost is the site's loss of kind probe: %v %s %v", err, kind, points)
	}
	if Cost(db) <= 0 {
		t.Fatal("cost of the last 24 hours")
	}

	fail.Store(true)
	results = RunOnce(db)
	if results[0].Ok || results[0].Fails != 1 || results[0].Error == "" {
		t.Fatalf("a failed check: %+v", results)
	}
	var alerts int
	_ = db.QueryRow(`SELECT COUNT(*) FROM risk_alert`).Scan(&alerts)
	if alerts != 0 {
		t.Fatal("one failure is not alerted")
	}
	results = RunOnce(db)
	_ = db.QueryRow(`SELECT COUNT(*) FROM risk_alert WHERE kind = 'upstream'`).Scan(&alerts)
	if results[0].Fails != 2 || alerts != 1 {
		t.Fatalf("two in a row raise an alert: %+v, %d alerts", results, alerts)
	}
	if strings.Contains(results[0].Error, upstream.URL) || strings.Contains(results[0].Error, "sk-x") {
		t.Fatalf("no channel address or key in the result: %s", results[0].Error)
	}
	fail.Store(false)
	if results = RunOnce(db); !results[0].Ok || results[0].Fails != 0 {
		t.Fatalf("recovered: %+v", results)
	}
	if err := Save(Config{Enabled: true, Interval: 2}); err == nil {
		t.Fatal("at least 5 minutes")
	}
}
