package channel

import (
	"strings"
	"testing"
)

func TestMaskedChannelKeysRoundTrip(t *testing.T) {
	stored := &Channel{Id: 1, Secret: "sk-aaaaaaaaaaaaaaaaaaaaaaaa1111\nsk-bbbbbbbbbbbbbbbbbbbbbbbb2222\nshortkey"}
	stored.Proxy.Password = "proxy-password-123456"
	view := stored.masked()
	if strings.Contains(view.Secret, "aaaaaaaa") || strings.Contains(view.Secret, "shortkey") ||
		strings.Contains(view.Proxy.Password, "password") {
		t.Fatalf("not masked: %q %q", view.Secret, view.Proxy.Password)
	}
	if stored.Secret == view.Secret {
		t.Fatal("the stored channel must not change")
	}

	// unchanged, plus a new key and one removed: masked lines are restored
	lines := strings.Split(view.Secret, "\n")
	update := &Channel{Secret: lines[0] + "\n" + lines[2] + "\nsk-new-key", Proxy: view.Proxy}
	if err := restoreSecrets(update, stored); err != nil {
		t.Fatal(err)
	}
	if update.Secret != "sk-aaaaaaaaaaaaaaaaaaaaaaaa1111\nshortkey\nsk-new-key" || update.Proxy.Password != "proxy-password-123456" {
		t.Fatalf("restored %q %q", update.Secret, update.Proxy.Password)
	}

	// a masked line that matches nothing is refused, not saved as a key
	bad := &Channel{Secret: "sk-a••••1111#000000"}
	if err := restoreSecrets(bad, stored); err == nil {
		t.Fatal("an unknown masked line is refused")
	}
	if err := restoreSecrets(&Channel{Secret: lines[0]}, nil); err == nil {
		t.Fatal("a new channel cannot use a masked key")
	}
}

func TestMaskedMailPassword(t *testing.T) {
	cfg := &SystemConfig{}
	cfg.Mail.Password = "smtp-secret-password"
	view := cfg.maskedView()
	if view.Mail.Password == cfg.Mail.Password || !isMasked(view.Mail.Password) {
		t.Fatalf("view %q", view.Mail.Password)
	}
	if got, err := keepMasked(view.Mail.Password, cfg.Mail.Password, "x"); err != nil || got != cfg.Mail.Password {
		t.Fatalf("kept %q %v", got, err)
	}
	if got, _ := keepMasked("new-password", cfg.Mail.Password, "x"); got != "new-password" {
		t.Fatal("a new password is saved")
	}
	if got, _ := keepMasked("", cfg.Mail.Password, "x"); got != "" {
		t.Fatal("an empty password stays empty (clearing it)")
	}
	if (&SystemConfig{}).maskedView().Mail.Password != "" {
		t.Fatal("no password shows nothing")
	}
}
