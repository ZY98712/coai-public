package conversation

import (
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"database/sql"
	"errors"
	"regexp"
	"strings"
)

const defaultConversationName = "new chat"
const defaultConversationContext = 8

type Conversation struct {
	// stored: the conversation is in the database (loaded, or saved once);
	// later saves only update it, so a conversation deleted meanwhile is
	// not written back. renamed: SetName changed the name since the last
	// save (otherwise a save keeps the name, which the user may have
	// changed in the sidebar while this connection was open).
	stored  bool
	renamed bool
	// ephemeral: an incognito conversation (19.105), kept only for this
	// connection: never written to the database, no memory read or written
	ephemeral bool
	// answered: the last turn produced an answer (19.71: the memory
	// helpers, paid by the site, run only after one)
	answered bool

	Auth      bool              `json:"auth"`
	UserID    int64             `json:"user_id"`
	Id        int64             `json:"id"`
	Name      string            `json:"name"`
	Message   []globals.Message `json:"message"`
	Model     string            `json:"model"`
	TaskID    string            `json:"task_id,omitempty"`
	EnableWeb bool              `json:"enable_web"`
	Shared    bool              `json:"shared"`
	Context   int               `json:"context"`
	// in the sidebar list (19.80): pinned first, and where a search
	// matched the messages
	Pinned  bool   `json:"pinned,omitempty"`
	Snippet string `json:"snippet,omitempty"`

	MaxTokens         *int     `json:"max_tokens,omitempty"`
	Temperature       *float32 `json:"temperature,omitempty"`
	TopP              *float32 `json:"top_p,omitempty"`
	TopK              *int     `json:"top_k,omitempty"`
	PresencePenalty   *float32 `json:"presence_penalty,omitempty"`
	FrequencyPenalty  *float32 `json:"frequency_penalty,omitempty"`
	RepetitionPenalty *float32 `json:"repetition_penalty,omitempty"`

	VideoSeconds     *int   `json:"video_seconds,omitempty"`
	VideoResolution  string `json:"video_resolution,omitempty"`
	VideoAspectRatio string `json:"video_aspect_ratio,omitempty"`

	// Saving settings sent with each message (chat settings): Slim keeps
	// only the start of long answers older than the last two; Effort is the
	// thinking strength ("saving", "deep", or "" for the model's default).
	Slim   bool   `json:"-"`
	Effort string `json:"-"`
	// Knowledge: answer with the user's knowledge base ("使用知识库").
	Knowledge    bool              `json:"-"`
	KnowledgeHit bool              `json:"-"` // passages were added to this turn
	AutoModels   map[string]string `json:"-"` // "自动选模型": the model for each kind of message
	Voice        bool              `json:"-"` // "语音对话": this message was spoken; the answer is read aloud
}

// FormFile is a file sent whole with a website message (a PDF the user
// chose to give the model as is): a data URL.
type FormFile struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

type FormMessage struct {
	Type          string `json:"type"`
	Message       string `json:"message"`
	Web           bool   `json:"web"`
	Model         string `json:"model"`
	IgnoreContext bool   `json:"ignore_context"`
	Context       int    `json:"context"`

	// request params
	MaxTokens         *int     `json:"max_tokens,omitempty"`
	Temperature       *float32 `json:"temperature,omitempty"`
	TopP              *float32 `json:"top_p,omitempty"`
	TopK              *int     `json:"top_k,omitempty"`
	PresencePenalty   *float32 `json:"presence_penalty,omitempty"`
	FrequencyPenalty  *float32 `json:"frequency_penalty,omitempty"`
	RepetitionPenalty *float32 `json:"repetition_penalty,omitempty"`

	// video models
	VideoSeconds     *int   `json:"video_seconds,omitempty"`
	VideoResolution  string `json:"video_resolution,omitempty"`
	VideoAspectRatio string `json:"video_aspect_ratio,omitempty"`

	// saving settings (absent from older pages: slim on, default effort)
	Slim            *bool  `json:"slim,omitempty"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`

	// PDFs sent whole with this message, and the knowledge base switch
	Files     []FormFile `json:"files,omitempty"`
	Knowledge bool       `json:"knowledge,omitempty"`
	// AutoModels: with the model "auto", the model to use for each kind of
	// message (code, writing, long, simple, general) instead of the default
	AutoModels map[string]string `json:"auto_models,omitempty"`
	// Voice: sent by the voice conversation (spoken, the answer is read aloud)
	Voice bool `json:"voice,omitempty"`
}

