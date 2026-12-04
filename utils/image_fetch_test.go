package utils

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchImageLimits(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("x", 100))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(png)
		case "/page.png":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html>hotlink protected</html>"))
		case "/big.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(make([]byte, maxImageBytes+10))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// the server's own network is refused
	if _, _, err := FetchImage(srv.URL + "/ok.png"); err == nil {
		t.Fatal("a local address must be refused")
	}

	allowPrivateImages = true
	defer func() { allowPrivateImages = false }()
	if data, kind, err := FetchImage(srv.URL + "/ok.png"); err != nil || kind != "image/png" || len(data) != len(png) {
		t.Fatalf("a picture is fetched: %v %s %d", err, kind, len(data))
	}
	for _, bad := range []string{"/missing.png", "/page.png", "/big.png"} {
		if _, _, err := FetchImage(srv.URL + bad); err == nil {
			t.Fatalf("%s must fail", bad)
		}
	}
	if b64, err := ConvertToBase64(srv.URL + "/missing.png"); err == nil || b64 != "" {
		t.Fatal("a dead link gives no picture")
	}
}

// 19.71: cloud shared-address and benchmark ranges are not public.
func TestPublicOnlyRefusesCloudRanges(t *testing.T) {
	old := allowPrivateImages
	allowPrivateImages = false
	defer func() { allowPrivateImages = old }()
	for _, addr := range []string{"100.100.100.200:80", "100.64.1.2:443", "198.18.0.1:443", "0.0.0.1:80", "169.254.169.254:80", "127.0.0.1:80", "10.0.0.1:80"} {
		if err := publicOnly("tcp", addr, nil); err == nil {
			t.Errorf("%s must be refused", addr)
		}
	}
	if err := publicOnly("tcp", "93.184.216.34:443", nil); err != nil {
		t.Errorf("a public address refused: %v", err)
	}
}
