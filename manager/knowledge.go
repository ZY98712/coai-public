package manager

import (
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

// "我的知识库": users upload documents on the website (the browser turns
// them into text with the file parser), the text is cut into chunks and
// indexed with text-embedding-3-small; with "使用知识库" on, each chat
// message brings the most related chunks, with their file names, to the
// model. The embeddings are charged to the user at the official price.

const (
	knowledgeMaxDocs     = 50
	knowledgeMaxDocChars = 300000 // about 300 pages
	knowledgeMaxChunks   = 6000   // per user
	knowledgeChunkRunes  = 800
	knowledgeOverlap     = 120
	knowledgeBatch       = 64
	knowledgeTop         = 4
	knowledgeMinScore    = 0.30
	knowledgePromptRunes = 3000
)

type KnowledgeDoc struct {
	Id        int64   `json:"id"`
	Name      string  `json:"name"`
	Chars     int     `json:"chars"`
	Chunks    int     `json:"chunks"`
	CreatedAt string  `json:"created_at"`
	Quota     float32 `json:"quota,omitempty"` // points charged for indexing
}

// chunkText cuts text into pieces of about knowledgeChunkRunes, at line
// breaks where it can, each starting with the end of the previous one.
func chunkText(text string) []string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r", ""))
	if text == "" {
		return nil
	}
	var chunks []string
	var current []rune
	flush := func() {
		if s := strings.TrimSpace(string(current)); s != "" {
			chunks = append(chunks, s)
		}
		if len(current) > knowledgeOverlap {
			current = append([]rune{}, current[len(current)-knowledgeOverlap:]...)
		} else {
			current = nil
		}
	}
	for _, line := range strings.SplitAfter(text, "\n") {
		runes := []rune(line)
		for len(runes) > 0 {
			room := knowledgeChunkRunes - len(current)
			if room <= 0 {
				flush()
				continue
			}
			if len(runes) <= room {
				current = append(current, runes...)
				break
			}
			if len(current) > knowledgeChunkRunes/2 {
				flush() // start the long line in a new chunk
				continue
			}
			current = append(current, runes[:room]...)
			runes = runes[room:]
			flush()
		}
	}
	if s := strings.TrimSpace(string(current)); s != "" && (len(chunks) == 0 || !strings.HasSuffix(chunks[len(chunks)-1], s)) {
		chunks = append(chunks, s)
	}
	return chunks
}

func websiteUser(c *gin.Context) (*auth.User, int64) {
	user := auth.GetUserByCtx(c)
	if user == nil {
		return nil, 0
	}
	if c.GetString("agent") != "token" {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "please use the website"})
		return nil, 0
	}
	return user, user.GetID(utils.GetDBFromContext(c))
}

