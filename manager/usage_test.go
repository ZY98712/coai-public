package manager

import (
	"chat/auth"
	"chat/connection"
	"chat/globals"
	"database/sql"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	_ "github.com/mattn/go-sqlite3"
)

func newUsageContext(t *testing.T) (*gin.Context, *sql.DB) {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "u.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, stmt := range []string{
		`CREATE TABLE auth (id INTEGER PRIMARY KEY, username TEXT UNIQUE, password TEXT, is_banned BOOLEAN DEFAULT FALSE)`,
		`CREATE TABLE quota (id INTEGER PRIMARY KEY, user_id INTEGER UNIQUE, quota DECIMAL(24, 6), used DECIMAL(24, 6))`,
		`INSERT INTO auth (id, username, password) VALUES (1, 'alice', 'h')`,
		`INSERT INTO quota (user_id, quota, used) VALUES (1, 100, 0)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	connection.CreateApiTokenTable(db)
	connection.CreateUsageLogTable(db)

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("db", db)
	return c, db
}

func TestCollectQuotaRecordsUsage(t *testing.T) {
	c, db := newUsageContext(t)
	c.Set("agent", "api")
	c.Set(auth.TokenContextKey, &auth.TokenContext{Id: 5})

	body := `{"id":"msg_1","type":"message","content":[{"type":"text","text":"Hello"}],"usage":{"input_tokens":10,"cache_read_input_tokens":1000,"cache_creation_input_tokens":200,"cache_creation":{"ephemeral_5m_input_tokens":150,"ephemeral_1h_input_tokens":50},"output_tokens":30}}`
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
	buffer := testBuffer("claude-sonnet-5-5")
	w := httptest.NewRecorder()
	rc, _ := gin.CreateTestContext(w)
	if err := relayMessagesJSON(rc, resp, buffer, false); err != nil {
		t.Fatal(err)
	}

	user := &auth.User{Username: "alice"}
	CollectQuota(c, user, buffer, false, nil, nil)

	var tokenID, in, out, cacheRead, cacheWrite int
	var agent, model, source string
	var quota float64
	var subscription bool
	if err := db.QueryRow(`SELECT token_id, agent, model, input_tokens, output_tokens, cache_read_tokens,
		cache_write_tokens, quota, usage_source, subscription FROM usage_log`).Scan(&tokenID, &agent, &model,
		&in, &out, &cacheRead, &cacheWrite, &quota, &source, &subscription); err != nil {
		t.Fatal(err)
	}
	// input_tokens is the whole prompt, cache reads and writes included (as
	// OpenAI reports prompt_tokens); the cache columns show the breakdown.
	if tokenID != 5 || agent != "api" || model != "claude-sonnet-5-5" || in != 1210 || out != 30 ||
		cacheRead != 1000 || cacheWrite != 200 || math.Abs(quota-wantSonnetQuota) > 1e-4 ||
		source != "upstream" || subscription {
		t.Fatalf("usage row: token %d agent %s model %s in %d out %d cache %d/%d quota %v source %s sub %v",
			tokenID, agent, model, in, out, cacheRead, cacheWrite, quota, source, subscription)
	}

	var balance float64
	if err := db.QueryRow(`SELECT quota FROM quota WHERE user_id = 1`).Scan(&balance); err != nil ||
		math.Abs(balance-(100-wantSonnetQuota)) > 1e-4 {
		t.Fatalf("balance must be charged once: %v %v", balance, err)
	}
}

func TestCollectQuotaSkipsFailedAndRecordsSubscription(t *testing.T) {
	c, db := newUsageContext(t)
	c.Set("agent", "token")
	user := &auth.User{Username: "alice"}

	failed := testBuffer("gpt-4o-mini")
	failed.WriteChunk(&globals.Chunk{Content: "partial"})
	CollectQuota(c, user, failed, false, io.ErrUnexpectedEOF, nil)

	empty := testBuffer("gpt-4o-mini")
	CollectQuota(c, user, empty, false, nil, nil)

	plan := testBuffer("gpt-4o-mini")
	plan.WriteChunk(&globals.Chunk{Content: "hello there"})
	CollectQuota(c, user, plan, true, nil, nil)

	var count int
	var quota float64
	var subscription bool
	var tokenID int
	if err := db.QueryRow(`SELECT COUNT(*), MAX(quota), MAX(subscription), MAX(token_id) FROM usage_log`).Scan(&count, &quota, &subscription, &tokenID); err != nil {
		t.Fatal(err)
	}
	if count != 1 || quota != 0 || !subscription || tokenID != 0 {
		t.Fatalf("only the subscription request is recorded, free: count %d quota %v sub %v token %d", count, quota, subscription, tokenID)
	}
}

// Upstream cost nobody was charged for goes to usage_loss (19.63): an answer
// with no text but upstream output tokens, and a free model used without
// logging in. A failed request or a stop before any output is not a loss.
func TestCollectQuotaRecordsLosses(t *testing.T) {
	c, db := newUsageContext(t)
	auth.CreateLossTable(db)
	user := &auth.User{Username: "alice"}
	in, out := 100, 500

	thinking := testBuffer("gpt-4o-mini")
	thinking.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &in, OutputTokens: &out}})
	CollectQuota(c, user, thinking, false, nil, nil)

	anonymous := testBuffer("gpt-4o-mini")
	anonymous.WriteChunk(&globals.Chunk{Content: "hello there"})
	CollectQuota(c, nil, anonymous, false, nil, nil)

	failed := testBuffer("gpt-4o-mini")
	failed.WriteChunk(&globals.Chunk{Content: "partial"})
	CollectQuota(c, user, failed, false, io.ErrUnexpectedEOF, nil)

	CollectQuota(c, user, testBuffer("gpt-4o-mini"), false, nil, nil) // stopped before anything

	rows, err := db.Query(`SELECT kind, user_id, output_tokens, points FROM usage_loss ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var kind string
		var uid, outTokens int
		var points float64
		if err := rows.Scan(&kind, &uid, &outTokens, &points); err != nil {
			t.Fatal(err)
		}
		got = append(got, kind)
		if kind == auth.LossEmpty && (uid != 1 || outTokens != 500 || math.Abs(points-1.1) > 1e-6) {
			t.Fatalf("empty answer: user %d, %d output tokens, %v points", uid, outTokens, points)
		}
		if kind == auth.LossAnonymous && (uid != 0 || points <= 0) {
			t.Fatalf("anonymous: user %d, %v points", uid, points)
		}
	}
	if strings.Join(got, ",") != "empty,anonymous" {
		t.Fatalf("losses: %v", got)
	}
}

