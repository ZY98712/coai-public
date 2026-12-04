package manager

import (
	adaptercommon "chat/adapter/common"
	"chat/adapter/openai"
	"chat/admin"
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/go-redis/redis/v8"
)

// Background video jobs for /v1/videos, like OpenAI's Videos API: POST
// returns a queued job at once, GET /v1/videos/{id} reports its status and
// progress, and /v1/videos/{id}/content downloads the finished video. The
// job, its upstream id and the points held are stored in video_job, so
// after a restart a started job is followed to the end (and billed) and a
// job that never reached the upstream returns its hold.

const (
	videoQueued     = "queued"
	videoInProgress = "in_progress"
	videoCompleted  = "completed"
	videoFailed     = "failed"
	jobTimeLayout   = "2006-01-02 15:04:05"
)

type videoJob struct {
	ID          string
	UserID      int64
	TokenID     int64
	Model       string
	Prompt      string
	Seconds     int
	Resolution  string
	Aspect      string
	Status      string
	Progress    int
	UpstreamID  string
	Reserved    float32
	Quota       float32
	Error       string
	CreatedAt   time.Time
	CompletedAt *time.Time
}

func newVideoJobID() string {
	buf := make([]byte, 12)
	_, _ = rand.Read(buf)
	return "video_" + hex.EncodeToString(buf)
}

func pre(query string) string { return globals.PreflightSql(query) }

