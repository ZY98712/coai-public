package analysis

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/go-redis/redis/v8"
)

func useBeijingServer(t *testing.T) (beijing, newYork *time.Location) {
	old := time.Local
	beijing, _ = time.LoadLocation("Asia/Shanghai")
	newYork, _ = time.LoadLocation("America/New_York")
	time.Local = beijing
	t.Cleanup(func() { time.Local = old })
	return beijing, newYork
}

// 19.90: an order paid at 09:00 Beijing time on the 24th was paid on the
// 23rd for an admin in New York.
func TestPaidDayInViewerZone(t *testing.T) {
	beijing, newYork := useBeijingServer(t)
	for _, c := range []struct {
		stored string
		loc    *time.Location
		want   string
	}{
		{"2026-11-24 09:00:00", newYork, "2026-11-23"},
		{"2026-11-24T09:00:00Z", newYork, "2026-11-23"}, // a driver that parses times
		{"2026-11-24 14:00:00", newYork, "2026-11-24"},
		{"2026-11-24 09:00:00", beijing, "2026-11-24"},
		{"2026-11-24", newYork, "2026-11-24"}, // a day alone stays
	} {
		if got := paidDay(c.stored, c.loc); got != c.want {
			t.Fatalf("%s in %s: %s, want %s", c.stored, c.loc, got, c.want)
		}
	}
	if Zone("") != time.Local || Zone("Nowhere/City") != time.Local || Zone("America/New_York").String() != "America/New_York" {
		t.Fatal("zone names")
	}
}

func TestViewDays(t *testing.T) {
	beijing, newYork := useBeijingServer(t)
	// 2026-11-24 09:00 in Beijing is 2026-11-23 20:00 in New York
	now := time.Date(2026, 11, 24, 1, 0, 0, 0, time.UTC)
	days := viewDays(newYork, 7, now)
	last := days[6]
	if len(days) != 7 || last.date != "2026-11-23" || last.label != "11/23" || days[0].date != "2026-11-17" {
		t.Fatalf("days: %+v", days)
	}
	if !last.start.Equal(time.Date(2026, 11, 23, 5, 0, 0, 0, time.UTC)) || last.sameAsServer() {
		t.Fatalf("New York day: %+v", last)
	}
	bj := viewDays(beijing, 7, now)
	if bj[6].date != "2026-11-24" || !bj[6].sameAsServer() {
		t.Fatalf("Beijing day: %+v", bj[6])
	}
}

// Requests counted per hour add up to the days of New York; days before
// the hourly counters began use the old per-day counter.
func TestHourlyCountsInViewerZone(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR not set")
	}
	_, newYork := useBeijingServer(t)
	cache := redis.NewClient(&redis.Options{Addr: addr})
	defer cache.Close()
	ctx := context.Background()
	if err := cache.Ping(ctx).Err(); err != nil {
		t.Skipf("Redis at %s: %s", addr, err)
	}
	at := func(day, hour int) time.Time { return time.Date(2020, 3, day, hour, 30, 0, 0, time.UTC) }
	var keys []string
	for d := 1; d <= 12; d++ {
		for h := 0; h < 24; h++ {
			keys = append(keys, hourKey(at(d, h)))
		}
	}
	keys = append(keys, hourlySinceKey, getRequestFormat("2020-03-05"), getModelFormat("2020-03-05", "gpt-6-luna"))
	cache.Del(ctx, keys...)
	t.Cleanup(func() { cache.Del(ctx, keys...) })

	// hourly counting starts on 2020-03-06 03:00 UTC (22:00 on the 5th in New York)
	RecordHourly(cache, FieldRequest, 1, at(6, 3))
	// the 6th in New York runs from 05:00 UTC on the 6th to 05:00 on the 7th
	RecordHourly(cache, FieldRequest, 2, at(6, 4)) // still the 5th in New York
	RecordHourly(cache, FieldRequest, 3, at(6, 5)) // the 6th
	RecordHourly(cache, FieldRequest, 4, at(7, 4)) // the 6th (23:30)
	RecordHourly(cache, FieldRequest, 5, at(7, 5)) // the 7th
	RecordHourly(cache, ModelField("gpt-6-luna"), 700, at(6, 12))
	cache.Set(ctx, getRequestFormat("2020-03-05"), 40, time.Hour) // the old Beijing-day counter

	now := time.Date(2020, 3, 7, 12, 0, 0, 0, time.UTC)
	days := viewDays(newYork, 3, now) // the 5th, 6th and 7th in New York
	hours := newHourlyReader(cache, days)
	daily := func(date string) int64 {
		v, _ := cache.Get(ctx, getRequestFormat(date)).Int64()
		return v
	}
	got := []int64{}
	for _, d := range days {
		got = append(got, hours.dayValue(d, FieldRequest, daily))
	}
	// the 5th began before hourly counting: the per-day counter
	if got[0] != 40 || got[1] != 3+4 || got[2] != 5 {
		t.Fatalf("requests per New York day: %v", got)
	}
	if hours.sum(days[1], ModelField("gpt-6-luna")) != 700 || !hours.fields(fieldModel)["gpt-6-luna"] {
		t.Fatal("model tokens")
	}
}
