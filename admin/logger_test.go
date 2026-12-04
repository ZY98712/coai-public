package admin

import (
	"path/filepath"
	"testing"
)

// 19.70: a log path cannot leave logs/.
func TestLogPathStaysInLogs(t *testing.T) {
	for in, want := range map[string]string{
		"chatnio.log":                 filepath.Join("logs", "chatnio.log"),
		"../config/config.yaml":       filepath.Join("logs", "config", "config.yaml"),
		"../../etc/passwd":            filepath.Join("logs", "etc", "passwd"),
		"/etc/passwd":                 filepath.Join("logs", "etc", "passwd"),
		"a/../../b":                   filepath.Join("logs", "b"),
		"":                            filepath.Join("logs", "-"),
		"..":                          filepath.Join("logs", "-"),
		"2026/11/chatnio-2026-11.log": filepath.Join("logs", "2026", "11", "chatnio-2026-11.log"),
	} {
		if got := getLogPath(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
