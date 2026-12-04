package utils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

// SaveConfig merges into the file without reading it into the global viper
// (19.71), keeps the other keys, and sets the saved key for readers.
func TestSaveConfigKeepsOtherKeys(t *testing.T) {
	dir := t.TempDir()
	old, _ := os.Getwd()
	_ = os.Chdir(dir)
	defer os.Chdir(old)
	_ = os.MkdirAll("config", 0o755)
	if err := os.WriteFile("config/config.yaml", []byte("secret: from-file\nsystem:\n  general:\n    title: Old\nmysql:\n  host: db\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MYSQL_PASSWORD", "env-only-value")
	viper.Set("probe-key-1971", "x")

	if err := SaveConfig("system", map[string]interface{}{"general": map[string]interface{}{"title": "New"}}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join("config", "config.yaml"))
	text := string(data)
	if !strings.Contains(text, "title: New") || !strings.Contains(text, "secret: from-file") || !strings.Contains(text, "host: db") {
		t.Fatalf("merged file: %s", text)
	}
	if strings.Contains(text, "env-only-value") || strings.Contains(text, "probe-key-1971") {
		t.Fatalf("environment values and in-memory keys stay out of the file: %s", text)
	}
	if viper.GetString("system.general.title") != "New" {
		t.Fatal("readers see the saved value")
	}
	if _, err := os.Stat(filepath.Join("config", "config.bak.yaml")); err != nil {
		t.Fatal("a backup of the old file is kept")
	}
	viper.Set("system", nil)
	viper.Set("probe-key-1971", nil)
}
