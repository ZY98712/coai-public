package openai

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestXAIVideoParams(t *testing.T) {
	s := func(v string) *string { return &v }
	d, r, a := xaiVideoParams(&adaptercommon.VideoProps{Model: "grok-imagine-video-1.5"})
	if d != 6 || r != "720p" || a != "16:9" {
		t.Fatalf("defaults: %d %s %s", d, r, a)
	}
	d, r, a = xaiVideoParams(&adaptercommon.VideoProps{Model: "grok-imagine-video-1.5-lite", Seconds: s("40"), Resolution: s("1080P"), AspectRatio: s("9:16")})
	if d != 15 || r != "1080p" || a != "9:16" {
		t.Fatalf("clamped: %d %s %s", d, r, a)
	}
	_, r, a = xaiVideoParams(&adaptercommon.VideoProps{Model: "grok-imagine-video", Resolution: s("1080p"), AspectRatio: s("7:3")})
	if r != "720p" || a != "16:9" {
		t.Fatalf("grok-imagine-video goes up to 720p; unknown ratios use 16:9: %s %s", r, a)
	}
}

func TestXAIVideoJob(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	os.Chdir(dir)
	t.Cleanup(func() { os.Chdir(wd) })
	oldPoll := xaiVideoPoll
	xaiVideoPoll = 10 * time.Millisecond
	t.Cleanup(func() { xaiVideoPoll = oldPoll })

	// the test server's certificate is self-signed (upstream certificates
	// are checked since 19.52)
	globals.InsecureSkipVerify = true
	t.Cleanup(func() { globals.InsecureSkipVerify = false })

	var body map[string]interface{}
	var polls int32
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/videos/generations":
			json.NewDecoder(r.Body).Decode(&body)
			w.Write([]byte(`{"request_id":"req-123"}`))
		case r.URL.Path == "/v1/videos/req-123":
			if atomic.AddInt32(&polls, 1) < 3 {
				w.Write([]byte(`{"status":"pending","progress":40}`))
				return
			}
			w.Write([]byte(`{"status":"done","progress":100,"model":"grok-imagine-video-1.5-lite",
				"video":{"url":"` + server.URL + `/files/v.mp4","duration":6,"respect_moderation":true},
				"usage":{"cost_in_usd_ticks":1200000000}}`))
		case r.URL.Path == "/files/v.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Write([]byte("fake-mp4-bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	oldClient := videoDownloadClient
	videoDownloadClient = server.Client()
	t.Cleanup(func() { videoDownloadClient = oldClient })

	image := "data:image/png;base64,QUJDRA=="
	var chunks []*globals.Chunk
	err := NewChatInstance(server.URL, "key").CreateVideoRequest(&adaptercommon.VideoProps{
		Model: "grok-imagine-video-1.5-lite", Prompt: "a cat running", InputReference: &image, OwnerID: 42,
	}, func(c *globals.Chunk) error {
		chunks = append(chunks, c)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if body["model"] != "grok-imagine-video-1.5-lite" || body["duration"] != float64(6) || body["resolution"] != "720p" ||
		body["aspect_ratio"] != "16:9" || body["prompt"] != "a cat running" {
		t.Fatalf("request: %v", body)
	}
	if img, _ := body["image"].(map[string]interface{}); img["url"] != image {
		t.Fatalf("image-to-video input: %v", body["image"])
	}

	last := chunks[len(chunks)-1]
	if last.Cost == nil || *last.Cost < 0.1199 || *last.Cost > 0.1201 || last.Seconds == nil || *last.Seconds != 6 {
		t.Fatalf("result chunk: cost %v seconds %v", last.Cost, last.Seconds)
	}
	var job VideoJob
	if err := json.Unmarshal([]byte(last.Content), &job); err != nil || job.Id != "req-123" || job.Status != "completed" {
		t.Fatalf("job: %v %+v", err, job)
	}
	joined := ""
	for _, c := range chunks[:len(chunks)-1] {
		joined += c.Content
	}
	if !strings.HasPrefix(joined, "```progress\n0\n") || !strings.Contains(joined, "40\n") || !strings.HasSuffix(joined, "100\n```\n") {
		t.Fatalf("progress chunks: %q", joined)
	}
	data, err := os.ReadFile("storage/videos/42/req-123.mp4")
	if err != nil || string(data) != "fake-mp4-bytes" {
		t.Fatalf("stored video: %v %q", err, data)
	}
}

func TestXAIVideoFailure(t *testing.T) {
	oldPoll := xaiVideoPoll
	xaiVideoPoll = 10 * time.Millisecond
	t.Cleanup(func() { xaiVideoPoll = oldPoll })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			w.Write([]byte(`{"request_id":"req-9"}`))
			return
		}
		w.Write([]byte(`{"status":"failed","error":{"code":"invalid_argument","message":"prompt rejected"}}`))
	}))
	defer server.Close()
	err := NewChatInstance(server.URL, "key").CreateVideoRequest(&adaptercommon.VideoProps{Model: "grok-imagine-video", Prompt: "x", OwnerID: 1},
		func(*globals.Chunk) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "prompt rejected") {
		t.Fatalf("failed job: %v", err)
	}
	if _, err := VideoStoragePath(1, "../etc/passwd"); err == nil {
		t.Fatal("video ids must not escape the storage folder")
	}
}

