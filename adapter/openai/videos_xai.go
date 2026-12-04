package openai

import (
	adaptercommon "chat/adapter/common"
	"chat/globals"
	"chat/utils"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// xAI Grok Imagine video (grok-imagine-video, -1.5, -1.5-lite): start a job
// with POST /v1/videos/generations, poll GET /v1/videos/{request_id} until
// it is done, then download the video (xAI only gives a temporary URL) to
// storage/videos/<user id>/<request_id>.mp4, served by /v1/videos/:id/content.
// Docs: https://docs.x.ai/developers/model-capabilities/video/generation

func isGrokVideoModel(model string) bool {
	return strings.HasPrefix(strings.ToLower(model), "grok-imagine-video")
}

var (
	xaiVideoPoll     = 5 * time.Second
	xaiVideoDeadline = 20 * time.Minute
	// error replies in a row before a job is given up (about a minute)
	xaiVideoMaxErrorReplies = 12
	xaiVideoMaxBytes        = int64(500 << 20)
	videoIDPattern          = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

	videoDownloadClient = &http.Client{Timeout: 10 * time.Minute}
)

type xaiVideoImage struct {
	Url string `json:"url"`
}

type xaiVideoRequest struct {
	Model       string         `json:"model"`
	Prompt      string         `json:"prompt,omitempty"`
	Duration    int            `json:"duration"`
	Resolution  string         `json:"resolution,omitempty"`
	AspectRatio string         `json:"aspect_ratio,omitempty"`
	Image       *xaiVideoImage `json:"image,omitempty"`
	User        string         `json:"user,omitempty"`
}

type xaiVideoStatus struct {
	RequestId string `json:"request_id"`
	Status    string `json:"status"` // pending, done, failed
	Progress  *int   `json:"progress"`
	Model     string `json:"model"`
	Video     *struct {
		Url               string `json:"url"`
		Duration          int    `json:"duration"`
		RespectModeration *bool  `json:"respect_moderation"`
	} `json:"video"`
	Usage *struct {
		CostInUsdTicks *int64 `json:"cost_in_usd_ticks"`
	} `json:"usage"`
	Error interface{} `json:"error"` // {"code","message"} on a job, or a string on a request error
	Code  string      `json:"code"`
}

// usdPerTick: 1 USD is 10,000,000,000 ticks.
const usdPerTick = 1e-10

func (s *xaiVideoStatus) errorMessage() string {
	switch e := s.Error.(type) {
	case string:
		return e
	case map[string]interface{}:
		if msg, ok := e["message"].(string); ok && msg != "" {
			return msg
		}
		if code, ok := e["code"].(string); ok {
			return code
		}
	}
	return ""
}

// VideoStoragePath is where a user's generated video is kept.
func VideoStoragePath(ownerID int64, id string) (string, error) {
	if ownerID <= 0 || !videoIDPattern.MatchString(id) {
		return "", errors.New("invalid video id")
	}
	return filepath.Join("storage", "videos", strconv.FormatInt(ownerID, 10), id+".mp4"), nil
}

// xaiVideoParams fills the defaults: 6 seconds, 720p, 16:9. The original
// grok-imagine-video goes up to 720p.
func xaiVideoParams(props *adaptercommon.VideoProps) (duration int, resolution, aspect string) {
	duration = utils.DefaultVideoSeconds
	if props.Seconds != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(*props.Seconds)); err == nil {
			duration = n
		}
	}
	if duration < 1 {
		duration = 1
	} else if duration > 15 {
		duration = 15
	}

	resolution = "720p"
	if props.Resolution != nil {
		resolution = utils.VideoResolution(props.Model, *props.Resolution)
	}

	aspect = "16:9"
	if props.AspectRatio != nil {
		switch a := strings.TrimSpace(*props.AspectRatio); a {
		case "1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "21:9", "5:2":
			aspect = a
		}
	}
	return
}

func (c *ChatInstance) createXAIVideo(props *adaptercommon.VideoProps, hook globals.Hook) error {
	duration, resolution, aspect := xaiVideoParams(props)
	body := xaiVideoRequest{
		Model:       props.Model,
		Prompt:      strings.TrimSpace(props.Prompt),
		Duration:    duration,
		Resolution:  resolution,
		AspectRatio: aspect,
	}
	if props.InputReference != nil && strings.TrimSpace(*props.InputReference) != "" {
		body.Image = &xaiVideoImage{Url: strings.TrimSpace(*props.InputReference)}
	}
	if body.Prompt == "" && body.Image == nil {
		return errors.New("please describe the video to generate")
	}

	res, err := utils.Post(fmt.Sprintf("%s/v1/videos/generations", c.GetEndpoint()), c.GetHeader(), body, props.Proxy)
	if err != nil {
		return fmt.Errorf("xai video error: %s", err.Error())
	}
	created := utils.MapToStruct[xaiVideoStatus](res)
	if created == nil {
		return errors.New("xai video error: cannot parse response")
	}
	if msg := created.errorMessage(); msg != "" {
		return fmt.Errorf("xai video error: %s", msg)
	}
	if !videoIDPattern.MatchString(created.RequestId) {
		return errors.New("xai video error: no request id returned")
	}
	id := created.RequestId
	globals.Info(fmt.Sprintf("[video] xai job %s started (model: %s, %ds %s %s)", id, props.Model, duration, resolution, aspect))
	props.UpstreamKey = utils.KeyFingerprint(c.ApiKey)
	if props.OnStarted != nil {
		if err := props.OnStarted(id); err != nil {
			return err
		}
	}
	return c.waitXAIVideo(props, id, duration, resolution, hook)
}