func NewAnonymousConversation() *Conversation {
	return &Conversation{
		Auth:    false,
		UserID:  -1,
		Id:      -1,
		Name:    defaultConversationName,
		Message: []globals.Message{},
		Model:   globals.GPT3Turbo,
		Context: defaultConversationContext,
	}
}

// NewEphemeralConversation is an incognito conversation (19.105): it lives
// only as long as the browser's connection. Its id is 0, so the page keeps
// it out of the sidebar and the memory helpers skip it.
func NewEphemeralConversation(userID int64) *Conversation {
	return &Conversation{
		Auth:      true,
		UserID:    userID,
		Id:        0,
		Name:      defaultConversationName,
		Message:   []globals.Message{},
		Model:     globals.GPT3Turbo,
		ephemeral: true,
	}
}

// Ephemeral tells whether this is an incognito conversation.
func (c *Conversation) Ephemeral() bool {
	return c != nil && c.ephemeral
}

func NewConversation(db *sql.DB, id int64) *Conversation {
	return &Conversation{
		Auth:    true,
		UserID:  id,
		Id:      GetConversationLengthByUserID(db, id) + 1,
		Name:    defaultConversationName,
		Message: []globals.Message{},
		Model:   globals.GPT3Turbo,
	}
}

func ExtractConversation(db *sql.DB, user *auth.User, id int64, ref string) *Conversation {
	if ref != "" {
		if instance := UseSharedConversation(db, user, ref); instance != nil {
			return instance
		}
	}

	if user == nil {
		return NewAnonymousConversation()
	}

	if id == -1 {
		// create new conversation
		return NewConversation(db, user.GetID(db))
	}

	// load conversation
	if instance := LoadConversation(db, user.GetID(db), id); instance != nil {
		return instance
	} else {
		return NewConversation(db, user.GetID(db))
	}
}

func (c *Conversation) GetModel() string {
	if len(c.Model) == 0 {
		return globals.GPT3Turbo
	}
	return c.Model
}

func (c *Conversation) IsEnableWeb() bool {
	return c.EnableWeb
}

func (c *Conversation) GetContextLength() int {
	if c.Context <= 0 {
		return defaultConversationContext
	}

	return c.Context
}

func (c *Conversation) SetModel(model string) {
	if len(model) == 0 {
		model = globals.GPT3Turbo
	}
	c.Model = model
}

func (c *Conversation) SetEnableWeb(enable bool) {
	c.EnableWeb = enable
}

func (c *Conversation) GetTemperature() *float32 {
	return c.Temperature
}

func (c *Conversation) SetTemperature(temperature *float32) {
	c.Temperature = temperature
}

func (c *Conversation) GetTopP() *float32 {
	return c.TopP
}

func (c *Conversation) SetTopP(topP *float32) {
	c.TopP = topP
}

func (c *Conversation) GetTopK() *int {
	return c.TopK
}

func (c *Conversation) SetTopK(topK *int) {
	c.TopK = topK
}

func (c *Conversation) GetPresencePenalty() *float32 {
	return c.PresencePenalty
}

func (c *Conversation) SetPresencePenalty(presencePenalty *float32) {
	c.PresencePenalty = presencePenalty
}

func (c *Conversation) GetFrequencyPenalty() *float32 {
	return c.FrequencyPenalty
}

func (c *Conversation) SetFrequencyPenalty(frequencyPenalty *float32) {
	c.FrequencyPenalty = frequencyPenalty
}

