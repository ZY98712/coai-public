package manager

import (
	"bytes"
	adaptercommon "chat/adapter/common"
	"chat/admin"
	"chat/auth"
	"chat/channel"
	"chat/globals"
	"chat/manager/conversation"
	"chat/memory"
	"chat/utils"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Long memory for the website chat, on top of the notes users dictate:
//
//   A. automatic notes: after a turn in which the user says something about
//      themselves ("我是…", "我在做…", "以后…") or every 5th message, a cheap
//      model picks what is worth remembering for a long time and saves it as
//      notes marked "auto" (the site pays; on unless the user turns it off);
//   B. conversation summaries: once a conversation is longer than the
//      context window, its older part is summarized by the cheap model and
//      sent along with the recent messages, so long chats keep their
//      beginning (the site pays for the summaries);
//   C. recall: users who turn it on get related exchanges from their other
//      conversations added to new messages; the embeddings (index and
//      search) are charged to them like any request.

const (
	autoNotesPerDay   = 30
	summariesPerDay   = 80
	summaryEvery      = 4    // update after this many more messages left the window
	summaryMaxInput   = 30   // at most this many messages summarized at once
	summaryMaxRunes   = 1000 // stored summary
	recallModel       = "text-embedding-3-small"
	recallDimensions  = 256
	recallKeep        = 2000 // exchanges kept per user
	recallTop         = 3
	recallMinScore    = 0.40
	recallPromptRunes = 1500
)

// ---- daily limits (in memory; reset each day) ----

var (
	dailyMu    sync.Mutex
	dailyDay   string
	dailyCount = map[string]int{}
)

func allowDaily(kind string, userID int64, limit int) bool {
	dailyMu.Lock()
	defer dailyMu.Unlock()
	today := time.Now().Format("2006-01-02")
	if today != dailyDay {
		dailyDay, dailyCount = today, map[string]int{}
	}
	key := fmt.Sprintf("%s:%d", kind, userID)
	if dailyCount[key] >= limit {
		return false
	}
	dailyCount[key]++
	return true
}

// Pictures in a message: markdown images, inline base64 data and links to
// image files.
var (
	memoryImageMarkdown = regexp.MustCompile(`!\[[^\]]*\]\((?:data:image[^)\s]*|https?://[^)\s]+)\)`)
	memoryInlineImage   = regexp.MustCompile(`data:image[/;][^\s)"'\]]*`)
	memoryImageLink     = regexp.MustCompile(`(?i)https?://\S+\.(?:png|jpe?g|gif|webp|heif|heic|bmp|svg|ico)(?:\?\S+)?`)
)

// plainForMemory turns the pictures in a message into "[图片]". The memory
// helpers only need the words: a picture's base64 cut in the middle is an
// invalid image to the model (the request fails with "invalid base64"), and
// a whole one would cost tokens for nothing.
func plainForMemory(s string) string {
	s = memoryImageMarkdown.ReplaceAllString(s, "[图片]")
	s = memoryInlineImage.ReplaceAllString(s, "[图片]")
	return memoryImageLink.ReplaceAllString(s, "[图片]")
}

// cutRunes shortens memory text to n characters, pictures replaced first so
// no image data is ever cut.
func cutRunes(s string, n int) string {
	s = strings.TrimSpace(plainForMemory(s))
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// ---- the cheap helper model (paid by the site) ----

// helperChat runs one short request on the first helper model the user's
// group can reach. It is not charged to the user.
func helperChat(db *sql.DB, user *auth.User, system, prompt string, maxTokens int) (string, error) {
	group := auth.GetGroup(db, user)
	for _, model := range memory.HelperModels() {
		if t := channel.ConduitInstance.GetTicker(model, group); t == nil || t.IsEmpty() {
			continue
		}
		messages := []globals.Message{{Role: globals.System, Content: system}, {Role: globals.User, Content: prompt}}
		buffer := utils.NewBuffer(model, messages, channel.ChargeInstance.GetCharge(model))
		// a model that thinks by default (the default helper claude-haiku-5-5
		// does) spends the limit on thinking and returns nothing: think as
		// little as possible, and leave room for the thinking it still does
		limit := maxTokens
		props := &adaptercommon.ChatProps{OriginalModel: model, Message: messages, MaxTokens: &limit}
		if globals.IsReasoningModel(model) {
			limit = maxTokens + 4096
			none := "none" // GPT-6: no reasoning; Claude: effort low
			props.ReasoningEffort = &none
		}
		err := channel.NewChatRequest(group, adaptercommon.CreateChatProps(props, buffer), func(c *globals.Chunk) error {
			buffer.WriteChunk(c)
			return nil
		})
		admin.AnalyseRequest(model, buffer, err)
		if err != nil {
			globals.Warn(fmt.Sprintf("[memory] helper model %s failed: %s", model, err.Error()))
			continue
		}
		globals.Info(fmt.Sprintf("[memory] helper %s for user %d: %d input / %d output tokens, %.4f points paid by the site",
			model, user.GetID(db), buffer.CountInputToken(), buffer.CountOutputToken(false), buffer.GetQuota()))
		recordLoss(db, user.GetID(db), auth.LossHelper, buffer)
		text := strings.TrimSpace(buffer.Read())
		if text == "" {
			// an empty answer is a failure: try the next helper model
			globals.Warn(fmt.Sprintf("[memory] helper model %s returned no text", model))
			continue
		}
		return text, nil
	}
	return "", errors.New("no helper model is available")
}

// ---- A. automatic notes ----

var selfMarkers = []string{
	"我是", "我在", "我叫", "我的", "我们公司", "我们团队", "我家", "我喜欢", "我不喜欢", "我讨厌", "我习惯",
	"我一般", "我平时", "我正在", "我最近在", "我负责", "我从事", "我做", "我住", "我想要", "我需要", "我希望",
	"以后", "今后", "每次都", "总是", "请用", "不要用", "叫我",
	"i am ", "i'm ", "my ", "i work", "i prefer", "i like", "call me", "always ", "from now on",
}

// talksAboutSelf: the message probably says something about the user.
func talksAboutSelf(text string) bool {
	lower := strings.ToLower(text)
	for _, m := range selfMarkers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

var (
	longDigits    = regexp.MustCompile(`\d{11,}`)
	sensitiveWord = regexp.MustCompile(`(?i)密码|口令|验证码|身份证|银行卡|卡号|password|passcode`)
)

const autoNotePrompt = `你负责为用户维护一份长期备忘录，让 AI 以后在新对话里也能记得这个用户。
只从“用户说的话”里提取关于用户本人、长期有效的信息：身份、职业或行业、所在城市或时区、长期偏好（语言、回答风格、格式）、正在进行的项目或长期目标、明确提出的长期要求。
不要记录：一次性的问题或任务内容、AI 的回答、闲聊、已在备忘录里的信息，以及敏感信息（密码、身份证号、银行卡号、手机号、详细住址、健康状况）。
只输出 JSON：{"notes": ["…"]}，最多 2 条，每条不超过 50 字，用用户使用的语言、第三人称或“用户……”开头；没有值得记的就输出 {"notes": []}。`

func autoRemember(db *sql.DB, user *auth.User, model string, messages []globals.Message) {
	conf := memory.GetConfig()
	if conf.Disabled || conf.AutoOff || !memory.ModelEligible(model) || len(messages) == 0 {
		return
	}
	userID := user.GetID(db)
	settings := memory.GetSettings(db, userID)
	if !settings.Enabled || !settings.Auto {
		return
	}
	var userTexts []string
	for _, m := range messages {
		if m.Role == globals.User {
			userTexts = append(userTexts, utils.PlainText(m.Content))
		}
	}
	if len(userTexts) == 0 {
		return
	}
	latest := userTexts[len(userTexts)-1]
	if utf8.RuneCountInString(strings.TrimSpace(latest)) < 4 || memory.ParseCommand(latest).Kind != memory.CommandNone {
		return
	}
	if !talksAboutSelf(latest) && len(userTexts)%5 != 0 {
		return
	}
	if !allowDaily("auto", userID, autoNotesPerDay) {
		return
	}

	notes, err := memory.List(db, userID, 0)
	if err != nil {
		return
	}
	var prompt strings.Builder
	prompt.WriteString("已有备忘录：")
	if len(notes) == 0 {
		prompt.WriteString("（无）")
	}
	for _, n := range notes {
		prompt.WriteString("\n- " + n.Content)
	}
	prompt.WriteString("\n\n用户最近说的话：")
	start := len(userTexts) - 3
	if start < 0 {
		start = 0
	}
	for _, t := range userTexts[start:] {
		prompt.WriteString("\n- " + cutRunes(t, 600))
	}

	reply, err := helperChat(db, user, autoNotePrompt, prompt.String(), 300)
	if err != nil {
		return
	}
	for _, note := range parseAutoNotes(reply) {
		if _, err := memory.AddAuto(db, userID, 0, note); err == nil {
			globals.Info(fmt.Sprintf("[memory] user %d: automatic note saved", userID))
		}
	}
}

// parseAutoNotes reads {"notes": [...]} from the helper's reply and drops
// empty, overlong or sensitive notes.
func parseAutoNotes(reply string) []string {
	start, end := strings.Index(reply, "{"), strings.LastIndex(reply, "}")
	if start < 0 || end <= start {
		return nil
	}
	var parsed struct {
		Notes []string `json:"notes"`
	}
	if json.Unmarshal([]byte(reply[start:end+1]), &parsed) != nil {
		return nil
	}
	var result []string
	for _, n := range parsed.Notes {
		n = memory.CleanNote(n)
		if utf8.RuneCountInString(n) < 2 || longDigits.MatchString(n) || sensitiveWord.MatchString(n) {
			continue
		}
		result = append(result, cutRunes(n, 80))
		if len(result) == 2 {
			break
		}
	}
	return result
}

// ---- B. conversation summaries ----

const summaryPrompt = `你负责压缩一段对话的较早部分，供 AI 在后续对话中参考。
在“之前的摘要”基础上，把“新的对话内容”合并进去，输出一份新的完整摘要：保留用户的目标和要求、已经确定的事实和结论、重要的名称、数字、代码或文件要点，以及还没解决的问题。
用简洁的中文（或对话使用的语言）写，不超过 400 字，不要编造，不要加开场白。`

// summaryWindow is how many recent messages a request carries (0: summaries
// do not apply).
func summaryWindow(instance *conversation.Conversation) int {
	window := instance.GetContextLength()
	if window <= 1 {
		return 0 // context turned off
	}
	return window
}

func summaryApplies(user *auth.User, model string, conversationID int64) bool {
	conf := memory.GetConfig()
	return user != nil && conversationID > 0 && !conf.Disabled && !conf.SummaryOff && memory.ModelEligible(model)
}

// summaryPromptFor returns the text added to a request: the summary of the
// messages that left the window, plus those not summarized yet word for
// word ("" when there is nothing to add). history holds every message of
// the request, the latest user message last.
func summaryPromptFor(db *sql.DB, user *auth.User, model string, conversationID int64, history []globals.Message, window int) string {
	if window == 0 || !summaryApplies(user, model, conversationID) {
		return ""
	}
	dropped := len(history) - window
	if dropped <= 0 {
		return ""
	}
	s := conversation.LoadSummary(db, user.GetID(db), conversationID)
	if s == nil || s.Upto > dropped || !s.Valid(history) {
		return ""
	}
	var b strings.Builder
	b.WriteString("[较早对话的摘要] 这段对话较早的部分已经超出上下文，下面是它的摘要，请据此保持前后连贯：\n")
	b.WriteString(s.Text)
	if s.Upto < dropped {
		b.WriteString("\n\n摘要之后、最近消息之前的几条原文：")
		for _, m := range history[s.Upto:dropped] {
			b.WriteString("\n" + roleName(m.Role) + "：" + cutRunes(utils.PlainText(m.Content), 600))
		}
	}
	return b.String()
}

func roleName(role string) string {
	switch role {
	case globals.User:
		return "用户"
	case globals.Assistant:
		return "AI"
	}
	return role
}

// updateSummary runs after a turn: once summaryEvery more messages have
// left the window (counting the user's next message), the summary is
// extended to cover them.
func updateSummary(db *sql.DB, user *auth.User, model string, conversationID int64, history []globals.Message, window int) {
	if window == 0 || !summaryApplies(user, model, conversationID) {
		return
	}
	upto := len(history) + 1 - window // the next request carries this many fewer
	if upto < summaryEvery {
		return
	}
	userID := user.GetID(db)
	previous := ""
	start := 0
	if s := conversation.LoadSummary(db, userID, conversationID); s != nil && s.Upto <= upto && s.Valid(history) {
		if upto-s.Upto < summaryEvery {
			return
		}
		previous, start = s.Text, s.Upto
	}
	if upto-start > summaryMaxInput {
		start = upto - summaryMaxInput
	}
	if !allowDaily("summary", userID, summariesPerDay) {
		return
	}
	var prompt strings.Builder
	prompt.WriteString("之前的摘要：")
	if previous == "" {
		prompt.WriteString("（无）")
	} else {
		prompt.WriteString(previous)
	}
	prompt.WriteString("\n\n新的对话内容：")
	for _, m := range history[start:upto] {
		if m.Role == globals.System {
			continue
		}
		prompt.WriteString("\n" + roleName(m.Role) + "：" + cutRunes(utils.PlainText(m.Content), 1200))
	}
	text, err := helperChat(db, user, summaryPrompt, prompt.String(), 700)
	if err != nil || strings.TrimSpace(text) == "" {
		return
	}
	if err := conversation.SaveSummary(db, userID, conversationID, conversation.Summary{
		Upto: upto, Covered: conversation.CoveredHash(history[:upto]), Text: cutRunes(text, summaryMaxRunes),
	}); err != nil {
		globals.Warn(fmt.Sprintf("[memory] cannot save the summary of conversation %d: %s", conversationID, err))
	}
}

// ---- C. recall (billed to the user) ----

func recallApplies(db *sql.DB, user *auth.User, model string) bool {
	conf := memory.GetConfig()
	if user == nil || conf.Disabled || conf.RecallOff || !memory.ModelEligible(model) {
		return false
	}
	s := memory.GetSettings(db, user.GetID(db))
	return s.Enabled && s.Recall
}

// embed turns texts into vectors with the embedding model and charges the
// user (nothing is charged, and nil is returned, when the balance is short
// or no channel serves the model).
func embed(db *sql.DB, user *auth.User, texts []string) [][]float32 {
	vectors, _ := embedCharged(db, user, texts)
	return vectors
}

// embedCharged is embed that also returns the points it charged.
func embedCharged(db *sql.DB, user *auth.User, texts []string) ([][]float32, float32) {
	group := auth.GetGroup(db, user)
	channels := channelsOfType(recallModel, group, globals.OpenAIChannelType)
	if len(channels) == 0 || len(texts) == 0 {
		return nil, 0
	}
	price, _ := utils.EmbeddingUSDPerMillion(recallModel)
	estimate := 0
	for _, t := range texts {
		estimate += len(t)/3 + 1
	}
	if user.GetQuota(db) < utils.PointsForUSD(float64(estimate)*price/1e6) {
		return nil, 0
	}
	ch := channels[0]
	body, _ := json.Marshal(map[string]interface{}{"model": ch.GetModelReflect(recallModel), "input": texts, "dimensions": recallDimensions})
	endpoint := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(ch.GetEndpoint()), "/"), "/v1")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/v1/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, 0
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+ch.GetRandomSecret())
	resp, err := utils.NewHTTPClient(ch.GetProxy()).Do(req)
	if err != nil {
		globals.Warn(fmt.Sprintf("[memory] recall embedding failed: %s", err))
		return nil, 0
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode != http.StatusOK {
		globals.Warn(fmt.Sprintf("[memory] recall embedding returned %d: %s", resp.StatusCode, utils.LogSafe(string(data), 200)))
		return nil, 0
	}
	var result struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &result) != nil || len(result.Data) != len(texts) {
		return nil, 0
	}
	tokens := result.Usage.PromptTokens
	if tokens == 0 {
		tokens = estimate
	}
	points := utils.PointsForUSD(float64(tokens) * price / 1e6)
	points = float32(math.Round(float64(points)*10000) / 10000)
	// the usage list shows what was really taken (nothing when the balance
	// could not cover it)
	charged := float32(0)
	if points > 0 && user.PayedQuota(db, points) {
		charged = points
	}
	auth.RecordUsage(db, auth.UsageEntry{UserID: user.GetID(db), Agent: "web", Model: recallModel, InputTokens: tokens, Quota: charged, UsageSource: "upstream"})
	vectors := make([][]float32, len(texts))
	for _, d := range result.Data {
		if d.Index >= 0 && d.Index < len(vectors) {
			vectors[d.Index] = d.Embedding
		}
	}
	return vectors, charged
}