// Thinking that used up the reply's length and wrote nothing is charged
// like official billing; a refusal or an answer that ended without text
// stays free and is a loss (19.72, owner's choice).
func TestThinkingThatUsedUpTheLengthIsCharged(t *testing.T) {
	c, db := newUsageContext(t)
	auth.CreateLossTable(db)
	user := &auth.User{Username: "alice"}
	in, out := 100, 500
	balance := func() float64 {
		var q float64
		_ = db.QueryRow(`SELECT quota FROM quota WHERE user_id = 1`).Scan(&q)
		return q
	}

	cut := testBuffer("gpt-4o-mini")
	cut.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &in, OutputTokens: &out}, Finish: "length"})
	if !thinkingUsedUpLength(cut) {
		t.Fatal("an empty answer stopped at the length is thinking that used it up")
	}
	CollectQuota(c, user, cut, false, nil, nil)
	if got := balance(); math.Abs(got-(100-1.1)) > 1e-4 {
		t.Fatalf("charged the thinking (1.1 points): balance %v", got)
	}

	for _, reason := range []string{"stop", ""} {
		b := testBuffer("gpt-4o-mini")
		b.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &in, OutputTokens: &out}, Finish: reason})
		CollectQuota(c, user, b, false, nil, nil)
	}
	if got := balance(); math.Abs(got-(100-1.1)) > 1e-4 {
		t.Fatalf("answers that ended without text stay free: balance %v", got)
	}
	// 19.98: a refusal the provider billed (output tokens) is the user's,
	// as the user agreement says
	refused := testBuffer("gpt-4o-mini")
	refused.WriteChunk(&globals.Chunk{Usage: &globals.TokenUsage{InputTokens: &in, OutputTokens: &out}, Finish: "content_filter"})
	CollectQuota(c, user, refused, false, nil, nil)
	if got := balance(); math.Abs(got-(100-2.2)) > 1e-4 {
		t.Fatalf("a billed refusal is charged (1.1 points): balance %v", got)
	}
	var losses, charged int
	_ = db.QueryRow(`SELECT COUNT(*) FROM usage_loss WHERE kind = 'empty'`).Scan(&losses)
	_ = db.QueryRow(`SELECT COUNT(*) FROM usage_log WHERE quota > 0`).Scan(&charged)
	if losses != 2 || charged != 2 {
		t.Fatalf("losses %d (want 2), charged rows %d (want 2)", losses, charged)
	}
}

func TestLowerEffortForBalance(t *testing.T) {
	cases := []struct {
		model  string
		cap    int
		chosen string
		want   bool
	}{
		{"claude-opus-5-5", 3000, "", true},
		{"gpt-6.2-sol", 15999, "deep", true},
		{"claude-opus-5-5", 16000, "", false}, // enough for a full answer
		{"claude-opus-5-5", 0, "", false},     // not limited by the balance
		{"claude-opus-5-5", 3000, "saving", false},
		{"gpt-4o-mini", 3000, "", false}, // does not think
	}
	for _, c := range cases {
		got := lowerEffortForBalance(c.model, c.cap, c.chosen)
		if (got != nil) != c.want || (got != nil && *got != "low") {
			t.Fatalf("%+v: %v", c, got)
		}
	}
}