func (c *Conversation) GetRepetitionPenalty() *float32 {
	return c.RepetitionPenalty
}

func (c *Conversation) SetRepetitionPenalty(repetitionPenalty *float32) {
	c.RepetitionPenalty = repetitionPenalty
}

func (c *Conversation) GetMaxTokens() *int {
	return c.MaxTokens
}

func (c *Conversation) SetMaxTokens(maxTokens *int) {
	c.MaxTokens = maxTokens
}

func (c *Conversation) SetContextLength(context int, ignore bool) {
	if ignore {
		context = 1
	} else if context <= 0 {
		context = defaultConversationContext
	}

	c.Context = context
}

func (c *Conversation) GetName() string {
	return c.Name
}

func (c *Conversation) SetName(db *sql.DB, name string) {
	c.Name = utils.Extract(conversationTitle(name), 50, "...")
	c.renamed = true
	c.SaveConversation(db)
}

// fileBlock is a file sent with a message (the file name, then its text or
// an image's data URL).
var fileBlock = regexp.MustCompile("(?s)```file\n\\[\\[(.*?)]]\n(.*?)\n```")

// conversationTitle is the name a new conversation gets from its first
// message: the words typed, without the attached files (a photo would
// otherwise name it "```file [[image.jpg]] data:image/jpeg;base64,..."). A
// message that is only files is named after them ("图片" for pictures).
func conversationTitle(message string) string {
	var names []string
	pictures := true
	for _, m := range fileBlock.FindAllStringSubmatch(message, -1) {
		names = append(names, strings.TrimSpace(m[1]))
		if !strings.HasPrefix(strings.TrimSpace(m[2]), "data:image/") {
			pictures = false
		}
	}
	text := strings.Join(strings.Fields(fileBlock.ReplaceAllString(message, " ")), " ")
	if text != "" || len(names) == 0 {
		return text
	}
	if pictures {
		return "图片"
	}
	return strings.Join(names, "、")
}

func (c *Conversation) GetId() int64 {
	return c.Id
}

func (c *Conversation) GetUserID() int64 {
	return c.UserID
}

func (c *Conversation) SetId(id int64) {
	c.Id = id
}

func (c *Conversation) GetMessage() []globals.Message {
	return c.Message
}

func (c *Conversation) GetMessageById(id int) globals.Message {
	return c.Message[id]
}

func (c *Conversation) GetMessageLength() int {
	return len(c.Message)
}

func (c *Conversation) GetMessageSegment(length int) []globals.Message {
	return keepSystemPrompt(c.Message, length)
}

// keepSystemPrompt is the last `length` messages, plus the system messages
// at the start of the conversation (a preset's instructions): with only the
// last messages, a preset stopped working after about four turns.
func keepSystemPrompt(messages []globals.Message, length int) []globals.Message {
	if length >= len(messages) {
		return messages
	}
	lead := 0
	for lead < len(messages) && messages[lead].Role == globals.System {
		lead++
	}
	start := len(messages) - length
	if lead == 0 || start <= lead {
		if start < 0 {
			start = 0
		}
		return messages[start:]
	}
	out := make([]globals.Message, 0, lead+length)
	out = append(out, messages[:lead]...)
	return append(out, messages[start:]...)
}

func (c *Conversation) GetChatMessage(restart bool) []globals.Message {
	c.loadFiles() // stored PDFs of a conversation loaded again
	if restart {
		// remove all last `assistant` role message
		cp := CopyMessage(c.Message)

		var index int
		for index = len(cp) - 1; index >= 0; index-- {
			if cp[index].Role != globals.Assistant {
				break
			}
		}
		if index >= 0 {
			cp = cp[:index+1]
		}

		return keepSystemPrompt(cp, c.GetContextLength())
	}

	return c.GetMessageSegment(c.GetContextLength())
}

func CopyMessage(message []globals.Message) []globals.Message {
	cp := utils.DeepCopy[[]globals.Message](message) // deep copy
	// attached PDFs are not serialized (never stored): carry them over
	for i := range cp {
		if i < len(message) && len(message[i].Files) > 0 {
			cp[i].Files = append([]globals.FileContent{}, message[i].Files...)
		}
	}
	return cp
}

