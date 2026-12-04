package manager

import (
	adaptercommon "chat/adapter/common"
	"chat/admin"
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

// Video models through /v1/chat/completions, so chat clients (Cherry
// Studio and the like) can make videos: the last user message is the
// prompt (an image in it becomes the first frame), optional video_seconds,
// video_resolution and video_aspect_ratio set the format (default 6 s,
// 720p, 16:9), and the reply is a signed link to the video. Streaming
// requests get a "generating" line at once and keep-alive comments while
// the video is made.

var videoKeepAlive = 15 * time.Second

func lastUserContent(messages []globals.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == globals.User {
			return messages[i].Content
		}
	}
	return ""
}

func videoReply(url string, seconds int, resolution, aspect string) string {
	return fmt.Sprintf("🎬 视频已生成（%d 秒 · %s · %s）\n\n[点击观看 / 下载视频](%s)\n\n链接 30 天内有效，请及时保存。",
		seconds, resolution, aspect, url)
}

func videoStreamChunk(id string, created int64, model, content string, finish interface{}, quota *float32) RelayStreamResponse {
	return RelayStreamResponse{
		Id: fmt.Sprintf("chatcmpl-%s", id), Object: "chat.completion.chunk", Created: created, Model: model,
		Choices: []ChoiceDelta{{Index: 0, Delta: Message{Role: globals.Assistant, Content: content}, FinishReason: finish}},
		Usage:   Usage{Source: "upstream_cost"},
		Quota:   quota,
	}
}

func sendVideoChatResponse(c *gin.Context, form RelayForm, messages []globals.Message, id string, created int64, user *auth.User) {
	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)

	prompt, image := videoPrompt(lastUserContent(messages))
	if prompt == "" && image == nil {
		sendErrorResponse(c, errors.New("请描述要生成的视频内容（please describe the video to generate）"), "invalid_request_error")
		return
	}
	seconds := utils.VideoSeconds(form.VideoSeconds)
	resolution := utils.VideoResolution(form.Model, form.VideoResolution)
	aspect := strings.TrimSpace(form.VideoAspectRatio)
	if aspect == "" {
		aspect = "16:9"
	}

	reservation, err := auth.ReserveVideoQuota(db, user, auth.GetTokenID(c), form.Model, seconds, resolution, true)
	if err != nil {
		sendErrorResponse(c, err, "quota_exceeded_error")
		return
	}
	defer reservation.Release(db)

	uid := user.GetID(db)
	buffer := utils.NewBuffer(form.Model, messages, channel.ChargeInstance.GetCharge(form.Model))
	secondsText := strconv.Itoa(seconds)
	props := adaptercommon.CreateVideoProps(&adaptercommon.VideoProps{
		Model: form.Model, Prompt: prompt, InputReference: image,
		Seconds: &secondsText, Resolution: &resolution, AspectRatio: &aspect,
	})
	props.User = auth.GetUsernameString(db, user)
	props.OwnerID = uid
	// a video the provider started is paid even when it is not delivered
	// (blocked, download failed, timed out): noted for the margin report
	var started atomic.Bool
	props.OnStarted = func(string) error { started.Store(true); return nil }
	noteLost := func() {
		if started.Load() {
			auth.RecordLoss(db, auth.LossEntry{UserID: uid, Model: form.Model, Kind: auth.LossVideo, Points: reservation.Amount()})
		}
	}

	generate := func() (RelayVideoJob, error) {
		var jobJson string
		_, err := channel.NewVideoRequestWithCache(cache, buffer, auth.GetGroup(db, user), props, func(data *globals.Chunk) error {
			if data != nil && strings.HasPrefix(strings.TrimSpace(data.Content), "{") {
				jobJson = data.Content
				buffer.WriteChunk(data) // carries the cost that bills the video
			}
			return nil
		})
		admin.AnalyseRequest(form.Model, buffer, err)
		if err != nil {
			return RelayVideoJob{}, err
		}
		job, jerr := utils.UnmarshalString[RelayVideoJob](jobJson)
		if jerr != nil || job.Id == "" {
			return RelayVideoJob{}, errors.New("没有生成视频（no video was returned）")
		}
		return job, nil
	}
	reply := func(job RelayVideoJob) string {
		made := seconds
		if n, err := strconv.Atoi(job.Seconds); err == nil && n > 0 {
			made = n
		}
		return videoReply(signedVideoURL(c, uid, job.Id, time.Now()), made, resolution, aspect)
	}

	if !form.Stream {
		sendVideoChatWhole(c, form, user, buffer, reservation, id, created, generate, reply, noteLost)
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	write := func(chunk RelayStreamResponse) {
		data, _ := json.Marshal(chunk)
		_, _ = fmt.Fprintf(c.Writer, "data: %s\n\n", data)
		c.Writer.Flush()
	}
	write(videoStreamChunk(id, created, form.Model,
		fmt.Sprintf("正在生成视频（%d 秒 · %s · %s），通常需要 1～3 分钟…\n\n", seconds, resolution, aspect), nil, nil))

	done := make(chan struct{})
	var job RelayVideoJob
	var genErr error
	go func() {
		defer close(done)
		job, genErr = generate()
	}()
	ticker := time.NewTicker(videoKeepAlive)
	defer ticker.Stop()
	clientGone := c.Request.Context().Done()
wait:
	for {
		select {
		case <-done:
			break wait
		case <-ticker.C:
			_, _ = fmt.Fprint(c.Writer, ": keep-alive\n\n")
			c.Writer.Flush()
		case <-clientGone:
			clientGone = nil // the video is still made (and billed); stop writing keep-alives
			ticker.Stop()
		}
	}

	if genErr != nil {
		noteLost()
		globals.Warn(fmt.Sprintf("error from video chat request: %s (model: %s, client: %s)", genErr, form.Model, c.ClientIP()))
		write(videoStreamChunk(id, created, form.Model, "视频生成失败："+genErr.Error(), ReasonStop, nil))
		_, _ = fmt.Fprint(c.Writer, "data: [DONE]\n\n")
		c.Writer.Flush()
		return
	}
	CollectQuota(c, user, buffer, false, nil, reservation)
	quota := utils.Multi[*float32](form.Official, nil, utils.ToPtr(buffer.GetQuota()))
	write(videoStreamChunk(id, created, form.Model, reply(job), nil, nil))
	write(videoStreamChunk(id, created, form.Model, "", ReasonStop, quota))
	_, _ = fmt.Fprint(c.Writer, "data: [DONE]\n\n")
	c.Writer.Flush()
}

// sendVideoChatWhole answers a request without stream: the status and
// headers go out at once and a space every videoKeepAlive keeps the
// connection open while the video is made (JSON allows leading spaces).
// 19.71: nothing was sent for the 1-3 minutes, so Cloudflare cut the
// request at 100 s and the video was made and charged but never delivered
// (and SDKs retried, making more).
func sendVideoChatWhole(c *gin.Context, form RelayForm, user *auth.User, buffer *utils.Buffer, reservation *auth.QuotaReservation,
	id string, created int64, generate func() (RelayVideoJob, error), reply func(RelayVideoJob) string, noteLost func()) {
	c.Header("Content-Type", "application/json; charset=utf-8")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	c.Writer.WriteHeaderNow()
	c.Writer.Flush()

	done := make(chan struct{})
	var job RelayVideoJob
	var genErr error
	go func() {
		defer close(done)
		job, genErr = generate()
	}()
	ticker := time.NewTicker(videoKeepAlive)
	defer ticker.Stop()
	clientGone := c.Request.Context().Done()
wait:
	for {
		select {
		case <-done:
			break wait
		case <-ticker.C:
			_, _ = fmt.Fprint(c.Writer, " ")
			c.Writer.Flush()
		case <-clientGone:
			clientGone = nil // the video is still made (and billed); stop writing
			ticker.Stop()
		}
	}

	var body interface{}
	if genErr != nil {
		noteLost()
		globals.Warn(fmt.Sprintf("error from video chat request: %s (model: %s, client: %s)", genErr, form.Model, c.ClientIP()))
		body = RelayErrorResponse{Error: TranshipmentError{Message: genErr.Error(), Type: "chatnio_api_error"}}
	} else {
		CollectQuota(c, user, buffer, false, nil, reservation)
		body = RelayResponse{
			Id: fmt.Sprintf("chatcmpl-%s", id), Object: "chat.completion", Created: created, Model: form.Model,
			Choices: []Choice{{Index: 0, Message: globals.Message{Role: globals.Assistant, Content: reply(job)}, FinishReason: ReasonStop}},
			Usage:   Usage{Source: buffer.UsageSource()},
			Quota:   utils.Multi[*float32](form.Official, nil, utils.ToPtr(buffer.GetQuota())),
		}
	}
	data, _ := json.Marshal(body)
	_, _ = c.Writer.Write(data)
	c.Writer.Flush()
}
