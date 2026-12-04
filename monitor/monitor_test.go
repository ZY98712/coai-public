package monitor

import (
	"errors"
	"testing"
	"time"
)

func TestCountsAsFailure(t *testing.T) {
	cases := map[string]bool{
		"upstream returned 502 bad gateway":                          true,
		"request timeout":                                            true,
		"error code: 400 - invalid_request_error":                    false,
		"This model's maximum context length is 128000 tokens":       false,
		"Your request was rejected as a result of our safety system": false,
		"insufficient_quota: You exceeded your current quota":        true,
		"Your credit balance is too low to access the Anthropic API": true,
		"context canceled":                                           false,
	}
	for msg, want := range cases {
		if got := CountsAsFailure(errors.New(msg)); got != want {
			t.Errorf("%q: got %v, want %v", msg, got, want)
		}
	}
	if CountsAsFailure(nil) {
		t.Error("nil counted")
	}
}

func TestProblemsAndStatus(t *testing.T) {
	reset()
	base := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	clock := base
	now = func() time.Time { return clock }
	defer func() { now = time.Now; reset() }()

	bad := errors.New("upstream returned 503")
	// channel A: 6 of 10 failed -> problem; channel B: 2 of 10 -> fine
	for i := 0; i < 10; i++ {
		var a, b error
		if i < 6 {
			a = bad
		}
		if i < 2 {
			b = bad
		}
		RecordChannel("A", a)
		RecordChannel("B", b)
	}
	// client errors are not counted at all
	for i := 0; i < 20; i++ {
		RecordChannel("B", errors.New("400 invalid_request_error: prompt is too long"))
	}
	p := ChannelProblems()
	if len(p) != 1 || p[0].Channel != "A" || p[0].Total != 10 || p[0].Failed != 6 {
		t.Fatalf("problems: %+v", p)
	}

	// models: m1 4/5 failed -> down, m2 2/5 -> unstable, m3 1/5 -> fine,
	// m4 only 3 requests -> not judged
	for i := 0; i < 5; i++ {
		e := func(n int) error {
			if i < n {
				return bad
			}
			return nil
		}
		RecordModel("m1", e(4))
		RecordModel("m2", e(2))
		RecordModel("m3", e(1))
		if i < 3 {
			RecordModel("m4", bad)
		}
	}
	st := ModelStatus()
	if st["m1"] != StatusDown || st["m2"] != StatusUnstable || st["m3"] != "" || st["m4"] != "" {
		t.Fatalf("status: %v", st)
	}

	// 11 minutes later everything is old
	clock = base.Add(11 * time.Minute)
	if len(ChannelProblems()) != 0 || len(ModelStatus()) != 0 {
		t.Fatal("old outcomes still counted")
	}
}

func TestQuotaErrors(t *testing.T) {
	reset()
	defer reset()
	RecordChannel("claude", errors.New("Your credit balance is too low to access the Anthropic API"))
	RecordChannel("openai", errors.New("502 bad gateway"))
	q := TakeQuotaErrors()
	if len(q) != 1 || q["claude"] == "" {
		t.Fatalf("quota: %v", q)
	}
	if len(TakeQuotaErrors()) != 0 {
		t.Fatal("quota errors not cleared")
	}
}

func TestKeepBounded(t *testing.T) {
	reset()
	defer reset()
	for i := 0; i < 1000; i++ {
		RecordChannel("A", nil)
	}
	mu.Lock()
	n := len(byChannel["A"])
	mu.Unlock()
	if n > keep {
		t.Fatalf("kept %d", n)
	}
}

// 19.67: a stalled upstream and a region block are the provider's fault; a
// user's stop and a bad request are not.
func TestCountsAsFailureEdges(t *testing.T) {
	cases := map[string]bool{
		`Get "https://x/v1": net/http: request canceled (Client.Timeout or context cancellation while reading body)`: true,
		"Country, region, or territory not supported":                                                                true,
		"context canceled":                    false,
		"interrupted":                         false,
		"400 invalid_request_error: too long": false,
		"529 overloaded_error":                true,
	}
	for msg, want := range cases {
		if got := CountsAsFailure(errors.New(msg)); got != want {
			t.Errorf("%q: got %v, want %v", msg, got, want)
		}
	}
}
