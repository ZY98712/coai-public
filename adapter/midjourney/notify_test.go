package midjourney

import (
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestNotifyNeedsTheSignatureOrAnAllowedIP(t *testing.T) {
	viper.Set("secret", "test-secret-test-secret-test-secret")
	t.Cleanup(func() { viper.Set("secret", ""); whiteList = nil })
	whiteList = nil

	link := (&ChatInstance{}).GetNotifyEndpoint()
	sign := link[strings.Index(link, "sign=")+5:]
	if !notifyAllowed("203.0.113.9", sign) {
		t.Fatal("the link this site gave the proxy is accepted")
	}
	if notifyAllowed("203.0.113.9", "") || notifyAllowed("203.0.113.9", "0123456789abcdef0123456789abcdef") {
		t.Fatal("with no allow list an unsigned or wrongly signed callback is refused")
	}
	whiteList = []string{"198.51.100.7"}
	if !notifyAllowed("198.51.100.7", "") {
		t.Fatal("an allowed IP needs no signature")
	}
	if notifyAllowed("203.0.113.9", "") {
		t.Fatal("other IPs are refused")
	}
}
