package manager

import "testing"

func TestAtMostThreeAnswersAtATime(t *testing.T) {
	for i := 0; i < maxRunning; i++ {
		if !startRunning("user:a") {
			t.Fatalf("answer %d is allowed", i+1)
		}
	}
	if startRunning("user:a") {
		t.Fatal("a fourth answer at the same time is refused")
	}
	if !startRunning("user:b") {
		t.Fatal("other accounts are not affected")
	}
	stopRunning("user:a")
	if !startRunning("user:a") {
		t.Fatal("a slot is free again when an answer ends")
	}
	for i := 0; i < maxRunning; i++ {
		stopRunning("user:a")
	}
	stopRunning("user:b")
	if len(running) != 0 {
		t.Fatalf("no leftovers: %v", running)
	}
}
