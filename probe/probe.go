// Package probe checks the upstream lines on a schedule (19.80, turned on
// by the site owner in the admin panel; off by default): every few minutes
// each active channel answers one tiny request with its cheapest chat model,
// so a broken line (expired key, empty balance, provider down) shows up
// before users run into it. The cost is the site's (recorded as a loss of
// kind "probe", visible in the margin report); a line failing twice in a
// row raises a system alert.
package probe

import (
	"chat/adapter"
	adaptercommon "chat/adapter/common"
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/monitor"
	"chat/risk"
	"chat/utils"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spf13/viper"
)

// Config is the "probe" section of config.yaml.
type Config struct {
	Enabled  bool `json:"enabled"`
	Interval int  `json:"interval"` // minutes
}

const (
	defaultInterval = 30
	minInterval     = 5
	maxInterval     = 1440
)

// Current returns the settings with the defaults filled in.
func Current() Config {
	c := Config{Enabled: viper.GetBool("probe.enabled"), Interval: viper.GetInt("probe.interval")}
	if c.Interval <= 0 {
		c.Interval = defaultInterval
	}
	return c
}

// Save stores the settings.
func Save(c Config) error {
	if c.Interval < minInterval || c.Interval > maxInterval {
		return fmt.Errorf("间隔要在 %d 到 %d 分钟之间", minInterval, maxInterval)
	}
	return utils.SaveConfig("probe", map[string]interface{}{"enabled": c.Enabled, "interval": c.Interval})
}

// Result is the last check of one channel.
type Result struct {
	Channel   string `json:"channel"`
	Model     string `json:"model"`
	Ok        bool   `json:"ok"`
	LatencyMs int64  `json:"latency_ms"`
	At        string `json:"at"`
	Error     string `json:"error"`
	Fails     int    `json:"fails"` // failed checks in a row
}

var (
	mu       sync.Mutex
	results  = map[string]*Result{}
	lastRun  time.Time
	running  bool
	notChat  = regexp.MustCompile(`(?i)image|imagine|video|sora|veo|dall|tts|speech|whisper|transcribe|audio|realtime|embedding|moderation|rerank|search-preview`)
	probeMsg = []globals.Message{{Role: globals.User, Content: "ping"}}
)

// pickModel chooses the channel's cheapest chat model (by the site's
// prices); "" when it has none.
func pickModel(ch *channel.Channel) string {
	type option struct {
		model     string
		price     float32
		reasoning bool // a model that thinks may spend more tokens: chosen last
	}
	var options []option
	for _, model := range ch.GetModels() {
		if notChat.MatchString(model) || globals.CheckRetiredModel(model) != nil {
			continue
		}
		charge := channel.ChargeInstance.GetCharge(model)
		price := charge.GetInput() + charge.GetOutput()
		if charge.IsUnsetType() || price <= 0 {
			price = 1e9 // models without a price last
		}
		options = append(options, option{model, price, globals.IsReasoningModel(model)})
	}
	if len(options) == 0 {
		return ""
	}
	sort.SliceStable(options, func(i, j int) bool {
		if options[i].reasoning != options[j].reasoning {
			return !options[i].reasoning
		}
		return options[i].price < options[j].price
	})
	return options[0].model
}

