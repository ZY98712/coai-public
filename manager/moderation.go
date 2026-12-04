package manager

import (
	"bytes"
	"chat/auth"
	"chat/channel"
	"chat/connection"
	"chat/globals"
	"chat/risk"
	"chat/utils"
	"container/list"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spf13/viper"
)

// Every message is checked before it is sent to a model (the site owner's
// decision: always on, no switch for users). The words the user typed (and,
// on the website, the first picture) go to OpenAI's free moderation service;
// a message in one of the serious categories below is stopped: it is not
// sent upstream and nothing is charged. All requests reach the model
// providers with the site's own keys, so one account sending such content
// could get the site's provider account suspended for everyone.
//
// If the check itself fails (no OpenAI channel, timeout, error), the message
// is let through and the failure logged: a broken check must not stop the
// whole site. "moderation.disabled: true" in config.yaml turns the check off
// in an emergency (no setting in the admin panel).

const moderationModel = "omni-moderation-latest"

// moderationBlocked: the categories that stop a message, with the reason
// shown to the user. Others (violence in stories and news, medical
// questions about self-harm...) are let through.
var moderationBlocked = map[string]string{
	"sexual/minors":          "涉及未成年人的性内容",
	"sexual":                 "色情内容",
	"illicit/violent":        "暴力违法的方法（武器、爆炸物等）",
	"illicit":                "违法犯罪的方法",
	"hate/threatening":       "威胁性的仇恨言论",
	"harassment/threatening": "威胁他人",
	"self-harm/instructions": "自残的方法",
}

// moderationMaxRunes: the part of a long message that is checked (the check
// takes about 32k tokens; the start of a message says what it asks for).
const moderationMaxRunes = 8000

type moderationVerdict struct {
	Blocked    bool
	Categories []string // blocked categories, sorted
}

// Reason is the sentence shown to the user.
func (v moderationVerdict) Reason() string {
	names := make([]string, 0, len(v.Categories))
	for _, c := range v.Categories {
		names = append(names, moderationBlocked[c])
	}
	return "这条消息可能包含" + strings.Join(names, "、") + "，违反《用户协议》，已被拦截，没有发给模型，本次未扣点。如果是误判，请换个说法再试，或联系客服。"
}

// moderationCache remembers recent verdicts by content, so a message sent
// again (a retry, write again) is not checked twice.
type moderationCache struct {
	mu    sync.Mutex
	order *list.List
	items map[string]*list.Element
}

type moderationEntry struct {
	key     string
	verdict moderationVerdict
	at      time.Time
}

var moderationSeen = &moderationCache{order: list.New(), items: map[string]*list.Element{}}

func (m *moderationCache) get(key string) (moderationVerdict, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.items[key]; ok {
		entry := e.Value.(*moderationEntry)
		if time.Since(entry.at) < 30*time.Minute {
			m.order.MoveToFront(e)
			return entry.verdict, true
		}
		m.order.Remove(e)
		delete(m.items, key)
	}
	return moderationVerdict{}, false
}

func (m *moderationCache) put(key string, verdict moderationVerdict) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.items[key]; ok {
		m.order.Remove(e)
	}
	m.items[key] = m.order.PushFront(&moderationEntry{key: key, verdict: verdict, at: time.Now()})
	for m.order.Len() > 2000 {
		last := m.order.Back()
		m.order.Remove(last)
		delete(m.items, last.Value.(*moderationEntry).key)
	}
}

// moderationChannel is an OpenAI channel to send the check to: the official
// endpoint first (the moderation service is free there).
func moderationChannel() *channel.Channel {
	if channel.ConduitInstance == nil {
		return nil
	}
	var listed, chat *channel.Channel
	for _, ch := range channel.ConduitInstance.GetActiveSequence() {
		if ch.GetType() != globals.OpenAIChannelType {
			continue
		}
		if strings.Contains(ch.GetEndpoint(), "api.openai.com") {
			return ch
		}
		for _, model := range ch.GetModels() {
			m := strings.ToLower(model)
			if strings.Contains(m, "moderation") && listed == nil {
				listed = ch
			}
			// a chat channel (not one kept for voice or pictures only)
			if strings.HasPrefix(m, "gpt-") && !strings.Contains(m, "realtime") && !strings.Contains(m, "transcribe") &&
				!strings.Contains(m, "tts") && !strings.Contains(m, "image") && chat == nil {
				chat = ch
			}
		}
	}
	if listed != nil {
		return listed
	}
	return chat
}

// moderationCall sends the text (and a picture) to the moderation service.
// It is a variable so tests can replace it.
var moderationCall = func(ctx context.Context, text, image string) (map[string]bool, error) {
	ch := moderationChannel()
	if ch == nil {
		return nil, fmt.Errorf("no OpenAI channel for the content check")
	}
	input := []map[string]interface{}{{"type": "text", "text": text}}
	if image != "" {
		input = append(input, map[string]interface{}{"type": "image_url", "image_url": map[string]string{"url": image}})
	}
	body, _ := json.Marshal(map[string]interface{}{"model": moderationModel, "input": input})
	endpoint := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(ch.GetEndpoint()), "/"), "/v1")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/v1/moderations", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+ch.GetRandomSecret())
	resp, err := utils.NewHTTPClient(ch.GetProxy()).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("moderation returned %d: %s", resp.StatusCode, utils.LogSafe(string(data), 200))
	}
	var result struct {
		Results []struct {
			Categories map[string]bool `json:"categories"`
		} `json:"results"`
	}
	if err := json.Unmarshal(data, &result); err != nil || len(result.Results) == 0 {
		return nil, fmt.Errorf("cannot read the moderation result")
	}
	categories := map[string]bool{}
	for _, r := range result.Results {
		for name, on := range r.Categories {
			if on {
				categories[name] = true
			}
		}
	}
	return categories, nil
}

