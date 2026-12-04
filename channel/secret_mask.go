package channel

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// 19.101: the admin pages were sent every upstream API key, the channel
// proxy passwords and the SMTP password in full, so a stolen admin login (or
// a script running in an admin's browser) could read them all. They are now
// shown masked; saving a masked line keeps the stored value, so editing a
// channel without retyping its keys still works.

const secretMark = "••••"

// maskSecretLine shows the first and last 4 characters of a long secret and
// a short fingerprint telling lines apart; a short one shows nothing of it.
func maskSecretLine(line string) string {
	line = strings.TrimSpace(line)
	if line == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(line))
	fp := hex.EncodeToString(sum[:])[:6]
	r := []rune(line)
	if len(r) < 16 {
		return secretMark + "#" + fp
	}
	return string(r[:4]) + secretMark + string(r[len(r)-4:]) + "#" + fp
}

func maskSecret(secret string) string {
	lines := strings.Split(secret, "\n")
	for i, line := range lines {
		lines[i] = maskSecretLine(line)
	}
	return strings.Join(lines, "\n")
}

func isMasked(s string) bool {
	return strings.Contains(s, secretMark)
}

// unmaskSecret puts the stored line back for every masked line that matches
// one; a masked line matching none is an error (it cannot be used as a key).
func unmaskSecret(incoming, stored string) (string, error) {
	if !isMasked(incoming) {
		return incoming, nil
	}
	known := map[string]string{}
	for _, line := range strings.Split(stored, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			known[maskSecretLine(line)] = line
		}
	}
	lines := strings.Split(incoming, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		if !isMasked(line) {
			continue
		}
		original, ok := known[line]
		if !ok {
			return "", fmt.Errorf("第 %d 行是打码显示的密钥，和已保存的对不上，请填写完整密钥（line %d is a masked key that matches no saved key: enter the full key）", i+1, i+1)
		}
		lines[i] = original
	}
	return strings.Join(lines, "\n"), nil
}

// keepMasked returns stored when incoming is the masked form of it.
func keepMasked(incoming, stored, what string) (string, error) {
	if !isMasked(incoming) {
		return incoming, nil
	}
	if stored != "" && strings.TrimSpace(incoming) == maskSecretLine(stored) {
		return stored, nil
	}
	return "", fmt.Errorf("%s是打码显示的，请填写完整（the %s is masked: enter it in full）", what, what)
}

// masked is the copy of a channel shown on the admin pages.
func (c *Channel) masked() *Channel {
	view := *c
	view.Secret = maskSecret(c.Secret)
	view.Proxy.Password = maskSecretLine(c.Proxy.Password)
	return &view
}

func (s Sequence) masked() Sequence {
	view := make(Sequence, 0, len(s))
	for _, c := range s {
		if c != nil {
			view = append(view, c.masked())
		}
	}
	return view
}

// restoreSecrets fills the masked fields of an admin update from the stored
// channel (nil for a new one).
func restoreSecrets(update *Channel, stored *Channel) error {
	var oldSecret, oldProxy string
	if stored != nil {
		oldSecret, oldProxy = stored.Secret, stored.Proxy.Password
	}
	secret, err := unmaskSecret(update.Secret, oldSecret)
	if err != nil {
		return err
	}
	password, err := keepMasked(update.Proxy.Password, oldProxy, "代理密码")
	if err != nil {
		return err
	}
	update.Secret, update.Proxy.Password = secret, password
	return nil
}

// maskedView is the system configuration shown on the admin pages.
func (c *SystemConfig) maskedView() *SystemConfig {
	view := *c
	view.Mail.Password = maskSecretLine(c.Mail.Password)
	return &view
}
