package manager

import (
	"chat/channel"
	"chat/monitor"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeLine is an upstream answering every request with one status.
func fakeLine(t *testing.T, status int, body string, calls *int32) *channel.Channel {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	id := int(atomic.AddInt32(&lineIDs, 1))
	return &channel.Channel{Id: id, Name: "line-" + srv.URL[len(srv.URL)-5:], Type: "openai", Secret: "sk-line-secret",
		Endpoint: srv.URL, State: true, Reflect: &map[string]string{}}
}

var lineIDs int32

func buildPost(ctx context.Context) func(ch *channel.Channel) (*http.Request, error) {
	return func(ch *channel.Channel) (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodPost, ch.GetEndpoint()+"/v1/x", strings.NewReader("{}"))
	}
}

func readAll(r *http.Response) string {
	data, _ := io.ReadAll(r.Body)
	_ = r.Body.Close()
	return string(data)
}

func TestSwitchStatusRule(t *testing.T) {
	for _, s := range []int{401, 402, 403, 404, 408, 429, 500, 502, 503, 529} {
		if !switchStatus(s) {
			t.Fatalf("%d must move to the next channel", s)
		}
	}
	for _, s := range []int{200, 400, 409, 413, 422} {
		if switchStatus(s) {
			t.Fatalf("%d is the request's own mistake and must be passed on", s)
		}
	}
}

func TestFailoverPastBusyAndRefusedLines(t *testing.T) {
	monitor.Reset()
	var a, b, c int32
	lines := []*channel.Channel{
		fakeLine(t, 529, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`, &a),
		fakeLine(t, 403, `{"message":"You don't have access to the model with the specified model ID."}`, &b),
		fakeLine(t, 200, `{"ok":true}`, &c),
	}
	res := sendWithFailover(context.Background(), "test", "m-ok", lines, buildPost(context.Background()))
	if !res.ok() || res.Channel != lines[2] || a != 1 || b != 1 || c != 1 {
		t.Fatalf("the third line must answer after a busy and a refused one: %+v calls %d %d %d", res, a, b, c)
	}
	_ = readAll(res.Resp)
	res.done(nil)
	if s := monitor.ModelStatus()["m-ok"]; s != "" {
		t.Fatalf("an answered request is not a failure: %q", s)
	}
}

func TestFailoverAllFailedPassesTheRealCause(t *testing.T) {
	monitor.Reset()
	var a, b int32
	lines := []*channel.Channel{
		fakeLine(t, 529, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`, &a),
		fakeLine(t, 404, `{"error":"Publisher Model projects/secret-project/locations/x was not found"}`, &b),
	}
	for i := 0; i < 5; i++ {
		res := sendWithFailover(context.Background(), "test", "m-busy", lines, buildPost(context.Background()))
		if res.Resp == nil || res.Resp.StatusCode != 529 {
			t.Fatalf("the first line's overload (what clients retry on) must be passed on, not the backup's 404: %+v", res)
		}
		if body := readAll(res.Resp); !strings.Contains(body, "overloaded_error") || strings.Contains(body, "secret-project") {
			t.Fatalf("body: %s", body)
		}
	}
	if s := monitor.ModelStatus()["m-busy"]; s != monitor.StatusDown {
		t.Fatalf("5 failed API requests must mark the model down, got %q", s)
	}
}

func TestFailoverRefusedEverywhere(t *testing.T) {
	monitor.Reset()
	var a, b int32
	res := sendWithFailover(context.Background(), "test", "m-auth", []*channel.Channel{
		fakeLine(t, 401, `{"error":{"message":"Incorrect API key provided: sk-line-secret"}}`, &a),
		fakeLine(t, 403, `{"error":{"message":"forbidden"}}`, &b),
	}, buildPost(context.Background()))
	if res.Resp != nil || res.Status != http.StatusBadGateway || !strings.Contains(res.Message, "不是你的 API Key") {
		t.Fatalf("every line refusing its own key is the site's problem (502), not the client's key: %+v", res)
	}

	res = sendWithFailover(context.Background(), "test", "m-missing", []*channel.Channel{
		fakeLine(t, 404, `{"error":"not found"}`, &a),
		fakeLine(t, 404, `{"error":"not found"}`, &b),
	}, buildPost(context.Background()))
	if res.Resp != nil || res.Status != http.StatusNotFound || res.Type != "not_found_error" || !strings.Contains(res.Message, "m-missing") {
		t.Fatalf("no line has the model: %+v", res)
	}
}

func TestFailoverRequestMistakeIsPassedOnAtOnce(t *testing.T) {
	monitor.Reset()
	var a, b int32
	lines := []*channel.Channel{
		fakeLine(t, 400, `{"error":{"type":"invalid_request_error","message":"prompt is too long"}}`, &a),
		fakeLine(t, 200, `{"ok":true}`, &b),
	}
	for i := 0; i < 5; i++ {
		res := sendWithFailover(context.Background(), "test", "m-bad", lines, buildPost(context.Background()))
		if res.Resp == nil || res.Resp.StatusCode != 400 || !strings.Contains(readAll(res.Resp), "too long") {
			t.Fatalf("a 400 is passed on: %+v", res)
		}
		res.done(nil) // not a 200: nothing recorded
	}
	if b != 0 {
		t.Fatalf("the next line must not be asked after the request's own mistake (%d calls)", b)
	}
	if s := monitor.ModelStatus()["m-bad"]; s != "" {
		t.Fatalf("the client's mistakes do not mark the model: %q", s)
	}
}

func TestFailoverSkipsAndBadRequest(t *testing.T) {
	var a int32
	line := fakeLine(t, 200, `{}`, &a)
	res := sendWithFailover(context.Background(), "test", "m", []*channel.Channel{line},
		func(*channel.Channel) (*http.Request, error) { return nil, &skipChannel{"web fetch"} })
	if res.Resp != nil || res.Status != http.StatusBadRequest || !strings.Contains(res.Message, "web fetch") {
		t.Fatalf("every line skipped: %+v", res)
	}
	res = sendWithFailover(context.Background(), "test", "m", []*channel.Channel{line},
		func(*channel.Channel) (*http.Request, error) { return nil, &badRequest{"invalid request body"} })
	if res.Status != http.StatusBadRequest || res.Message != "invalid request body" || a != 0 {
		t.Fatalf("bad request: %+v", res)
	}
}

func TestFailoverStopsWhenTheClientLeaves(t *testing.T) {
	monitor.Reset()
	ctx, cancel := context.WithCancel(context.Background())
	var a, b int32
	first := fakeLine(t, 503, `{}`, &a)
	second := fakeLine(t, 200, `{}`, &b)
	build := buildPost(ctx)
	res := sendWithFailover(ctx, "test", "m-gone", []*channel.Channel{first, second}, func(ch *channel.Channel) (*http.Request, error) {
		if ch == second {
			cancel() // the client hangs up while the first line fails
		}
		return build(ch)
	})
	if !res.Canceled || res.Resp != nil {
		t.Fatalf("a client that left gets nothing: %+v", res)
	}
	if s := monitor.ModelStatus()["m-gone"]; s != "" {
		t.Fatalf("a client leaving is nobody's failure: %q", s)
	}
}

func TestOpenAIErrorResponseShape(t *testing.T) {
	r := openAIErrorResponse(http.StatusNotFound, "not_found_error", "no line")
	body := readAll(r)
	if r.StatusCode != 404 || !strings.Contains(body, `"type":"invalid_request_error"`) || !strings.Contains(body, "no line") {
		t.Fatalf("%d %s", r.StatusCode, body)
	}
}