func encodeVector(v []float32) []byte {
	buf := make([]byte, 4*len(v))
	for i, x := range v {
		binary.LittleEndian.PutUint32(buf[4*i:], math.Float32bits(x))
	}
	return buf
}

func decodeVector(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return v
}

func cosine(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / math.Sqrt(na*nb)
}

// recallPrompt finds the user's earlier exchanges (in other conversations)
// related to the latest message.
func recallPrompt(db *sql.DB, user *auth.User, model string, conversationID int64, latest string) string {
	if strings.TrimSpace(latest) == "" || !recallApplies(db, user, model) {
		return ""
	}
	userID := user.GetID(db)
	rows, err := globals.QueryDb(db, `SELECT content, embedding FROM conversation_chunk WHERE user_id = ? AND conversation_id <> ? ORDER BY id DESC LIMIT ?`,
		userID, conversationID, recallKeep)
	if err != nil {
		return ""
	}
	type chunk struct {
		content string
		vector  []float32
		score   float64
	}
	var chunks []chunk
	for rows.Next() {
		var c chunk
		var raw []byte
		if rows.Scan(&c.content, &raw) == nil && len(raw) > 0 {
			c.vector = decodeVector(raw)
			chunks = append(chunks, c)
		}
	}
	_ = rows.Close()
	if len(chunks) == 0 {
		return ""
	}
	vectors := embed(db, user, []string{cutRunes(utils.PlainText(latest), 500)})
	if len(vectors) != 1 || vectors[0] == nil {
		return ""
	}
	for i := range chunks {
		chunks[i].score = cosine(vectors[0], chunks[i].vector)
	}
	sort.Slice(chunks, func(i, j int) bool { return chunks[i].score > chunks[j].score })
	var b strings.Builder
	b.WriteString("[相关的历史对话] 以下是用户在其他对话里和你聊过、可能和当前问题有关的内容，需要时参考，无关就忽略：")
	used, total := 0, 0
	for _, c := range chunks {
		if used == recallTop || c.score < recallMinScore {
			break
		}
		size := utf8.RuneCountInString(c.content)
		if total+size > recallPromptRunes {
			break
		}
		b.WriteString("\n---\n" + c.content)
		used++
		total += size
	}
	if used == 0 {
		return ""
	}
	return b.String()
}

