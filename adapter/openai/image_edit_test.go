package openai

import (
	"bytes"
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func pngDataURL(t *testing.T) (string, []byte) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), buf.Bytes()
}

func TestGPTImageEditsTheCarriedImage(t *testing.T) {
	dataURL, raw := pngDataURL(t)
	var path, prompt, model, fileType string
	var file []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			t.Errorf("not a multipart request: %v", err)
		}
		prompt, model = r.FormValue("prompt"), r.FormValue("model")
		if f, h, err := r.FormFile("image"); err == nil {
			file, _ = io.ReadAll(f)
			fileType = h.Header.Get("Content-Type")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"b64_json":"aGVsbG8="}],"usage":{"input_tokens":300,"output_tokens":4160}}`))
	}))
	defer server.Close()

	c := NewChatInstance(server.URL, "unused")
	content, usage, err := c.CreateImage(&adaptercommon.ChatProps{
		Model: "gpt-image-2",
		Message: []globals.Message{
			{Role: globals.User, Content: "make the background blue\n\n" + globals.CarriedImageNote + "\n" + dataURL},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/v1/images/edits" || model != "gpt-image-2" {
		t.Fatalf("expected an edit request, got %s (model %q)", path, model)
	}
	if prompt != "make the background blue" {
		t.Fatalf("prompt should be the user's words only, got %q", prompt)
	}
	if !bytes.Equal(file, raw) || fileType != "image/png" {
		t.Fatalf("image part: %d bytes, type %q", len(file), fileType)
	}
	if usage == nil || *usage.InputTokens != 300 || !strings.HasPrefix(content, "![") {
		t.Fatalf("result: %q %+v", content, usage)
	}
}

func TestGPTImageGeneratesWhenNoImageCanBeRead(t *testing.T) {
	var path string
	var body map[string]interface{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"b64_json":"aGVsbG8="}]}`))
	}))
	defer server.Close()

	c := NewChatInstance(server.URL, "unused")
	// A plain-http image is never fetched (internal services), so this falls
	// back to generating from the text.
	_, _, err := c.CreateImage(&adaptercommon.ChatProps{
		Model:   "gpt-image-2",
		Message: []globals.Message{{Role: globals.User, Content: "a red fox http://10.0.0.5/secret.png"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/v1/images/generations" || body["prompt"] != "a red fox" {
		t.Fatalf("expected generation from text, got %s %v", path, body)
	}
}

func TestOtherImageModelsDoNotEdit(t *testing.T) {
	dataURL, _ := pngDataURL(t)
	var path string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"b64_json":"aGVsbG8="}]}`))
	}))
	defer server.Close()

	c := NewChatInstance(server.URL, "unused")
	if _, _, err := c.CreateImage(&adaptercommon.ChatProps{
		Model:   "grok-imagine-image",
		Message: []globals.Message{{Role: globals.User, Content: "a cat\n" + dataURL}},
	}); err != nil {
		t.Fatal(err)
	}
	if path != "/v1/images/generations" {
		t.Fatalf("grok image models should generate, got %s", path)
	}
}

func TestImageOptionsAreForwarded(t *testing.T) {
	opts := &adaptercommon.ImageOptions{Size: "1536x1024", Quality: "high", Background: "transparent", OutputFormat: "webp"}
	r := buildImageRequest("gpt-image-2", "a cat", opts)
	if r.Size != "1536x1024" || r.Quality != "high" || r.Background != "transparent" || r.OutputFormat != "webp" {
		t.Fatalf("GPT image request: %+v", r)
	}
	r = buildImageRequest("grok-imagine-image", "a cat", opts)
	if r.Size != "" || r.Quality != "" || r.Background != "" {
		t.Fatalf("Grok takes no options: %+v", r)
	}
	r = buildImageRequest("dall-e-3", "a cat", opts)
	if r.Size != "1536x1024" || r.Quality != "high" || r.Background != "" {
		t.Fatalf("DALL-E 3 takes size and quality only: %+v", r)
	}
}

func TestEditForwardsOptionsAndMask(t *testing.T) {
	image, _ := pngDataURL(t)
	mask, maskRaw := pngDataURL(t)
	got := map[string]string{}
	var maskBytes []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseMultipartForm(10 << 20)
		for _, k := range []string{"size", "quality", "background", "output_format", "input_fidelity"} {
			got[k] = r.FormValue(k)
		}
		if f, _, err := r.FormFile("mask"); err == nil {
			maskBytes, _ = io.ReadAll(f)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"b64_json":"aGVsbG8="}]}`))
	}))
	defer server.Close()

	c := NewChatInstance(server.URL, "unused")
	_, _, err := c.CreateImage(&adaptercommon.ChatProps{
		Model:   "gpt-image-2",
		Message: []globals.Message{{Role: globals.User, Content: "remove the cup\n" + image}},
		ImageOptions: &adaptercommon.ImageOptions{
			Size: "1024x1536", Quality: "medium", Background: "opaque", OutputFormat: "jpeg", InputFidelity: "high", Mask: mask,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"size": "1024x1536", "quality": "medium", "background": "opaque", "output_format": "jpeg", "input_fidelity": "high"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if !bytes.Equal(maskBytes, maskRaw) {
		t.Fatalf("mask not forwarded (%d bytes)", len(maskBytes))
	}
}

// A refusal by the safety system must be an error, not an answer: as an
// answer it was charged like a picture.
func TestImageSafetyRefusalIsAnError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"Your request was rejected as a result of our safety system.","type":"image_generation_user_error","code":"moderation_blocked"}}`))
	}))
	defer server.Close()

	c := NewChatInstance(server.URL, "unused")
	content, usage, err := c.CreateImage(&adaptercommon.ChatProps{
		Model:   "gpt-image-2",
		Message: []globals.Message{{Role: globals.User, Content: "draw something"}},
	})
	if err == nil || content != "" || usage != nil {
		t.Fatalf("want an error, got %q %+v %v", content, usage, err)
	}
	if !strings.Contains(err.Error(), "内容审核") || !strings.Contains(err.Error(), "rejected by the safety system") {
		t.Fatalf("message: %v", err)
	}
}
