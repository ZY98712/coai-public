package manager

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSubtitles(t *testing.T) {
	segs := []struct {
		Start float64 `json:"start"`
		End   float64 `json:"end"`
		Text  string  `json:"text"`
	}{{0, 1.5, " Hello"}, {1.5, 3661.25, "world "}}
	srt := subtitles(segs, "", false)
	if srt != "1\n00:00:00,000 --> 00:00:01,500\nHello\n\n2\n00:00:01,500 --> 01:01:01,250\nworld\n\n" {
		t.Fatalf("srt:\n%q", srt)
	}
	vtt := subtitles(segs, "", true)
	if !strings.HasPrefix(vtt, "WEBVTT\n\n00:00:00.000 --> 00:00:01.500\nHello\n\n") {
		t.Fatalf("vtt:\n%q", vtt)
	}
}

func TestTranscriptionBodyRebuildsForm(t *testing.T) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	w.WriteField("model", "alias")
	w.WriteField("response_format", "srt")
	w.WriteField("stream", "true")
	w.WriteField("language", "zh")
	w.WriteField("timestamp_granularities[]", "segment")
	fw, _ := w.CreateFormFile("file", "voice.mp3")
	fw.Write([]byte("AUDIO"))
	w.Close()
	req := httptest.NewRequest("POST", "/v1/audio/transcriptions", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if err := req.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}

	body, ct, err := transcriptionBody(req.MultipartForm, "whisper-1", "verbose_json")
	if err != nil {
		t.Fatal(err)
	}
	out := httptest.NewRequest("POST", "/", bytes.NewReader(body))
	out.Header.Set("Content-Type", ct)
	if err := out.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	v := out.MultipartForm.Value
	if v["model"][0] != "whisper-1" || v["response_format"][0] != "verbose_json" || v["language"][0] != "zh" ||
		v["timestamp_granularities[]"][0] != "segment" || len(v["stream"]) != 0 {
		t.Fatalf("fields: %v", v)
	}
	f, _ := out.MultipartForm.File["file"][0].Open()
	data, _ := io.ReadAll(f)
	if string(data) != "AUDIO" || out.MultipartForm.File["file"][0].Filename != "voice.mp3" {
		t.Fatalf("file: %q", data)
	}
}

func TestEstimateEmbeddingTokens(t *testing.T) {
	if estimateEmbeddingTokens("hello world") < 2 {
		t.Fatal("string")
	}
	if got := estimateEmbeddingTokens([]interface{}{"ab", "cd", []interface{}{1.0, 2.0, 3.0}}); got != 5 {
		t.Fatalf("array: %d", got)
	}
}
