package utils

import "testing"

func TestInsertChannelKeepsOrder(t *testing.T) {
	ch := make(chan string, 8)
	ch <- "chat1"
	ch <- "chat2"
	ch <- "stop"
	InsertChannel(ch, "peeked", 0)
	want := []string{"peeked", "chat1", "chat2", "stop"}
	for i, w := range want {
		if got := <-ch; got != w {
			t.Fatalf("position %d: %s, want %s", i, got, w)
		}
	}
}