// checkChannel sends one tiny request through a channel.
func checkChannel(db *sql.DB, ch *channel.Channel) *Result {
	r := &Result{Channel: ch.GetName(), At: time.Now().Format("2006-01-02 15:04:05")}
	model := pickModel(ch)
	r.Model = model
	if model == "" {
		r.Ok = true
		r.Error = "没有可体检的聊天模型，已跳过"
		return r
	}
	limit := 16
	props := &adaptercommon.ChatProps{OriginalModel: model, Message: probeMsg, MaxTokens: &limit}
	if globals.IsReasoningModel(model) {
		limit = 16 + 4096 // room for the little thinking it still does
		none := "none"
		props.ReasoningEffort = &none
	}
	buffer := utils.NewBuffer(model, probeMsg, channel.ChargeInstance.GetCharge(model))
	start := time.Now()
	err := adapter.NewChatRequest(ch, adaptercommon.CreateChatProps(props, buffer), func(c *globals.Chunk) error {
		buffer.WriteChunk(c)
		return nil
	})
	r.LatencyMs = time.Since(start).Milliseconds()
	monitor.RecordProbe(ch.GetName(), err)
	if err != nil {
		r.Error = utils.LogSafe(ch.ProcessError(err).Error(), 300)
	} else {
		r.Ok = true
	}
	// what the provider billed is the site's cost
	auth.RecordLoss(db, auth.LossEntry{UserID: 0, Model: model, Kind: auth.LossProbe,
		InputTokens: buffer.CountInputToken(), OutputTokens: buffer.CountOutputToken(false), Points: buffer.GetQuota()})
	return r
}

// RunOnce checks every active channel now and returns the results.
func RunOnce(db *sql.DB) []Result {
	mu.Lock()
	if running {
		mu.Unlock()
		return Results()
	}
	running = true
	lastRun = time.Now()
	mu.Unlock()
	defer func() {
		mu.Lock()
		running = false
		mu.Unlock()
	}()

	for _, ch := range channel.ConduitInstance.GetActiveSequence() {
		r := checkChannel(db, ch)
		mu.Lock()
		if prev, ok := results[r.Channel]; ok && !r.Ok {
			r.Fails = prev.Fails + 1
		} else if !r.Ok {
			r.Fails = 1
		}
		results[r.Channel] = r
		mu.Unlock()
		if r.Fails >= 2 {
			risk.SystemAlert(db, risk.KindUpstream, r.Channel, fmt.Sprintf(
				"线路体检：渠道“%s”连续 %d 次体检失败（模型 %s）：%s。用户的请求会自动换到其他线路；请检查这个渠道的密钥、余额或服务商状态",
				r.Channel, r.Fails, r.Model, r.Error))
		}
		globals.Info(fmt.Sprintf("[probe] %s (%s): ok=%v %dms %s", r.Channel, r.Model, r.Ok, r.LatencyMs, r.Error))
	}
	return Results()
}

// Results lists the last check of each channel (failing ones first).
func Results() []Result {
	mu.Lock()
	defer mu.Unlock()
	out := make([]Result, 0, len(results))
	active := map[string]bool{}
	for _, ch := range channel.ConduitInstance.GetActiveSequence() {
		active[ch.GetName()] = true
	}
	for name, r := range results {
		if active[name] {
			out = append(out, *r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Ok != out[j].Ok {
			return !out[i].Ok
		}
		return strings.Compare(out[i].Channel, out[j].Channel) < 0
	})
	return out
}

// LastRun is when the last round started ("" before the first).
func LastRun() string {
	mu.Lock()
	defer mu.Unlock()
	if lastRun.IsZero() {
		return ""
	}
	return lastRun.Format("2006-01-02 15:04:05")
}

// Cost is what the checks cost in the last 24 hours (points).
func Cost(db *sql.DB) float64 {
	var points float64
	_ = globals.QueryRowDb(db, `SELECT COALESCE(SUM(points), 0) FROM usage_loss WHERE kind = ? AND created_at >= ?`,
		auth.LossProbe, time.Now().Add(-24*time.Hour).Format("2006-01-02 15:04:05")).Scan(&points)
	return points
}

// Run checks the lines on the configured schedule while it is turned on.
func Run(db *sql.DB) {
	if db == nil {
		return
	}
	time.Sleep(2 * time.Minute)
	for {
		c := Current()
		mu.Lock()
		due := c.Enabled && time.Since(lastRun) >= time.Duration(c.Interval)*time.Minute
		mu.Unlock()
		if due {
			RunOnce(db)
		}
		time.Sleep(time.Minute)
	}
}
