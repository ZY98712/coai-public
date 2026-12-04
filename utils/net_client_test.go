package utils

import (
	"chat/globals"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUpstreamClientsCheckCertificatesAndAreReused(t *testing.T) {
	a := NewHTTPClient()
	b := NewHTTPClient()
	if a != b {
		t.Fatal("the same proxy setting reuses one client (one connection pool)")
	}
	tr := a.Transport.(*http.Transport)
	if tr.TLSClientConfig == nil || tr.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("certificates are checked by default")
	}
	withProxy := NewHTTPClient(globals.ProxyConfig{ProxyType: globals.HttpProxyType, Proxy: "http://127.0.0.1:9"})
	if withProxy == a || withProxy.Transport.(*http.Transport).TLSClientConfig.InsecureSkipVerify {
		t.Fatal("a proxy gets its own client, still checking certificates")
	}

	// a self-signed server is refused unless the admin turns the check off
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer srv.Close()
	if _, err := NewHTTPClient().Get(srv.URL); err == nil {
		t.Fatal("a self-signed certificate must be refused")
	}
	globals.InsecureSkipVerify = true
	defer func() { globals.InsecureSkipVerify = false }()
	resp, err := NewHTTPClient().Get(srv.URL)
	if err != nil {
		t.Fatalf("insecure_skip_verify lets it through: %v", err)
	}
	_ = resp.Body.Close()
}