// indexExchange stores the latest question and answer for later recall.
func indexExchange(db *sql.DB, user *auth.User, model string, conversationID int64, messages []globals.Message) {
	if conversationID <= 0 || len(messages) < 2 || !recallApplies(db, user, model) {
		return
	}
	answer, question := messages[len(messages)-1], messages[len(messages)-2]
	if answer.Role != globals.Assistant || question.Role != globals.User || strings.TrimSpace(question.Content) == "" ||
		utf8.RuneCountInString(strings.TrimSpace(answer.Content)) < 2 || strings.HasPrefix(answer.Content, "请求失败") {
		return
	}
	content := "用户：" + cutRunes(utils.PlainText(question.Content), 500) + "\nAI：" + cutRunes(utils.PlainText(answer.Content), 500)
	vectors := embed(db, user, []string{content})
	if len(vectors) != 1 || vectors[0] == nil {
		return
	}
	userID := user.GetID(db)
	if !conversation.Exists(db, userID, conversationID) {
		return // deleted while it was being indexed (19.71)
	}
	if _, err := globals.ExecDb(db, `INSERT INTO conversation_chunk (user_id, conversation_id, content, embedding, created_at) VALUES (?, ?, ?, ?, ?)`,
		userID, conversationID, content, encodeVector(vectors[0]), time.Now().Format("2006-01-02 15:04:05")); err != nil {
		globals.Warn(fmt.Sprintf("[memory] cannot index an exchange: %s", err))
		return
	}
	// keep the newest recallKeep exchanges
	var cutoff int64
	if globals.QueryRowDb(db, `SELECT id FROM conversation_chunk WHERE user_id = ? ORDER BY id DESC LIMIT 1 OFFSET ?`, userID, recallKeep).Scan(&cutoff) == nil {
		_, _ = globals.ExecDb(db, `DELETE FROM conversation_chunk WHERE user_id = ? AND id <= ?`, userID, cutoff)
	}
}

// ---- after a website turn ----

// afterWebTurn runs the background memory work for a finished turn: the
// automatic notes, the summary and the recall index. history is a copy of
// the conversation including the new answer.
func afterWebTurn(db *sql.DB, user *auth.User, model string, conversationID int64, history []globals.Message, window int) {
	if user == nil || len(history) == 0 {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			globals.Warn(fmt.Sprintf("[memory] background work failed: %v", r))
		}
	}()
	autoRemember(db, user, model, history)
	updateSummary(db, user, model, conversationID, history, window)
	indexExchange(db, user, model, conversationID, history)
}