func (c *Conversation) GetLastMessage() globals.Message {
	return c.Message[len(c.Message)-1]
}

func (c *Conversation) AddMessage(message globals.Message) {
	c.Message = append(c.Message, message)
}

func (c *Conversation) AddMessages(messages []globals.Message) {
	c.Message = append(c.Message, messages...)
}

func (c *Conversation) InsertMessage(message globals.Message, index int) {
	c.Message = append(c.Message[:index], append([]globals.Message{message}, c.Message[index:]...)...)
}

func (c *Conversation) InsertMessages(messages []globals.Message, index int) {
	c.Message = append(c.Message[:index], append(messages, c.Message[index:]...)...)
}

func (c *Conversation) AddMessageFromUser(message string) {
	c.AddMessage(globals.Message{
		Role:    globals.User,
		Content: message,
	})
}

func (c *Conversation) AddMessageFromAssistant(message string) {
	c.AddMessage(globals.Message{
		Role:    globals.Assistant,
		Content: message,
	})
}

func (c *Conversation) AddMessageFromSystem(message string) {
	c.AddMessage(globals.Message{
		Role:    globals.System,
		Content: message,
	})
}

func GetMessage(data []byte) (string, error) {
	form, err := utils.Unmarshal[FormMessage](data)
	form.Message = strings.TrimSpace(form.Message)
	if err != nil {
		return "", err
	}
	if len(form.Message) == 0 {
		return "", errors.New("message is empty")
	}
	return form.Message, nil
}

func (c *Conversation) ApplyParam(form *FormMessage) {
	c.SetModel(form.Model)
	c.SetEnableWeb(form.Web)
	c.SetContextLength(form.Context, form.IgnoreContext)

	c.SetMaxTokens(form.MaxTokens)
	c.SetTemperature(form.Temperature)
	c.SetTopP(form.TopP)
	c.SetTopK(form.TopK)
	c.SetPresencePenalty(form.PresencePenalty)
	c.SetFrequencyPenalty(form.FrequencyPenalty)
	c.SetRepetitionPenalty(form.RepetitionPenalty)

	c.VideoSeconds = form.VideoSeconds
	c.VideoResolution = form.VideoResolution
	c.VideoAspectRatio = form.VideoAspectRatio

	c.Slim = form.Slim == nil || *form.Slim
	c.Knowledge = form.Knowledge
	c.Voice = form.Voice
	if form.AutoModels != nil {
		c.AutoModels = form.AutoModels
	}
	switch form.ReasoningEffort {
	case "saving", "deep", "auto": // "auto" decided per message (19.81)
		c.Effort = form.ReasoningEffort
	default:
		c.Effort = ""
	}
}

func (c *Conversation) AddMessageFromByte(data []byte) (string, error) {
	form, err := utils.Unmarshal[FormMessage](data)
	if err != nil {
		return "", err
	} else if len(form.Message) == 0 {
		return "", errors.New("message is empty")
	}

	c.AddMessageFromUser(form.Message)
	c.ApplyParam(&form)

	return form.Message, nil
}

func (c *Conversation) AddMessageFromForm(form *FormMessage) error {
	if len(form.Message) == 0 {
		return errors.New("message is empty")
	}

	c.AddMessageFromUser(form.Message)
	c.ApplyParam(form)
	// PDFs given whole stay with this message; they are stored for the
	// account so a reload or reconnect keeps them (19.60)
	if files := formFiles(form.Files); len(files) > 0 {
		c.Message[len(c.Message)-1].Files = files
		c.Message[len(c.Message)-1].FileRefs = storeFiles(c.UserID, files)
	}

	return nil
}

const (
	maxFormFileBytes  = 32 << 20
	maxFormFilesBytes = 48 << 20
)