// 19.66: a finished video that fails to download is downloaded again, not
// made again.
func TestXAIVideoDownloadRetry(t *testing.T) {
	dir := t.TempDir()
	wd, _ := os.Getwd()
	os.Chdir(dir)
	t.Cleanup(func() { os.Chdir(wd) })
	oldPoll, oldDelays := xaiVideoPoll, videoDownloadRetryDelays
	xaiVideoPoll = 10 * time.Millisecond
	videoDownloadRetryDelays = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond}
	t.Cleanup(func() { xaiVideoPoll, videoDownloadRetryDelays = oldPoll, oldDelays })
	globals.InsecureSkipVerify = true
	t.Cleanup(func() { globals.InsecureSkipVerify = false })

	var creates, downloads int32
	var server *httptest.Server
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			atomic.AddInt32(&creates, 1)
			w.Write([]byte(`{"request_id":"req-77"}`))
		case r.URL.Path == "/v1/videos/req-77":
			w.Write([]byte(`{"status":"done","video":{"url":"` + server.URL + `/files/v.mp4","duration":6,"respect_moderation":true}}`))
		case r.URL.Path == "/files/v.mp4":
			if atomic.AddInt32(&downloads, 1) < 3 {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			w.Write([]byte("mp4"))
		}
	}))
	defer server.Close()
	oldClient := videoDownloadClient
	videoDownloadClient = server.Client()
	t.Cleanup(func() { videoDownloadClient = oldClient })

	err := NewChatInstance(server.URL, "key").CreateVideoRequest(&adaptercommon.VideoProps{Model: "grok-imagine-video", Prompt: "x", OwnerID: 7},
		func(*globals.Chunk) error { return nil })
	if err != nil || creates != 1 || downloads != 3 {
		t.Fatalf("err=%v creates=%d downloads=%d", err, creates, downloads)
	}
	if data, err := os.ReadFile("storage/videos/7/req-77.mp4"); err != nil || string(data) != "mp4" {
		t.Fatalf("stored: %v %q", err, data)
	}

	// a 404 (the link is gone) is not tried again
	downloads = 0
	if err := saveVideo(server.URL+"/missing.mp4", dir+"/x.mp4"); err == nil {
		t.Fatal("404 must fail")
	}
}

// 19.67: a job the provider keeps answering with errors for (not found, key
// revoked) is given up instead of polled until the deadline.
func TestXAIVideoGivesUpOnErrorReplies(t *testing.T) {
	oldPoll := xaiVideoPoll
	xaiVideoPoll = 5 * time.Millisecond
	t.Cleanup(func() { xaiVideoPoll = oldPoll })
	var polls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			w.Write([]byte(`{"request_id":"req-404"}`))
			return
		}
		atomic.AddInt32(&polls, 1)
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"video job not found"}`))
	}))
	defer server.Close()
	start := time.Now()
	err := NewChatInstance(server.URL, "key").CreateVideoRequest(&adaptercommon.VideoProps{Model: "grok-imagine-video", Prompt: "x", OwnerID: 1},
		func(*globals.Chunk) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "not found") || int(polls) != xaiVideoMaxErrorReplies || time.Since(start) > 5*time.Second {
		t.Fatalf("err=%v polls=%d after %s", err, polls, time.Since(start))
	}
}