func insertVideoJob(db *sql.DB, j *videoJob) error {
	_, err := db.Exec(pre(`INSERT INTO video_job (id, user_id, token_id, model, prompt, seconds, resolution, aspect, status, reserved, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		j.ID, j.UserID, j.TokenID, j.Model, j.Prompt, j.Seconds, j.Resolution, j.Aspect, videoQueued, j.Reserved, j.CreatedAt.Format(jobTimeLayout))
	return err
}

const videoJobColumns = `id, user_id, token_id, model, prompt, seconds, resolution, aspect, status, progress, upstream_id, reserved, quota, error, created_at, completed_at`

func scanVideoJob(row interface{ Scan(...interface{}) error }) (*videoJob, error) {
	var j videoJob
	var prompt, created, completed sql.NullString
	if err := row.Scan(&j.ID, &j.UserID, &j.TokenID, &j.Model, &prompt, &j.Seconds, &j.Resolution, &j.Aspect,
		&j.Status, &j.Progress, &j.UpstreamID, &j.Reserved, &j.Quota, &j.Error, &created, &completed); err != nil {
		return nil, err
	}
	j.Prompt = prompt.String
	j.CreatedAt = parseJobTime(created)
	if completed.Valid && completed.String != "" {
		t := parseJobTime(completed)
		j.CompletedAt = &t
	}
	return &j, nil
}

func parseJobTime(v sql.NullString) time.Time {
	for _, layout := range []string{jobTimeLayout, time.RFC3339, "2006-01-02T15:04:05Z07:00"} {
		if t, err := time.ParseInLocation(layout, v.String, time.Local); err == nil {
			return t
		}
	}
	return time.Time{}
}

func getVideoJob(db *sql.DB, id string, userID int64) (*videoJob, error) {
	return scanVideoJob(db.QueryRow(pre(`SELECT `+videoJobColumns+` FROM video_job WHERE id = ? AND user_id = ?`), id, userID))
}

func updateVideoJob(db *sql.DB, id, query string, args ...interface{}) {
	if _, err := db.Exec(pre(`UPDATE video_job SET `+query+` WHERE id = ?`), append(args, id)...); err != nil {
		globals.Warn(fmt.Sprintf("[video] cannot update job %s: %s", id, err.Error()))
	}
}

func finishVideoJob(db *sql.DB, j *videoJob, status string, quota float32, reason string) {
	if len([]rune(reason)) > 250 {
		reason = string([]rune(reason)[:250])
	}
	progress := j.Progress
	if status == videoCompleted {
		progress = 100
	}
	updateVideoJob(db, j.ID, `status = ?, progress = ?, quota = ?, error = ?, completed_at = ?`,
		status, progress, quota, reason, time.Now().Format(jobTimeLayout))
}

// jobHook records progress and keeps the result (with its cost) in buffer.
func jobHook(db *sql.DB, j *videoJob, buffer *utils.Buffer) globals.Hook {
	last := -1
	return func(data *globals.Chunk) error {
		if data == nil {
			return nil
		}
		content := strings.TrimSpace(data.Content)
		if strings.HasPrefix(content, "{") {
			buffer.WriteChunk(data)
			return nil
		}
		if n, err := strconv.Atoi(content); err == nil && n > last && n < 100 {
			last = n
			updateVideoJob(db, j.ID, `status = ?, progress = ?`, videoInProgress, n)
		}
		return nil
	}
}

func videoJobProps(j *videoJob, image *string) *adaptercommon.VideoProps {
	seconds := strconv.Itoa(j.Seconds)
	resolution, aspect := j.Resolution, j.Aspect
	return adaptercommon.CreateVideoProps(&adaptercommon.VideoProps{
		Model: j.Model, Prompt: j.Prompt, InputReference: image,
		Seconds: &seconds, Resolution: &resolution, AspectRatio: &aspect,
		OwnerID: j.UserID, JobID: j.ID,
	})
}

// settleVideoJob charges the finished video against its hold and logs it.
func settleVideoJob(db *sql.DB, j *videoJob, buffer *utils.Buffer, reservation *auth.QuotaReservation) float32 {
	cost := buffer.GetQuota()
	var quota float32 // what the balance paid (never below 0, 19.70)
	if reservation != nil {
		if reservation.Settle(db, cost) {
			quota = reservation.Charged()
			recordOverdraft(db, j.UserID, j.Model, cost, quota)
		}
	} else if cost > 0 {
		quota = (&auth.User{ID: j.UserID}).UseQuotaUpTo(db, cost)
		recordOverdraft(db, j.UserID, j.Model, cost, quota)
	}
	auth.RecordUsage(db, auth.UsageEntry{
		UserID: j.UserID, TokenID: j.TokenID, Agent: "api", Model: j.Model,
		InputTokens: buffer.CountInputToken(), OutputTokens: buffer.CountOutputToken(false),
		Quota: quota, UsageSource: buffer.UsageSource(),
	})
	globals.Info(fmt.Sprintf("[billing] model=%s usage_source=%s video_job=%s quota=%g", j.Model, buffer.UsageSource(), j.ID, quota))
	return quota
}

// runVideoJob makes the video in the background. With upstreamID set it
// follows a job started before a restart instead of starting one.
func runVideoJob(db *sql.DB, cache *redis.Client, j *videoJob, image *string, group string, reservation *auth.QuotaReservation, upstreamID string) {
	defer func() {
		if r := recover(); r != nil {
			globals.Warn(fmt.Sprintf("[video] job %s panicked: %v\n%s", j.ID, r, debug.Stack()))
			reservation.Release(db)
			finishVideoJob(db, j, videoFailed, 0, "internal error")
		}
	}()

	buffer := utils.NewBuffer(j.Model, []globals.Message{{Role: globals.User, Content: j.Prompt}}, channel.ChargeInstance.GetCharge(j.Model))
	props := videoJobProps(j, image)
	props.User = strconv.FormatInt(j.UserID, 10)
	hook := jobHook(db, j, buffer)

	var err error
	if upstreamID == "" {
		props.OnStarted = func(id string) error {
			j.UpstreamID = id
			updateVideoJob(db, j.ID, `status = ?, upstream_id = ?`, videoInProgress, id)
			updateVideoJob(db, j.ID, `upstream_channel = ?`, fmt.Sprintf("%d:%s", props.ChannelID, props.UpstreamKey))
			return nil
		}
		_, err = channel.NewVideoRequestWithCache(cache, buffer, group, props, hook)
	} else {
		var where string
		_ = globals.QueryRowDb(db, `SELECT upstream_channel FROM video_job WHERE id = ?`, j.ID).Scan(&where)
		err = resumeUpstream(group, props, upstreamID, where, hook)
	}
	admin.AnalyseRequest(j.Model, buffer, err)

	if err == nil && buffer.IsEmpty() {
		err = errors.New("no video was returned")
	}
	if err != nil {
		globals.Warn(fmt.Sprintf("[video] job %s failed: %s", j.ID, err.Error()))
		if j.UpstreamID != "" {
			// the provider started making it: probably paid, not charged
			auth.RecordLoss(db, auth.LossEntry{UserID: j.UserID, Model: j.Model, Kind: auth.LossVideo, Points: j.Reserved})
		}
		reservation.Release(db)
		finishVideoJob(db, j, videoFailed, 0, err.Error())
		return
	}
	quota := settleVideoJob(db, j, buffer, reservation)
	finishVideoJob(db, j, videoCompleted, quota, "")
}

// resumeUpstream follows an xAI job through the channel and key that
// started it (where: "<channel id>:<key fingerprint>", 19.71: any channel
// serving the model was used, and another key does not find the job);
// without a match, through a channel serving the model.
func resumeUpstream(group string, props *adaptercommon.VideoProps, upstreamID, where string, hook globals.Hook) error {
	ticker := channel.ConduitInstance.GetTicker(props.Model, group)
	if ticker == nil || ticker.IsEmpty() {
		return fmt.Errorf("cannot find channel for model %s", props.Model)
	}
	wantID, wantKey := -1, ""
	if i := strings.Index(where, ":"); i > 0 {
		if n, err := strconv.Atoi(where[:i]); err == nil {
			wantID, wantKey = n, where[i+1:]
		}
	}
	var first *channel.Channel
	for !ticker.IsDone() {
		ch := ticker.Next()
		if ch == nil {
			continue
		}
		if first == nil {
			first = ch
		}
		if ch.GetId() != wantID {
			continue
		}
		for _, key := range strings.Split(ch.GetSecret(), "\n") {
			if key = strings.TrimSpace(key); key != "" && utils.KeyFingerprint(key) == wantKey {
				props.Proxy = ch.GetProxy()
				return openai.NewChatInstance(ch.GetEndpoint(), key).ResumeXAIVideo(props, upstreamID, hook)
			}
		}
	}
	if first == nil {
		return fmt.Errorf("cannot find channel for model %s", props.Model)
	}
	props.Proxy = first.GetProxy()
	return openai.NewChatInstance(first.GetEndpoint(), first.GetRandomSecret()).ResumeXAIVideo(props, upstreamID, hook)
}

// ResumeVideoJobs is called at startup: started jobs are followed to the
// end, jobs that never reached the upstream return their hold.
func ResumeVideoJobs(db *sql.DB, cache *redis.Client) {
	if db == nil {
		return
	}
	rows, err := db.Query(pre(`SELECT `+videoJobColumns+` FROM video_job WHERE status = ? OR status = ?`), videoQueued, videoInProgress)
	if err != nil {
		globals.Warn(fmt.Sprintf("[video] cannot list unfinished jobs: %s", err.Error()))
		return
	}
	var jobs []*videoJob
	for rows.Next() {
		if j, err := scanVideoJob(rows); err == nil {
			jobs = append(jobs, j)
		}
	}
	_ = rows.Close()

	for _, j := range jobs {
		reservation := auth.RestoreReservation(j.UserID, j.TokenID, j.Reserved)
		if j.UpstreamID == "" {
			reservation.Release(db)
			finishVideoJob(db, j, videoFailed, 0, "interrupted by a server restart before it started; the points held were returned")
			continue
		}
		globals.Info(fmt.Sprintf("[video] resuming job %s (upstream %s)", j.ID, j.UpstreamID))
		group := auth.GetGroup(db, &auth.User{ID: j.UserID})
		go runVideoJob(db, cache, j, nil, group, reservation, j.UpstreamID)
	}
}
