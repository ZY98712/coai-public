package auth

import (
	"errors"
	"testing"
	"time"
)

func fakeCounter(calls *int, fail bool) rateCounter {
	counts := map[string]int64{}
	return func(key string, ttl time.Duration) (int64, error) {
		*calls++
		if fail {
			return 0, errors.New("redis down")
		}
		if ttl < time.Minute {
			return 0, errors.New("the counter must outlive its minute")
		}
		counts[key]++
		return counts[key], nil
	}
}

func TestTokenRateLimitPerMinute(t *testing.T) {
	calls := 0
	counter := fakeCounter(&calls, false)
	minute := time.Unix(1_800_000_000-1_800_000_000%60, 0)
	now := minute.Add(10 * time.Second)
	token := &TokenContext{Id: 7, RateLimit: 2}

	for i := 0; i < 2; i++ {
		if ok, _ := checkTokenRate(counter, token, now); !ok {
			t.Fatalf("request %d must pass", i+1)
		}
	}
	ok, retry := checkTokenRate(counter, token, now)
	if ok || retry != 50 {
		t.Fatalf("third request in the minute must be refused with retry 50s, got ok=%v retry=%d", ok, retry)
	}
	if ok, _ := checkTokenRate(counter, &TokenContext{Id: 8, RateLimit: 2}, now); !ok {
		t.Fatal("another key has its own count")
	}
	if ok, _ := checkTokenRate(counter, token, minute.Add(time.Minute)); !ok {
		t.Fatal("the next minute starts a new count")
	}
}

func TestTokenRateLimitOffAndFailOpen(t *testing.T) {
	calls := 0
	counter := fakeCounter(&calls, false)
	for i := 0; i < 100; i++ {
		if ok, _ := checkTokenRate(counter, &TokenContext{Id: 1}, time.Now()); !ok {
			t.Fatal("a key without a limit is never refused")
		}
	}
	if ok, _ := checkTokenRate(counter, nil, time.Now()); !ok {
		t.Fatal("no sub-key, no limit")
	}
	if calls != 0 {
		t.Fatalf("keys without a limit must not touch redis, got %d calls", calls)
	}

	failing := fakeCounter(&calls, true)
	if ok, _ := checkTokenRate(failing, &TokenContext{Id: 1, RateLimit: 1}, time.Now()); !ok {
		t.Fatal("a redis error must not block requests")
	}
}

func TestTokenRateLimitStoredAndValidated(t *testing.T) {
	db := newTokenTestDB(t)
	u := alice(db)

	token, err := u.CreateToken(db, ApiToken{Name: "rpm", Quota: 10, RateLimit: 30})
	if err != nil {
		t.Fatal(err)
	}
	if token.RateLimit != 30 {
		t.Fatalf("created rate limit: %d", token.RateLimit)
	}
	_, ctx, err := ParseTokenKey(db, token.ApiKey, "1.2.3.4")
	if err != nil || ctx == nil || ctx.RateLimit != 30 {
		t.Fatalf("parsed key must carry the limit: %+v %v", ctx, err)
	}

	updated, err := u.UpdateToken(db, ApiToken{Id: token.Id, Name: "rpm", Quota: 10, RateLimit: 0})
	if err != nil || updated.RateLimit != 0 {
		t.Fatalf("update: %+v %v", updated, err)
	}
	for _, bad := range []int{-1, MaxTokenRateLimit + 1} {
		if _, err := u.CreateToken(db, ApiToken{Name: "bad", Quota: 1, RateLimit: bad}); err == nil {
			t.Fatalf("rate limit %d must be rejected", bad)
		}
	}
}
