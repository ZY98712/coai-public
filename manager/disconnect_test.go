package manager

import (
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"context"
	"database/sql"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// 19.94: a request the client gave up before any answer came back. The
// provider bills the prompt it read; by default the user pays for it, with
// "客户中途断开时不收费" on the site does (a loss).

func withSiteConfig(t *testing.T, free bool) {
	t.Helper()
	old := channel.SystemInstance
	cfg := &channel.SystemConfig{}
	cfg.Site.DisconnectFree = free
	channel.SystemInstance = cfg
	t.Cleanup(func() { channel.SystemInstance = old })
}

// hungUpContext is a request context whose client is gone.
func hungUpContext(t *testing.T) (*gin.Context, *sql.DB) {
	t.Helper()
	c, db := newUsageContext(t)
	auth.CreateLossTable(db)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil).WithContext(ctx)
	return c, db
}

func promptBuffer() *utils.Buffer {
	return utils.NewBuffer("claude-fable-5-2",
		[]globals.Message{{Role: globals.User, Content: strings.Repeat("hello world ", 2000)}},
		&channel.Charge{Type: globals.TokenBilling, Models: []string{"claude-fable-5-2"}, Input: 1, Output: 5})
}

func balanceOf(t *testing.T, db *sql.DB) float64 {
	t.Helper()
	var q float64
	if err := db.QueryRow(`SELECT quota FROM quota WHERE user_id = 1`).Scan(&q); err != nil {
		t.Fatal(err)
	}
	return q
}