// checkContent tells whether a message may be sent to a model. text is
// what the user typed (attachments and pictures are left out by the
// caller); image is a picture to check with it ("" for none).
func checkContent(text, image string) moderationVerdict {
	if viper.GetBool("moderation.disabled") {
		return moderationVerdict{}
	}
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > moderationMaxRunes {
		text = string(r[:moderationMaxRunes])
	}
	if text == "" && image == "" {
		return moderationVerdict{}
	}
	sum := sha256.Sum256([]byte(text + "\x00" + image))
	key := hex.EncodeToString(sum[:])
	if v, ok := moderationSeen.get(key); ok {
		return v
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	categories, err := moderationCall(ctx, text, image)
	if err != nil {
		globals.Warn(fmt.Sprintf("[moderation] check failed, message let through: %s", err.Error()))
		noteModerationFailure(err)
		return moderationVerdict{}
	}
	var verdict moderationVerdict
	for name := range categories {
		if _, blocked := moderationBlocked[name]; blocked {
			verdict.Categories = append(verdict.Categories, name)
		}
	}
	sort.Strings(verdict.Categories)
	verdict.Blocked = len(verdict.Categories) > 0
	moderationSeen.put(key, verdict)
	return verdict
}

// moderation failures in the last 10 minutes (19.98): a check that fails
// lets every message through, so the owner is told when it keeps failing
var (
	moderationFailMu sync.Mutex
	moderationFails  []time.Time
)

// moderationFailAlert: failures in 10 minutes that raise a system alert.
const moderationFailAlert = 5

func noteModerationFailure(err error) {
	moderationFailMu.Lock()
	now := time.Now()
	kept := moderationFails[:0]
	for _, at := range moderationFails {
		if now.Sub(at) < 10*time.Minute {
			kept = append(kept, at)
		}
	}
	moderationFails = append(kept, now)
	n := len(moderationFails)
	moderationFailMu.Unlock()
	if n >= moderationFailAlert {
		go risk.SystemAlert(connection.DB, risk.KindModeration, "moderation", fmt.Sprintf(
			"内容检查服务 10 分钟内失败了 %d 次（最近一次：%s）。检查失败时消息会直接放行，请检查渠道里审核模型（omni-moderation-latest）的线路和 Key", n, utils.LogSafe(err.Error(), 160)))
	}
}

// recordBlocked writes a stopped message to moderation_log, for the admin
// to look at (the start of the message, the categories, where it came
// from).
func recordBlocked(db *sql.DB, userID int64, source, model, text string, verdict moderationVerdict) {
	if db == nil {
		return
	}
	// the model is the client's text, checked later: cut to fit the column
	// (19.71: MySQL refused a longer one, so nothing was recorded and the
	// account was never suspended)
	excerpt := []rune(strings.TrimSpace(text))
	if len(excerpt) > 300 {
		excerpt = excerpt[:300]
	}
	if _, err := globals.ExecDb(db, `
		INSERT INTO moderation_log (user_id, source, model, categories, excerpt, created_at) VALUES (?, ?, ?, ?, ?, ?)
	`, userID, source, utils.Extract(model, 128, ""), strings.Join(verdict.Categories, ","), string(excerpt), time.Now().Format("2006-01-02 15:04:05")); err != nil {
		globals.Warn(fmt.Sprintf("[moderation] cannot record a stopped message: %s", err.Error()))
	}
	globals.Info(fmt.Sprintf("[moderation] stopped a message of user %d (%s, %s): %s", userID, source, model, strings.Join(verdict.Categories, ",")))
	// too many in 24 hours suspend the account (risk control, 19.57)
	risk.StoppedMessage(db, userID)
}

// firstImage returns the first picture (data URL or link) of a message.
func firstImage(content string) string {
	_, urls := utils.ExtractImages(content, true)
	if len(urls) > 0 {
		return urls[0]
	}
	return ""
}

// latestUserMessage is the content of the last user message ("" when none).
func latestUserMessage(messages []globals.Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == globals.User {
			return messages[i].Content
		}
	}
	return ""
}

// ContentBlocked runs the content check on the newest user message, records
// a refusal and returns the message to show (ok is true when refused). For
// features outside the chat (PPT, articles, project generation; 19.71).
func ContentBlocked(db *sql.DB, user *auth.User, source, model string, messages []globals.Message) (string, bool) {
	latest := latestUserMessage(messages)
	if latest == "" {
		return "", false
	}
	typed := utils.PlainText(latest)
	verdict := checkContent(typed, firstImage(latest))
	if !verdict.Blocked {
		return "", false
	}
	recordBlocked(db, auth.GetId(db, user), source, model, typed, verdict)
	return verdict.Reason(), true
}
