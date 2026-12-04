package channel

import (
	"strings"
	"testing"
)

func TestTickerTriesEveryChannelOfAPriority(t *testing.T) {
	a := &Channel{Id: 1, Priority: 2, Weight: 1}
	b := &Channel{Id: 2, Priority: 2, Weight: 3}
	c := &Channel{Id: 3, Priority: 1, Weight: 1}
	for round := 0; round < 50; round++ {
		ticker := &Ticker{Sequence: Sequence{c, a, b}}
		ticker.Sequence.Sort()
		var order []int
		for !ticker.IsDone() {
			if ch := ticker.Next(); ch != nil {
				order = append(order, ch.Id)
			}
		}
		if len(order) != 3 || order[2] != 3 || order[0] == order[1] {
			t.Fatalf("round %d: %v (both priority-2 channels first, then the other)", round, order)
		}
	}
	// no weights set: still every channel once
	ticker := &Ticker{Sequence: Sequence{&Channel{Id: 7}, &Channel{Id: 8}}}
	seen := map[int]bool{}
	for !ticker.IsDone() {
		if ch := ticker.Next(); ch != nil {
			seen[ch.Id] = true
		}
	}
	if len(seen) != 2 {
		t.Fatal(seen)
	}
}

func TestErrorsHideEveryKeyOfTheChannel(t *testing.T) {
	current := "sk-first-key-0001"
	for _, endpoint := range []string{"https://relay.example.com", ""} {
		c := &Channel{Id: 9, Endpoint: endpoint, Secret: "sk-first-key-0001\nsk-second-key-0002\nappid|secret-part-123", CurrentSecret: &current}
		err := c.ProcessError(errorString("bad sk-second-key-0002 and sk-first-key-0001, secret-part-123, https://x.com/v1?alt=sse&key=AIzaSyXXXX at https://relay.example.com/v1"))
		for _, leaked := range []string{"sk-second-key-0002", "sk-first-key-0001", "secret-part-123", "AIzaSyXXXX"} {
			if strings.Contains(err.Error(), leaked) {
				t.Fatalf("endpoint %q: %s in %q", endpoint, leaked, err.Error())
			}
		}
		// an empty endpoint must not scramble the message (19.67)
		if strings.Count(err.Error(), "channel://") > 1 || !strings.HasPrefix(err.Error(), "bad ") {
			t.Fatalf("endpoint %q: scrambled: %q", endpoint, err.Error())
		}
		if endpoint != "" && strings.Contains(err.Error(), endpoint) {
			t.Fatalf("endpoint shown: %q", err.Error())
		}
	}
}

// 19.67: saving a channel while requests read the model table must not
// crash the process (concurrent map read and map write).
func TestLoadWhileRequestsRead(t *testing.T) {
	m := &Manager{Sequence: Sequence{
		&Channel{Id: 1, Name: "a", Type: "openai", Models: []string{"m1", "m2"}, State: true, Secret: "sk-aaaaaaaaaaaa"},
		&Channel{Id: 2, Name: "b", Type: "openai", Models: []string{"m2", "m3"}, State: true, Secret: "sk-bbbbbbbbbbbb"},
	}, PreflightSequence: map[string]Sequence{}}
	m.Load()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 300; i++ {
			m.Load()
		}
	}()
	for {
		select {
		case <-done:
			if m.GetTicker("m2", "") == nil {
				t.Fatal("m2 must have channels")
			}
			return
		default:
			_ = m.GetTicker("m2", "")
			_ = m.HitSequence("m3")
		}
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }
