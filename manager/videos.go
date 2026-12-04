package manager

import (
	"chat/adapter/openai"
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

// VideosRelayAPI starts a background video job and returns it at once
// (status "queued"); poll GET /v1/videos/{id}, then download
// /v1/videos/{id}/content. Fields: model, prompt, duration (or seconds),
// resolution, aspect_ratio, input_reference (an image for the first frame).
func VideosRelayAPI(c *gin.Context) {
	defer func() {
		if err := recover(); err != nil {
			stack := debug.Stack()
			globals.Warn(fmt.Sprintf("caught panic from videos api: %s (client: %s)\n%s", err, c.ClientIP(), stack))
		}
	}()

	if globals.CloseRelay {
		abortWithErrorResponse(c, fmt.Errorf("relay api is denied of access"), "access_denied_error")
		return
	}

	username := utils.GetUserFromContext(c)
	if username == "" {
		abortWithErrorResponse(c, fmt.Errorf("access denied for invalid api key"), "authentication_error")
		return
	}

	if utils.GetAgentFromContext(c) != "api" {
		abortWithErrorResponse(c, fmt.Errorf("access denied for invalid agent"), "authentication_error")
		return
	}

	var form RelayVideoForm
	if err := c.ShouldBindJSON(&form); err != nil {
		abortWithErrorResponse(c, fmt.Errorf("invalid request body: %s", err.Error()), "invalid_request_error")
		return
	}

	prompt := strings.TrimSpace(form.Prompt)
	if prompt == "" {
		sendErrorResponse(c, fmt.Errorf("prompt is required"), "invalid_request_error")
		return
	}

	db := utils.GetDBFromContext(c)
	cache := utils.GetCacheFromContext(c)
	user := &auth.User{Username: username}

	form.Model = strings.TrimSuffix(form.Model, "-official")
	if form.Model == "" {
		form.Model = "grok-imagine-video"
	}
	if err := globals.CheckRetiredModel(form.Model); err != nil {
		sendErrorResponse(c, err)
		return
	}
	if !globals.IsVideoModel(form.Model) {
		sendErrorResponse(c, fmt.Errorf("model %s is not a video model", form.Model), "invalid_request_error")
		return
	}
	if err := auth.CheckTokenModel(c, form.Model); err != nil {
		sendErrorResponse(c, err, "permission_error")
		return
	}

	job, err := startVideoJob(db, cache, user, auth.GetTokenID(c), form)
	if err != nil {
		var quotaErr *videoQuotaError
		if blocked, ok := asBlocked(err); ok {
			sendBlocked(c, blocked)
		} else if errors.As(err, &quotaErr) {
			sendErrorResponse(c, quotaErr.err, "quota_exceeded_error")
		} else {
			sendErrorResponse(c, err)
		}
		return
	}
	c.JSON(http.StatusOK, videoJobView(c, job))
}

type videoQuotaError struct{ err error }

func (e *videoQuotaError) Error() string { return e.err.Error() }

// startVideoJob holds the estimated cost, records the job and starts it in
// the background (used by /v1/videos and the MCP generate_video tool).
func startVideoJob(db *sql.DB, cache *redis.Client, user *auth.User, tokenID int64, form RelayVideoForm) (*videoJob, error) {
	// the prompt and the starting picture go through the jailbreak and
	// content checks first (19.98)
	image := ""
	if form.InputReference != nil {
		image = *form.InputReference
	}
	if blocked := mediaBlocked(db, user, form.Model, form.Prompt, image); blocked != nil {
		return nil, blocked
	}
	if form.Seconds == nil && form.Duration != nil {
		s := strconv.Itoa(*form.Duration)
		form.Seconds = &s
	}
	var requested *int
	if form.Seconds != nil {
		if n, err := strconv.Atoi(strings.TrimSpace(*form.Seconds)); err == nil {
			requested = &n
		}
	}
	resolution := ""
	if form.Resolution != nil {
		resolution = *form.Resolution
	}
	aspect := "16:9"
	if form.AspectRatio != nil && strings.TrimSpace(*form.AspectRatio) != "" {
		aspect = strings.TrimSpace(*form.AspectRatio)
	}

	job := &videoJob{
		ID: newVideoJobID(), UserID: user.GetID(db), TokenID: tokenID, Model: form.Model,
		Prompt: strings.TrimSpace(form.Prompt), Seconds: utils.VideoSeconds(requested),
		Resolution: utils.VideoResolution(form.Model, resolution), Aspect: aspect, Status: videoQueued, CreatedAt: time.Now(),
	}
	reservation, err := auth.ReserveVideoQuota(db, user, job.TokenID, job.Model, job.Seconds, job.Resolution, false)
	if err != nil {
		return nil, &videoQuotaError{err}
	}
	job.Reserved = reservation.Amount()
	if err := insertVideoJob(db, job); err != nil {
		reservation.Release(db)
		return nil, fmt.Errorf("cannot create the video job: %s", err.Error())
	}
	go runVideoJob(db, cache, job, form.InputReference, auth.GetGroup(db, user), reservation, "")
	return job, nil
}

// RelayVideoStatus is a job in the shape of OpenAI's Videos API, plus a
// signed link to the finished video.
type RelayVideoStatus struct {
	Id          string           `json:"id"`
	Object      string           `json:"object"`
	Model       string           `json:"model"`
	Status      string           `json:"status"`
	Progress    int              `json:"progress"`
	Prompt      string           `json:"prompt"`
	Seconds     string           `json:"seconds"`
	Size        string           `json:"size"`
	AspectRatio string           `json:"aspect_ratio"`
	CreatedAt   int64            `json:"created_at"`
	CompletedAt *int64           `json:"completed_at,omitempty"`
	Error       *RelayVideoError `json:"error,omitempty"`
	Url         string           `json:"url,omitempty"`
	Quota       *float32         `json:"quota,omitempty"`
}

func videoJobView(c *gin.Context, j *videoJob) RelayVideoStatus {
	view := RelayVideoStatus{
		Id: j.ID, Object: "video", Model: j.Model, Status: j.Status, Progress: j.Progress, Prompt: j.Prompt,
		Seconds: strconv.Itoa(j.Seconds), Size: j.Resolution, AspectRatio: j.Aspect, CreatedAt: j.CreatedAt.Unix(),
	}
	if j.CompletedAt != nil {
		t := j.CompletedAt.Unix()
		view.CompletedAt = &t
	}
	switch j.Status {
	case videoCompleted:
		view.Progress = 100
		view.Url = signedVideoURL(c, j.UserID, j.ID, time.Now())
		quota := j.Quota
		view.Quota = &quota
	case videoFailed:
		view.Error = &RelayVideoError{Code: "video_generation_failed", Message: j.Error}
	}
	return view
}

// VideoStatusAPI reports a video job of the caller (GET /v1/videos/{id}).
func VideoStatusAPI(c *gin.Context) {
	username := utils.GetUserFromContext(c)
	if username == "" {
		abortWithErrorResponse(c, fmt.Errorf("access denied for invalid api key"), "authentication_error")
		return
	}
	db := utils.GetDBFromContext(c)
	user := &auth.User{Username: username}
	job, err := getVideoJob(db, strings.TrimSpace(c.Param("id")), user.GetID(db))
	if err != nil {
		sendErrorResponse(c, fmt.Errorf("cannot find video job %s", c.Param("id")), "invalid_request_error")
		return
	}
	c.JSON(http.StatusOK, videoJobView(c, job))
}

func VideosContentRelayAPI(c *gin.Context) {
	defer func() {
		if err := recover(); err != nil {
			stack := debug.Stack()
			globals.Warn(fmt.Sprintf("caught panic from videos content api: %s (client: %s)\n%s",
				err, c.ClientIP(), stack,
			))
		}
	}()

	if globals.CloseRelay {
		abortWithErrorResponse(c, fmt.Errorf("relay api is denied of access"), "access_denied_error")
		return
	}

	// A signed link (sent to chat clients) needs no API key.
	if serveSignedVideo(c, strings.TrimSpace(c.Param("id"))) {
		return
	}

	db := utils.GetDBFromContext(c)

	username := utils.GetUserFromContext(c)
	if username == "" {
		abortWithErrorResponse(c, fmt.Errorf("access denied for invalid api key"), "authentication_error")
		return
	}

	agent := utils.GetAgentFromContext(c)
	if agent != "api" && agent != "token" {
		abortWithErrorResponse(c, fmt.Errorf("access denied for invalid agent"), "authentication_error")
		return
	}

	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		abortWithErrorResponse(c, fmt.Errorf("video id is required"), "invalid_request_error")
		return
	}

	user := &auth.User{Username: username}
	userId := user.GetID(db)

	// Videos made by xAI are stored per user; only their owner can fetch them.
	if path, err := openai.VideoStoragePath(userId, id); err == nil {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			c.Header("Content-Type", "video/mp4")
			c.File(path)
			return
		}
	}

	var jobModel interface{}

	err := globals.QueryRowDb(db, `
		SELECT model
		FROM conversation
		WHERE user_id = ? AND task_id = ?
		LIMIT 1
	`, userId, id).Scan(&jobModel)

	if err != nil {
		abortWithErrorResponse(c, fmt.Errorf("cannot find video job for video id %s", id), "invalid_request_error")
		return
	}

	var model string
	if value, ok := jobModel.([]byte); ok {
		model = string(value)
	} else if str, ok := jobModel.(string); ok {
		model = str
	} else {
		abortWithErrorResponse(c, fmt.Errorf("cannot parse model from conversation for video id %s", id), "invalid_request_error")
		return
	}
	group := auth.GetGroup(db, user)
	ticker := channel.ConduitInstance.GetTicker(model, group)
	if ticker == nil || ticker.IsEmpty() {
		abortWithErrorResponse(c, fmt.Errorf("cannot find channel for model %s", model), "invalid_request_error")
		return
	}

	var lastErr error
	for !ticker.IsDone() {
		ch := ticker.Next()
		if ch == nil {
			break
		}

		endpoint := ch.GetEndpoint()
		secret := ch.GetRandomSecret()
		uri := fmt.Sprintf("%s/v1/videos/%s/content", endpoint, id)

		headers := map[string]string{
			"Authorization": fmt.Sprintf("Bearer %s", secret),
		}

		data, err := utils.HttpRaw(uri, http.MethodGet, headers, nil, []globals.ProxyConfig{ch.GetProxy()})
		if err != nil || data == nil {
			lastErr = err
			continue
		}

		contentType := "video/mp4"
		c.Data(http.StatusOK, contentType, data)
		return
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("failed to fetch video content")
	}
	sendErrorResponse(c, lastErr)
}
