package analysis

import (
	"context"
	"strconv"
	"time"

	"github.com/go-redis/redis/v8"
	_ "time/tzdata" // time zones of viewers abroad, whatever the image has
)

// Days in the viewer's time zone (19.90). The dashboard used to count per
// Beijing day, so for an admin abroad "today" started at 13:00 or 16:00 of
// their clock. Each request is now also counted in a hash per UTC hour, and
// a day of the viewer's zone adds up its 24 hours. Days from before hourly
// counting started (and any day whose zone matches the server's) use the
// old per-day counters.

const (
	hourlyTTL      = 9 * 24 * time.Hour
	hourlySinceKey = "nio:analysis-hourly-since" // unix time of the first counted hour
	FieldRequest   = "request"
	FieldError     = "error"
	fieldModel     = "model:"
)

func hourKey(t time.Time) string {
	return "nio:analysis-hour-" + t.UTC().Format("2006-01-02-15")
}

// ModelField is the hash field of a model's tokens.
func ModelField(model string) string { return fieldModel + model }

// RecordHourly adds n to field in the hash of the hour of now.
func RecordHourly(cache *redis.Client, field string, n int64, now time.Time) {
	if cache == nil || n == 0 {
		return
	}
	ctx := context.Background()
	key := hourKey(now)
	pipe := cache.Pipeline()
	pipe.HIncrBy(ctx, key, field, n)
	pipe.Expire(ctx, key, hourlyTTL)
	pipe.SetNX(ctx, hourlySinceKey, now.UTC().Truncate(time.Hour).Unix(), 0)
	_, _ = pipe.Exec(ctx)
}

// Zone reads the viewer's time zone ("America/New_York"); the server's
// when it is empty or unknown.
func Zone(name string) *time.Location {
	if name == "" {
		return time.Local
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.Local
	}
	return loc
}

// viewDay is one day of the viewer's zone.
type viewDay struct {
	date       string // "2006-01-02" in the viewer's zone
	label      string // "1/2"
	start, end time.Time
}

// viewDays lists the last n days of the zone, oldest first, today last.
func viewDays(loc *time.Location, n int, now time.Time) []viewDay {
	local := now.In(loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	days := make([]viewDay, 0, n)
	for i := n - 1; i >= 0; i-- {
		start := today.AddDate(0, 0, -i)
		days = append(days, viewDay{
			date:  start.Format("2006-01-02"),
			label: start.Format("1/2"),
			start: start,
			end:   start.AddDate(0, 0, 1),
		})
	}
	return days
}

// sameAsServer: the day starts and ends at the same instants in the
// server's zone, so its per-day counters are exact.
func (d viewDay) sameAsServer() bool {
	s := d.start.In(time.Local)
	return s.Hour() == 0 && s.Minute() == 0 && d.end.Sub(d.start) == 24*time.Hour &&
		s.Format("2006-01-02") == d.date
}

func dayLabels(days []viewDay) []string {
	labels := make([]string, len(days))
	for i, d := range days {
		labels[i] = d.label
	}
	return labels
}

// hourlyReader adds up the hourly hashes for days of the viewer's zone.
type hourlyReader struct {
	cache *redis.Client
	since time.Time // first counted hour; zero: none yet
	hours map[string]map[string]string
}

func newHourlyReader(cache *redis.Client, days []viewDay) *hourlyReader {
	r := &hourlyReader{cache: cache, hours: map[string]map[string]string{}}
	if cache == nil || len(days) == 0 {
		return r
	}
	ctx := context.Background()
	if v, err := cache.Get(ctx, hourlySinceKey).Result(); err == nil {
		if unix, err := strconv.ParseInt(v, 10, 64); err == nil {
			r.since = time.Unix(unix, 0)
		}
	}
	if r.since.IsZero() {
		return r
	}
	pipe := cache.Pipeline()
	cmds := map[string]*redis.StringStringMapCmd{}
	for t := days[0].start.UTC().Truncate(time.Hour); t.Before(days[len(days)-1].end); t = t.Add(time.Hour) {
		key := hourKey(t)
		cmds[key] = pipe.HGetAll(ctx, key)
	}
	_, _ = pipe.Exec(ctx)
	for key, cmd := range cmds {
		if v, err := cmd.Result(); err == nil && len(v) > 0 {
			r.hours[key] = v
		}
	}
	return r
}

// covered: the hourly counters cover the whole day.
func (r *hourlyReader) covered(d viewDay) bool {
	return !r.since.IsZero() && !d.start.Before(r.since)
}

// sum adds field over the hours of the day. Zones with a half-hour offset
// get the hour that holds their midnight.
func (r *hourlyReader) sum(d viewDay, field string) int64 {
	var total int64
	for t := d.start.UTC().Truncate(time.Hour); t.Before(d.end); t = t.Add(time.Hour) {
		if v, ok := r.hours[hourKey(t)][field]; ok {
			n, _ := strconv.ParseInt(v, 10, 64)
			total += n
		}
	}
	return total
}

// fields lists the fields with a prefix seen in any hour of the days.
func (r *hourlyReader) fields(prefix string) map[string]bool {
	seen := map[string]bool{}
	for _, hour := range r.hours {
		for field := range hour {
			if len(field) > len(prefix) && field[:len(prefix)] == prefix {
				seen[field[len(prefix):]] = true
			}
		}
	}
	return seen
}

// dayValue is the count of a day: from the hours when they cover the day
// and its zone is not the server's, else from the per-day counter.
func (r *hourlyReader) dayValue(d viewDay, field string, daily func(date string) int64) int64 {
	if !d.sameAsServer() && r.covered(d) {
		return r.sum(d, field)
	}
	return daily(d.date)
}
