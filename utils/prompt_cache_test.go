package utils

import (
	"testing"
	"time"
)

func withPromptClock(t *testing.T, at *time.Time) {
	old := promptNow
	promptNow = func() time.Time { return *at }
	t.Cleanup(func() { promptNow = old })
}

func TestLongCacheAfterAPause(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	withPromptClock(t, &now)
	key := PromptKey("test", "long-cache", now.String())

	check := func(want bool, label string) {
		t.Helper()
		gap, seen := SeenPromptGap(key)
		if got := LongCacheFor(key, gap, seen); got != want {
			t.Fatalf("%s: long cache %v, want %v (gap %v seen %v)", label, got, want, gap, seen)
		}
	}
	check(false, "first sight")
	now = now.Add(time.Minute)
	check(false, "back within five minutes: the normal cache is enough")
	now = now.Add(20 * time.Minute)
	check(true, "back after 20 minutes")
	now = now.Add(time.Minute)
	check(true, "the hour is on")
	now = now.Add(2 * time.Hour)
	check(false, "after more than an hour away it starts over")
	if SeenPrompt(key) != true {
		t.Fatal("SeenPrompt: seen just now")
	}
}
