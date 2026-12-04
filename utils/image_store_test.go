package utils

import (
	"bytes"
	"chat/globals"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// 19.101: a picture link an image API answers with is fetched like any
// other outside link and kept only when it is a real picture.
func TestStoreImageKeepsOnlyPictures(t *testing.T) {
	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pic.Bytes())
		case "/x.html":
			w.Header().Set("Content-Type", "image/png") // lies about its type
			_, _ = w.Write([]byte("<html><script>alert(1)</script></html>"))
		}
	}))
	defer srv.Close()

	t.Chdir(t.TempDir())
	if err := os.MkdirAll("storage/attachments", 0755); err != nil {
		t.Fatal(err)
	}
	oldStore, oldNotify := globals.AcceptImageStore, globals.NotifyUrl
	globals.AcceptImageStore, globals.NotifyUrl = true, "https://site.example/api"
	t.Cleanup(func() { globals.AcceptImageStore, globals.NotifyUrl = oldStore, oldNotify })

	// a local address is refused like any outside link would be
	if got := StoreImage(srv.URL + "/a.png"); got != srv.URL+"/a.png" {
		t.Fatalf("a private address must not be fetched: %q", got)
	}

	allowPrivateImages = true
	defer func() { allowPrivateImages = false }()
	got := StoreImage(srv.URL + "/a.png")
	if !strings.HasPrefix(got, "https://site.example/api/attachments/") || !strings.HasSuffix(got, ".png") {
		t.Fatalf("a picture is kept: %q", got)
	}
	if got := StoreImage(srv.URL + "/x.html"); got != srv.URL+"/x.html" {
		t.Fatalf("a page is not kept: %q", got)
	}
	files, _ := os.ReadDir("storage/attachments")
	if len(files) != 1 || !strings.HasSuffix(files[0].Name(), ".png") {
		t.Fatalf("stored: %v", files)
	}
}