// ResumeXAIVideo waits for a job started earlier (by a background job
// before a restart) and finishes it like createXAIVideo.
func (c *ChatInstance) ResumeXAIVideo(props *adaptercommon.VideoProps, id string, hook globals.Hook) error {
	if !videoIDPattern.MatchString(id) {
		return errors.New("invalid upstream video id")
	}
	duration, resolution, _ := xaiVideoParams(props)
	return c.waitXAIVideo(props, id, duration, resolution, hook)
}

func (c *ChatInstance) waitXAIVideo(props *adaptercommon.VideoProps, id string, duration int, resolution string, hook globals.Hook) error {
	if err := hook(&globals.Chunk{Content: "```progress\n0\n"}); err != nil {
		return err
	}
	closeProgress := func() error { return hook(&globals.Chunk{Content: "```\n"}) }

	fileID := id
	if props.JobID != "" {
		fileID = props.JobID
	}

	ticker := time.NewTicker(xaiVideoPoll)
	defer ticker.Stop()
	deadline := time.After(xaiVideoDeadline)
	last := 0
	errorReplies := 0
	for {
		select {
		case <-deadline:
			_ = closeProgress()
			return fmt.Errorf("xai video job %s timed out", id)
		case <-ticker.C:
		}

		data, err := utils.Get(fmt.Sprintf("%s/v1/videos/%s", c.GetEndpoint(), id), c.GetHeader(), props.Proxy)
		if err != nil || data == nil {
			continue // transient; keep polling until the deadline
		}
		status := utils.MapToStruct[xaiVideoStatus](data)
		if status == nil {
			continue
		}
		// an error reply (job not found, key revoked) instead of a status:
		// give up after a minute of them instead of polling until the
		// deadline (19.67)
		if status.Status == "" && status.errorMessage() != "" {
			if errorReplies++; errorReplies >= xaiVideoMaxErrorReplies {
				_ = closeProgress()
				return fmt.Errorf("xai video job %s: %s", id, status.errorMessage())
			}
			continue
		}
		errorReplies = 0

		switch status.Status {
		case "failed":
			_ = closeProgress()
			msg := status.errorMessage()
			if msg == "" {
				msg = "generation failed"
			}
			return fmt.Errorf("xai video job failed: %s", msg)
		case "done":
			if err := hook(&globals.Chunk{Content: "100\n"}); err != nil {
				return err
			}
			if err := closeProgress(); err != nil {
				return err
			}
			if status.Video == nil || status.Video.Url == "" ||
				(status.Video.RespectModeration != nil && !*status.Video.RespectModeration) {
				return errors.New("xai video: the video was blocked by content moderation")
			}
			path, err := VideoStoragePath(props.OwnerID, fileID)
			if err != nil {
				return err
			}
			if err := saveVideo(status.Video.Url, path); err != nil {
				return fmt.Errorf("xai video: cannot save the video: %s", err.Error())
			}

			seconds := status.Video.Duration
			if seconds <= 0 {
				seconds = duration
			}
			chunk := &globals.Chunk{Seconds: &seconds}
			if status.Usage != nil && status.Usage.CostInUsdTicks != nil && *status.Usage.CostInUsdTicks > 0 {
				cost := float64(*status.Usage.CostInUsdTicks) * usdPerTick
				chunk.Cost = &cost
			}
			now := time.Now().Unix()
			progress := 100
			chunk.Content = utils.Marshal(VideoJob{
				Id: fileID, Object: "video", Model: props.Model, Status: "completed", Progress: &progress,
				Prompt: props.Prompt, Seconds: strconv.Itoa(seconds), Size: resolution,
				CreatedAt: now, CompletedAt: &now,
			})
			return hook(chunk)
		default:
			p := 0
			if status.Progress != nil {
				p = *status.Progress
			}
			if p > last && p < 100 {
				last = p
				if err := hook(&globals.Chunk{Content: fmt.Sprintf("%d\n", p)}); err != nil {
					return err
				}
			}
		}
	}
}

// videoDownloadRetryDelays: a finished video that could not be downloaded
// is tried again after these pauses — making it again would be paid again
// (19.66).
var videoDownloadRetryDelays = []time.Duration{3 * time.Second, 10 * time.Second}

func saveVideo(url, path string) error {
	err := downloadVideo(url, path)
	for _, delay := range videoDownloadRetryDelays {
		if err == nil || !retryableDownload(err) {
			break
		}
		globals.Warn(fmt.Sprintf("[video] download failed (%s), trying again in %s", err.Error(), delay))
		time.Sleep(delay)
		err = downloadVideo(url, path)
	}
	return err
}

// retryableDownload: network errors and server errors; not a bad address or
// a video that is too large.
func retryableDownload(err error) bool {
	msg := err.Error()
	return !strings.Contains(msg, "unexpected video url") && !strings.Contains(msg, "too large") &&
		!strings.Contains(msg, "download failed: 4")
}

func downloadVideo(url, path string) error {
	if !strings.HasPrefix(url, "https://") {
		return errors.New("unexpected video url")
	}
	res, err := videoDownloadClient.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("download failed: %s", res.Status)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".part"
	file, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, err := io.Copy(file, io.LimitReader(res.Body, xaiVideoMaxBytes+1))
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > xaiVideoMaxBytes {
		err = errors.New("video is too large")
	}
	if err == nil && n == 0 {
		err = errors.New("empty video")
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