func listKnowledge(db *sql.DB, userID int64) ([]KnowledgeDoc, error) {
	rows, err := globals.QueryDb(db, `SELECT id, name, chars, chunks, created_at FROM knowledge_doc WHERE user_id = ? ORDER BY id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	docs := []KnowledgeDoc{}
	for rows.Next() {
		var d KnowledgeDoc
		var created sql.NullString
		if err := rows.Scan(&d.Id, &d.Name, &d.Chars, &d.Chunks, &created); err != nil {
			return nil, err
		}
		d.CreatedAt = strings.Replace(strings.TrimSuffix(created.String, "Z"), "T", " ", 1)
		docs = append(docs, d)
	}
	return docs, rows.Err()
}

// addKnowledge indexes a document; the embeddings are charged to the user.
func addKnowledge(db *sql.DB, user *auth.User, name, content string) (*KnowledgeDoc, error) {
	userID := user.GetID(db)
	name = strings.TrimSpace(name)
	if name == "" {
		name = "document"
	}
	if utf8.RuneCountInString(name) > 200 {
		name = string([]rune(name)[:200])
	}
	if utf8.RuneCountInString(content) > knowledgeMaxDocChars {
		return nil, fmt.Errorf("文档太长：每份最多 %d 万字，请拆开上传", knowledgeMaxDocChars/10000)
	}
	chunks := chunkText(content)
	if len(chunks) == 0 {
		return nil, errors.New("文档里没有可用的文字")
	}
	var docs, used int
	_ = globals.QueryRowDb(db, `SELECT COUNT(*) FROM knowledge_doc WHERE user_id = ?`, userID).Scan(&docs)
	_ = globals.QueryRowDb(db, `SELECT COUNT(*) FROM knowledge_chunk WHERE user_id = ?`, userID).Scan(&used)
	if docs >= knowledgeMaxDocs {
		return nil, fmt.Errorf("知识库最多 %d 份文档，请先删掉不用的", knowledgeMaxDocs)
	}
	if used+len(chunks) > knowledgeMaxChunks {
		return nil, errors.New("知识库已满，请先删掉一些文档")
	}

	before := user.GetQuota(db)
	vectors := make([][]float32, 0, len(chunks))
	var charged float32
	// a document that cannot be indexed completely costs nothing (19.71,
	// the owner's choice): the batches already charged are given back
	failed := true
	defer func() {
		if failed && charged > 0 {
			refundKnowledge(db, user, charged)
		}
	}()
	for start := 0; start < len(chunks); start += knowledgeBatch {
		end := start + knowledgeBatch
		if end > len(chunks) {
			end = len(chunks)
		}
		batch, points := embedCharged(db, user, chunks[start:end])
		charged += points
		if len(batch) != end-start {
			return nil, errors.New("建立索引失败：点数不足，或知识库模型暂时不可用（本次没有扣点）")
		}
		vectors = append(vectors, batch...)
	}

	at := time.Now().Format("2006-01-02 15:04:05")
	res, err := globals.ExecDb(db, `INSERT INTO knowledge_doc (user_id, name, chars, chunks, created_at) VALUES (?, ?, ?, ?, ?)`,
		userID, name, utf8.RuneCountInString(content), len(chunks), at)
	if err != nil {
		return nil, err
	}
	docID, _ := res.LastInsertId()
	for i, chunk := range chunks {
		if _, err := globals.ExecDb(db, `INSERT INTO knowledge_chunk (user_id, doc_id, content, embedding) VALUES (?, ?, ?, ?)`,
			userID, docID, chunk, encodeVector(vectors[i])); err != nil {
			return nil, err
		}
	}
	failed = false
	spent := before - user.GetQuota(db)
	if spent < 0 {
		spent = 0
	}
	return &KnowledgeDoc{Id: docID, Name: name, Chars: utf8.RuneCountInString(content), Chunks: len(chunks), CreatedAt: at, Quota: spent}, nil
}

func deleteKnowledge(db *sql.DB, userID, docID int64) error {
	res, err := globals.ExecDb(db, `DELETE FROM knowledge_doc WHERE id = ? AND user_id = ?`, docID, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("document not found")
	}
	_, err = globals.ExecDb(db, `DELETE FROM knowledge_chunk WHERE doc_id = ? AND user_id = ?`, docID, userID)
	return err
}

// knowledgePrompt finds the chunks of the user's knowledge base related to
// the latest message ("" when there are none or the switch is off).
func knowledgePrompt(db *sql.DB, user *auth.User, latest string) string {
	if user == nil || strings.TrimSpace(latest) == "" {
		return ""
	}
	userID := user.GetID(db)
	rows, err := globals.QueryDb(db, `SELECT k.content, k.embedding, d.name FROM knowledge_chunk k JOIN knowledge_doc d ON d.id = k.doc_id
		WHERE k.user_id = ? ORDER BY k.id DESC LIMIT ?`, userID, knowledgeMaxChunks)
	if err != nil {
		return ""
	}
	type chunk struct {
		content, doc string
		vector       []float32
		score        float64
	}
	var chunks []chunk
	for rows.Next() {
		var c chunk
		var raw []byte
		if rows.Scan(&c.content, &raw, &c.doc) == nil && len(raw) > 0 {
			c.vector = decodeVector(raw)
			chunks = append(chunks, c)
		}
	}
	_ = rows.Close()
	if len(chunks) == 0 {
		return ""
	}
	query := utils.PlainText(dataURL.ReplaceAllString(latest, " "))
	if query == "" {
		return ""
	}
	vectors := embed(db, user, []string{cutRunes(query, 500)})
	if len(vectors) != 1 || vectors[0] == nil {
		return ""
	}
	for i := range chunks {
		chunks[i].score = cosine(vectors[0], chunks[i].vector)
	}
	sort.Slice(chunks, func(i, j int) bool { return chunks[i].score > chunks[j].score })
	var b strings.Builder
	b.WriteString("[知识库资料] 以下是用户知识库里和当前问题最相关的内容。回答时优先依据这些资料，用到的地方注明来源（文件名）；资料里没有的，要说明是你自己的判断：")
	used, total := 0, 0
	for _, c := range chunks {
		if used == knowledgeTop || c.score < knowledgeMinScore {
			break
		}
		size := utf8.RuneCountInString(c.content)
		if total+size > knowledgePromptRunes {
			break
		}
		b.WriteString("\n\n【" + c.doc + "】\n" + c.content)
		used++
		total += size
	}
	if used == 0 {
		return ""
	}
	return b.String()
}

var dataURL = regexp.MustCompile(`data:[a-zA-Z0-9.+/-]+;base64,[A-Za-z0-9+/=]+`)

// apiKnowledgeOn: the request was made with an API key whose "使用我的知识库"
// switch is on.
func apiKnowledgeOn(c *gin.Context) bool {
	t := auth.GetTokenContext(c)
	return t != nil && t.Knowledge
}

// plainChatTurn: a chat request without tools whose last message is the
// user's. Knowledge passages are only added to these, so agent steps
// (tool calls and their results) are never touched.
func plainChatTurn(messages []globals.Message, tools *globals.FunctionTools) bool {
	if tools != nil && len(*tools) > 0 {
		return false
	}
	return len(messages) > 0 && messages[len(messages)-1].Role == globals.User
}

// anthropicPlainTurn reports whether a /v1/messages body is a plain chat
// turn (checked before searching, so agent steps cost nothing extra).
func anthropicPlainTurn(body []byte) bool {
	_, ok := anthropicKnowledge(body, " ")
	return ok
}

// anthropicKnowledge adds the passages before the latest user message of a
// /v1/messages body when the request is a plain chat turn (no tools, the
// last message is the user's and holds no tool results).
func anthropicKnowledge(body []byte, prompt string) ([]byte, bool) {
	var fields map[string]json.RawMessage
	if prompt == "" || json.Unmarshal(body, &fields) != nil {
		return body, false
	}
	var tools []json.RawMessage
	if json.Unmarshal(fields["tools"], &tools) == nil && len(tools) > 0 {
		return body, false
	}
	var messages []map[string]json.RawMessage
	if json.Unmarshal(fields["messages"], &messages) != nil || len(messages) == 0 {
		return body, false
	}
	last := messages[len(messages)-1]
	var role string
	if json.Unmarshal(last["role"], &role) != nil || role != "user" {
		return body, false
	}
	head := prompt + "\n\n[用户的问题]\n"
	var text string
	var blocks []map[string]json.RawMessage
	switch {
	case json.Unmarshal(last["content"], &text) == nil:
		last["content"], _ = json.Marshal(head + text)
	case json.Unmarshal(last["content"], &blocks) == nil:
		for _, b := range blocks {
			var kind string
			_ = json.Unmarshal(b["type"], &kind)
			if kind == "tool_result" {
				return body, false
			}
		}
		block := map[string]json.RawMessage{"type": json.RawMessage(`"text"`)}
		block["text"], _ = json.Marshal(head)
		last["content"], _ = json.Marshal(append([]map[string]json.RawMessage{block}, blocks...))
	default:
		return body, false
	}
	encoded, err := json.Marshal(messages)
	if err != nil {
		return body, false
	}
	fields["messages"] = encoded
	out, err := json.Marshal(fields)
	if err != nil {
		return body, false
	}
	return out, true
}

// knowledgeModel: chat models only (not image or video models).
func knowledgeModel(model string) bool {
	return !globals.IsOpenAIDalleModel(model) && !globals.IsGoogleImagenModel(model) && !globals.IsVideoModel(model)
}

// withKnowledge puts the passages before the user's latest message.
func withKnowledge(segment []globals.Message, prompt string) []globals.Message {
	for i := len(segment) - 1; i >= 0; i-- {
		if segment[i].Role != globals.User {
			continue
		}
		out := append([]globals.Message{}, segment...)
		out[i].Content = prompt + "\n\n[用户的问题]\n" + out[i].Content
		return out
	}
	return segment
}

// voiceNote tells the model about the voice conversation, as ChatGPT's
// standard voice mode does: the user spoke (the words were transcribed) and
// the answer will be read aloud. It is added to the latest message only
// (not saved, not the system prompt, so the conversation stays cached).
const voiceNote = "[语音对话] 下面这句话是用户用语音说的（已自动转成文字），你的回答会被朗读出来。" +
	"请像打电话一样自然、简短地回答（一般三五句以内，用户要求详细时再展开），" +
	"不要用表格、代码块、标题、列表符号和链接这些念不出来的格式。" +
	"用户问能不能听到他说话，就说能听到。"

func withVoiceNote(segment []globals.Message) []globals.Message {
	for i := len(segment) - 1; i >= 0; i-- {
		if segment[i].Role != globals.User {
			continue
		}
		out := append([]globals.Message{}, segment...)
		out[i].Content = voiceNote + "\n\n" + out[i].Content
		return out
	}
	return segment
}

func KnowledgeListAPI(c *gin.Context) {
	_, userID := websiteUser(c)
	if userID == 0 {
		return
	}
	docs, err := listKnowledge(utils.GetDBFromContext(c), userID)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": gin.H{
		"docs": docs, "max_docs": knowledgeMaxDocs, "max_chars": knowledgeMaxDocChars,
	}})
}

func KnowledgeAddAPI(c *gin.Context) {
	user, userID := websiteUser(c)
	if userID == 0 {
		return
	}
	var form struct {
		Name    string `json:"name"`
		Content string `json:"content"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "invalid request"})
		return
	}
	doc, err := addKnowledge(utils.GetDBFromContext(c), user, form.Name, form.Content)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true, "data": doc})
}

func KnowledgeDeleteAPI(c *gin.Context) {
	_, userID := websiteUser(c)
	if userID == 0 {
		return
	}
	var form struct {
		Id int64 `json:"id"`
	}
	if err := c.ShouldBindJSON(&form); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": "invalid request"})
		return
	}
	if err := deleteKnowledge(utils.GetDBFromContext(c), userID, form.Id); err != nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": true})
}

// refundKnowledge gives back the points charged for a document that could
// not be indexed completely; the usage list shows the refund, and what the
// provider was already paid is the site's loss.
func refundKnowledge(db *sql.DB, user *auth.User, points float32) {
	userID := user.GetID(db)
	if _, err := globals.ExecDb(db, `UPDATE quota SET quota = quota + ?, used = used - ? WHERE user_id = ?`, points, points, userID); err != nil {
		globals.Warn(fmt.Sprintf("[knowledge] cannot give back %g points to user %d: %s", points, userID, err.Error()))
		return
	}
	auth.RecordUsage(db, auth.UsageEntry{UserID: userID, Agent: "web", Model: recallModel, Quota: -points, UsageSource: "refund"})
	auth.RecordLoss(db, auth.LossEntry{UserID: userID, Model: recallModel, Kind: auth.LossPartial, Points: points})
}
