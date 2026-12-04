package utils

import (
	"testing"
	"time"
)

// 19.84: times read from the database are the server's local time (Beijing
// in the container), not UTC.
func TestConvertTimeIsLocal(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("CST", 8*3600)
	t.Cleanup(func() { time.Local = old })
	v := ConvertTime([]uint8("2026-11-22 10:00:00"))
	if v == nil || v.UTC().Format("2006-01-02 15:04") != "2026-11-22 02:00" {
		t.Fatalf("read as Beijing time: %v", v)
	}
	if got := TimeText([]uint8("2026-11-22 10:00:00")); got != "2026-11-22 10:00:00" {
		t.Fatalf("shown as stored: %s", got)
	}
	if b, _ := v.MarshalJSON(); string(b) != `"2026-11-22T10:00:00+08:00"` {
		t.Fatalf("JSON carries the zone: %s", b)
	}
}
