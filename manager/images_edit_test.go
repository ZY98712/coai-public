package manager

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"mime/multipart"
	"strings"
	"testing"
)

func TestImageDataIsPlainBase64(t *testing.T) {
	url, b64 := imageDataFromContent("![image](data:image/png;base64,aGVsbG8=)")
	if url != "" || b64 != "aGVsbG8=" {
		t.Fatalf("b64_json must not carry the data URL prefix: %q %q", url, b64)
	}
	url, b64 = imageDataFromContent("![image](https://chat.example.com/attachments/a.png)")
	if url != "https://chat.example.com/attachments/a.png" || b64 != "" {
		t.Fatalf("url: %q %q", url, b64)
	}
}

func uploadHeader(t *testing.T, name string, data []byte) *multipart.FileHeader {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, _ := w.CreateFormFile("image", name)
	part.Write(data)
	w.Close()
	form, err := multipart.NewReader(&body, w.Boundary()).ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	return form.File["image"][0]
}

func TestReadEditUpload(t *testing.T) {
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2)))

	got, err := readEditUpload(uploadHeader(t, "a.png", buf.Bytes()))
	if err != nil || got != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(buf.Bytes()) {
		t.Fatalf("png upload: %v %.40q", err, got)
	}
	if _, err := readEditUpload(uploadHeader(t, "a.txt", []byte("not an image"))); err == nil {
		t.Fatal("a text file must be rejected")
	}
	big := uploadHeader(t, "big.png", append(buf.Bytes(), bytes.Repeat([]byte{0}, maxEditFileBytes)...))
	if _, err := readEditUpload(big); err == nil || !strings.Contains(err.Error(), "20 MB") {
		t.Fatalf("an image over 20 MB must be rejected: %v", err)
	}
}

func TestImageOptionsValidation(t *testing.T) {
	o, err := imageOptions(RelayImageForm{Size: "1536x1024", Quality: "HIGH", Background: "transparent", OutputFormat: "webp"})
	if err != nil || o == nil || o.Size != "1536x1024" || o.Quality != "high" || o.OutputFormat != "webp" {
		t.Fatalf("valid options: %+v %v", o, err)
	}
	if o, err := imageOptions(RelayImageForm{}); err != nil || o != nil {
		t.Fatalf("no options should give nil: %+v %v", o, err)
	}
	for _, f := range []RelayImageForm{
		{Size: "huge"}, {Size: "1024x1024; rm -rf"}, {Quality: "ultra"}, {Background: "pink"},
		{OutputFormat: "gif"}, {InputFidelity: "max"},
	} {
		if _, err := imageOptions(f); err == nil {
			t.Errorf("expected an error for %+v", f)
		}
	}
}
