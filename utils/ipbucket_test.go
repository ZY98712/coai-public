package utils

import "testing"

func TestIPBucket(t *testing.T) {
	cases := map[string]string{
		"45.9.9.9":                "45.9.9.9",
		"2001:db8:1:2:aaaa::1":    "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff:1:2:3": "2001:db8:1:2::/64",
		"::ffff:45.9.9.9":         "::ffff:45.9.9.9",
		"not-an-ip":               "not-an-ip",
		"":                        "",
	}
	for in, want := range cases {
		if got := IPBucket(in); got != want {
			t.Errorf("IPBucket(%q) = %q, want %q", in, got, want)
		}
	}
}
