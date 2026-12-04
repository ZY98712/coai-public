package manager

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func withKeepAlive(t *testing.T, d time.Duration) {
	old := streamKeepAlive
	streamKeepAlive = d
	t.Cleanup(func() { streamKeepAlive = old })
}

func streamContext() (*gin.Context, *httptest.ResponseRecorder, context.CancelFunc) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	ctx, cancel := context.WithCancel(context.Background())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(ctx)
	return c, w, cancel
}

func TestCopySSEKeepAliveOnlyBetweenEvents(t *testing.T) {
	withKeepAlive(t, 30*time.Millisecond)
	c, w, stop := streamContext()
	defer stop()

	r, pw := io.Pipe()
	go func() {
		pw.Write([]byte("event: a\ndata: 1\n\n"))
		time.Sleep(120 * time.Millisecond) // silent between events: keep-alives
		pw.Write([]byte("data: 2\n"))
		time.Sleep(120 * time.Millisecond) // silent inside an event: none
		pw.Write([]byte("\n"))
		pw.Close()
	}()

	var got []string
	if err := copySSE(c, r, func() {}, func(b []byte) { got = append(got, string(b)) }); err != nil {
		t.Fatal(err)
	}
	out := w.Body.String()
	if !strings.HasPrefix(out, "event: a\ndata: 1\n\n: keep-alive\n\n") {
		t.Fatalf("no keep-alive after the first event:\n%q", out)
	}
	if !strings.HasSuffix(out, "data: 2\n\n") {
		t.Fatalf("a keep-alive split the second event:\n%q", out)
	}
	if strings.Join(got, ",") != "1,2" {
		t.Fatalf("data: %v", got)
	}
}

func TestCopySSEStopsWhenClientLeaves(t *testing.T) {
	withKeepAlive(t, time.Hour)
	c, _, stop := streamContext()

	r, pw := io.Pipe()
	defer pw.Close()
	cancelled := make(chan struct{})
	go func() {
		time.Sleep(30 * time.Millisecond)
		stop() // the client hangs up while the upstream is silent
	}()
	err := copySSE(c, r, func() { close(cancelled) }, func([]byte) {})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	select {
	case <-cancelled:
	default:
		t.Fatal("the upstream request was not cancelled")
	}
}

func TestWriteChatStreamKeepAliveAndErrors(t *testing.T) {
	withKeepAlive(t, 30*time.Millisecond)

	// an error before anything was written keeps its status code
	c, w, stop := streamContext()
	partial := make(chan RelayStreamResponse, 1)
	partial <- RelayStreamResponse{Error: errors.New("model x is no longer offered on this site")}
	writeChatStream(c, partial)
	stop()
	if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `"error"`) {
		t.Fatalf("early error: %d %s", w.Code, w.Body.String())
	}

	// a silent model gets keep-alives; a later error becomes an event
	c, w, stop = streamContext()
	defer stop()
	partial = make(chan RelayStreamResponse)
	go func() {
		time.Sleep(100 * time.Millisecond)
		partial <- RelayStreamResponse{Error: errors.New("upstream overloaded")}
	}()
	writeChatStream(c, partial)
	out := w.Body.String()
	if w.Code != http.StatusOK || !strings.HasPrefix(out, ": keep-alive\n\n") {
		t.Fatalf("keep-alive: %d %q", w.Code, out)
	}
	if !strings.Contains(out, "data: {\"error\":{\"message\":\"upstream overloaded\"") {
		t.Fatalf("late error must be an event:\n%q", out)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type: %q", ct)
	}
}

func TestWriteChatStreamReturnsWhenClientLeaves(t *testing.T) {
	withKeepAlive(t, time.Hour)
	c, _, stop := streamContext()
	partial := make(chan RelayStreamResponse)
	done := make(chan struct{})
	go func() {
		writeChatStream(c, partial)
		close(done)
	}()
	stop()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("writeChatStream kept waiting after the client left")
	}
}