func lossKinds(t *testing.T, db *sql.DB) (kinds []string, points float64) {
	t.Helper()
	rows, err := db.Query(`SELECT kind, points FROM usage_loss ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var p float64
		if err := rows.Scan(&kind, &p); err != nil {
			t.Fatal(err)
		}
		kinds = append(kinds, kind)
		points += p
	}
	return kinds, points
}

func TestDisconnectChargesThePromptRead(t *testing.T) {
	withSiteConfig(t, false)
	c, db := hungUpContext(t)
	user := &auth.User{Username: "alice"}
	buffer := promptBuffer()
	want := float64(buffer.CountInputToken()) / 1000 // 1 point per 1K input
	if want < 1 {
		t.Fatalf("test prompt too short: %d tokens", buffer.CountInputToken())
	}

	if !onDisconnect(c, db, user, "messages", buffer, time.Now().Add(-10*time.Second)) {
		t.Fatal("a client gone after 10 s with nothing back pays for the prompt")
	}
	if !buffer.IsEmpty() || !buffer.PromptCharged() || buffer.Read() != "" {
		t.Fatal("the buffer is marked, not written to")
	}
	CollectQuota(c, user, buffer, false, nil, nil)

	if got := 100 - balanceOf(t, db); math.Abs(got-want) > 1e-3 {
		t.Fatalf("charged %v points, want the prompt's %v", got, want)
	}
	var in, out int
	var quota float64
	if err := db.QueryRow(`SELECT input_tokens, output_tokens, quota FROM usage_log`).Scan(&in, &out, &quota); err != nil {
		t.Fatal(err)
	}
	if in != buffer.CountInputToken() || out != 0 || math.Abs(quota-want) > 1e-3 {
		t.Fatalf("usage row: in %d out %d quota %v", in, out, quota)
	}
	if kinds, _ := lossKinds(t, db); len(kinds) != 0 {
		t.Fatalf("charged, so no loss: %v", kinds)
	}
}

func TestDisconnectFreeSwitchNotesALoss(t *testing.T) {
	withSiteConfig(t, true)
	c, db := hungUpContext(t)
	user := &auth.User{Username: "alice"}
	buffer := promptBuffer()
	want := float64(buffer.CountInputToken()) / 1000

	if onDisconnect(c, db, user, "messages", buffer, time.Now().Add(-10*time.Second)) {
		t.Fatal("with the switch on nothing is charged")
	}
	CollectQuota(c, user, buffer, false, nil, nil)
	if got := balanceOf(t, db); got != 100 {
		t.Fatalf("balance %v, want untouched", got)
	}
	kinds, points := lossKinds(t, db)
	if strings.Join(kinds, ",") != auth.LossDisconnect || math.Abs(points-want) > 1e-3 {
		t.Fatalf("loss: %v %v points, want disconnect %v", kinds, points, want)
	}
}

func TestDisconnectLeavesOtherRequestsAlone(t *testing.T) {
	withSiteConfig(t, false)
	user := &auth.User{Username: "alice"}
	long := time.Now().Add(-10 * time.Second)

	// hung up within disconnectAfter: most likely never reached the model
	c, db := hungUpContext(t)
	quick := promptBuffer()
	if onDisconnect(c, db, user, "messages", quick, time.Now().Add(-2*time.Second)) || quick.PromptCharged() {
		t.Fatal("a client gone within 5 s is not charged")
	}

	// part of the answer came back: billed as usual, not as a prompt
	part := promptBuffer()
	part.WriteChunk(&globals.Chunk{Content: "partial"})
	if onDisconnect(c, db, user, "messages", part, long) {
		t.Fatal("an answer that started is billed as usual")
	}

	// a model priced per request is not charged for a prompt
	times := utils.NewBuffer("some-image-model", []globals.Message{{Role: globals.User, Content: "draw"}},
		&channel.Charge{Type: globals.TimesBilling, Models: []string{"some-image-model"}, Input: 1, Output: 3})
	if onDisconnect(c, db, user, "images", times, long) {
		t.Fatal("per-request models are left alone")
	}

	// the client is still there
	live, _ := newUsageContext(t)
	live.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	if onDisconnect(live, db, user, "messages", promptBuffer(), long) {
		t.Fatal("a client still there has not hung up")
	}

	if kinds, _ := lossKinds(t, db); len(kinds) != 0 {
		t.Fatalf("no loss noted: %v", kinds)
	}
	if got := balanceOf(t, db); got != 100 {
		t.Fatalf("balance %v, want untouched", got)
	}
}

// A web chat the user stopped before any answer is never charged; the
// prompt the model read is noted as a loss.
func TestWebStopNotesALossOnly(t *testing.T) {
	withSiteConfig(t, false)
	_, db := hungUpContext(t)
	user := &auth.User{Username: "alice"}
	buffer := promptBuffer()
	if promptRead(db, user, "web", buffer, time.Now().Add(-10*time.Second), false) || buffer.PromptCharged() {
		t.Fatal("a web stop is not charged")
	}
	if kinds, _ := lossKinds(t, db); strings.Join(kinds, ",") != auth.LossDisconnect {
		t.Fatalf("loss: %v", kinds)
	}
}

func withWholeDelay(t *testing.T, delay, interval time.Duration) {
	t.Helper()
	oldDelay, oldInterval := wholeKeepAliveDelay, streamKeepAlive
	wholeKeepAliveDelay, streamKeepAlive = delay, interval
	t.Cleanup(func() { wholeKeepAliveDelay, streamKeepAlive = oldDelay, oldInterval })
}

func TestWaitWholeKeepsSlowAnswersOpen(t *testing.T) {
	withWholeDelay(t, 30*time.Millisecond, 20*time.Millisecond)

	// fast: nothing sent, the answer keeps its own status
	c, w, stop := streamContext()
	defer stop()
	if waitWhole(c, nil, func() {}) {
		t.Fatal("a fast answer is not committed")
	}
	writeWhole(c, false, http.StatusBadRequest, "application/json", []byte(`{"error":"x"}`))
	if w.Code != http.StatusBadRequest || w.Body.String() != `{"error":"x"}` {
		t.Fatalf("fast: %d %q", w.Code, w.Body.String())
	}

	// slow: 200, spaces, then the answer
	c, w, stop2 := streamContext()
	defer stop2()
	if !waitWhole(c, nil, func() { time.Sleep(120 * time.Millisecond) }) {
		t.Fatal("a slow answer is committed")
	}
	writeWholeJSON(c, true, http.StatusTooManyRequests, map[string]string{"type": "error"})
	body := w.Body.String()
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" ||
		!strings.HasPrefix(body, "  ") || strings.TrimSpace(body) != `{"type":"error"}` {
		t.Fatalf("slow: %d %q %q", w.Code, w.Header().Get("Content-Type"), body)
	}
}

func TestWaitWholeCancelsWhenTheClientGoes(t *testing.T) {
	withWholeDelay(t, time.Hour, time.Hour)
	c, _, stop := streamContext()
	work, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		stop() // the client hangs up
	}()
	done := make(chan struct{})
	go func() {
		waitWhole(c, cancel, func() { <-work.Done() })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the work is cancelled when the client goes")
	}
}

func TestReadWholeBodyReplaysWithItsError(t *testing.T) {
	body := readWholeBody(io.NopCloser(io.MultiReader(strings.NewReader("abc"), errorReader{io.ErrUnexpectedEOF})))
	data, err := io.ReadAll(body)
	if string(data) != "abc" || err != io.ErrUnexpectedEOF {
		t.Fatalf("%q %v", data, err)
	}
}