// formFiles keeps the PDFs (data URLs) of a message, within the size limits.
func formFiles(files []FormFile) []globals.FileContent {
	var result []globals.FileContent
	total := 0
	for _, f := range files {
		data := strings.TrimSpace(f.Data)
		comma := strings.Index(data, ",")
		if !strings.HasPrefix(data, "data:application/pdf") || comma < 0 {
			continue
		}
		payload := data[comma+1:]
		size := len(payload) * 3 / 4
		if size > maxFormFileBytes || total+size > maxFormFilesBytes {
			continue
		}
		total += size
		result = append(result, globals.FileContent{Filename: f.Name, MediaType: "application/pdf", Data: payload})
	}
	return result
}

func (c *Conversation) HandleMessage(db *sql.DB, form *FormMessage) bool {
	head := len(c.Message) == 0 || c.Name == defaultConversationName
	if err := c.AddMessageFromForm(form); err != nil {
		return false
	}
	if head {
		c.SetName(db, form.Message)
	}
	c.SaveConversation(db)
	return true
}

func (c *Conversation) HandleMessageFromByte(db *sql.DB, data []byte) bool {
	head := len(c.Message) == 0
	msg, err := c.AddMessageFromByte(data)
	if err != nil {
		return false
	}
	if head {
		c.SetName(db, msg)
	}
	c.SaveConversation(db)
	return true
}

func (c *Conversation) GetLatestMessage() string {
	return c.Message[len(c.Message)-1].Content
}

func (c *Conversation) SaveResponse(db *sql.DB, message string) {
	c.AddMessageFromAssistant(message)
	c.SaveConversation(db)
}

func (c *Conversation) RemoveMessage(index int) globals.Message {
	if index < 0 || index >= len(c.Message) {
		return globals.Message{}
	}
	message := c.Message[index]
	c.Message = append(c.Message[:index], c.Message[index+1:]...)
	return message
}

func (c *Conversation) RemoveLatestMessage() globals.Message {
	return c.RemoveMessage(len(c.Message) - 1)
}

// RemoveTrailingAnswers removes the assistant messages at the end (the
// answers a regenerated answer replaces).
func (c *Conversation) RemoveTrailingAnswers() {
	end := len(c.Message)
	for end > 0 && c.Message[end-1].Role == globals.Assistant {
		end--
	}
	c.Message = c.Message[:end]
}

func (c *Conversation) RemoveLatestMessageWithRole(role string) globals.Message {
	if len(c.Message) == 0 {
		return globals.Message{}
	}

	message := c.Message[len(c.Message)-1]
	if message.Role == role {
		return c.RemoveLatestMessage()
	}

	return globals.Message{}
}

func (c *Conversation) EditMessage(index int, message string) {
	if index < 0 || index >= len(c.Message) {
		return
	}
	// the website shows big pictures as links (media.go): put them back
	c.Message[index].Content = restoreMedia(c.Message, message)
}

func (c *Conversation) DeleteMessage(index int) {
	if index < 0 || index >= len(c.Message) {
		return
	}
	c.Message = append(c.Message[:index], c.Message[index+1:]...)
}

func (c *Conversation) GetTaskID() string {
	return c.TaskID
}

func (c *Conversation) SetTaskID(taskID string) {
	c.TaskID = taskID
}

// SetAnswered notes whether the turn being handled produced an answer.
func (c *Conversation) SetAnswered(answered bool) { c.answered = answered }

// Answered tells whether the last turn produced an answer.
func (c *Conversation) Answered() bool { return c.answered }

// BlockedPlaceholder replaces a message the content check refused, so its
// text is not stored, not sent with later turns and not read by the
// memory helpers (19.71).
const BlockedPlaceholder = "（这条消息没有通过内容审核，已被移除）"

// HideLatestUserMessage replaces the newest user message with
// BlockedPlaceholder.
func (c *Conversation) HideLatestUserMessage() {
	for i := len(c.Message) - 1; i >= 0; i-- {
		if c.Message[i].Role == globals.User {
			c.Message[i].Content = BlockedPlaceholder
			return
		}
	}
}
