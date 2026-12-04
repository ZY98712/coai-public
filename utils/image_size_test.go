package utils

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

// pngHeader is a PNG that only has its IHDR chunk: enough for the size.
func pngHeader(width, height uint32) []byte {
	var b bytes.Buffer
	b.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], width)
	binary.BigEndian.PutUint32(ihdr[4:], height)
	ihdr[8], ihdr[9] = 8, 2 // 8-bit truecolor
	chunk := append([]byte("IHDR"), ihdr...)
	_ = binary.Write(&b, binary.BigEndian, uint32(13))
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

func dataURL(raw []byte) string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(raw)
}

// 19.69: the size comes from the header; a picture was fully decoded just
// to read its size, so a small, highly compressed PNG made the server
// allocate gigabytes.
func TestNewImageReadsSizeFromHeader(t *testing.T) {
	var real bytes.Buffer
	if err := png.Encode(&real, image.NewRGBA(image.Rect(0, 0, 1100, 600))); err != nil {
		t.Fatal(err)
	}
	img, err := NewImage(dataURL(real.Bytes()))
	if err != nil || img.GetWidth() != 1100 || img.GetHeight() != 600 {
		t.Fatalf("real png: %+v %v", img, err)
	}
	if tokens := img.CountTokens("gpt-6.2-sol"); tokens != 85+170*3*2 {
		t.Fatalf("tokens %d", tokens)
	}

	// only a header: the size is known without the pixels
	img, err = NewImage(dataURL(pngHeader(3000, 2000)))
	if err != nil || img.GetWidth() != 3000 || img.GetHeight() != 2000 {
		t.Fatalf("header only: %+v %v", img, err)
	}

	// 40000 x 40000 (6.4 GB of pixels): refused, nothing allocated
	if _, err := NewImage(dataURL(pngHeader(40000, 40000))); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("huge png: %v", err)
	}
	if _, err := NewImage("data:image/png;base64,bm90IGFuIGltYWdl"); err == nil {
		t.Fatal("not an image must fail")
	}
}

// 19.69: the chat websocket refuses a message larger than
// MaxWebsocketMessage (there was no limit).
func TestWebsocketReadLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	result := make(chan error, 1)
	r := gin.New()
	r.GET("/ws", func(c *gin.Context) {
		conn := NewWebsocket(c, false)
		if conn == nil {
			result <- nil
			return
		}
		_, _, err := conn.Read()
		result <- err
	})
	server := httptest.NewServer(r)
	defer server.Close()

	client, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws", http.Header{})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	big := make([]byte, MaxWebsocketMessage+1)
	_ = client.WriteMessage(websocket.TextMessage, big)
	select {
	case err := <-result:
		if err == nil || !strings.Contains(err.Error(), "read limit") {
			t.Fatalf("expected a read limit error, got %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server never returned")
	}
}
