// Package memory keeps a short note list ("备忘录") per user that is added to
// chat requests, so a model can follow what the user asked it to remember.
//
// Notes are saved without calling any model: when the latest user message
// starts with "记住……", "帮我记一下……", "以后都……" and similar phrases the
// sentence is stored, and "忘掉……" removes matching notes. Users can also
// add, edit and delete notes on the account page.
//
// Scopes: scope 0 is the account memory (website chat, the main API key when
// the user allows it, and sub-keys set to share it). A sub-key set to keep
// its own memory uses its key id as the scope, so notes said through a key
// that is handed to someone else stay with that key.
package memory

import (
	"chat/globals"
	"chat/utils"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/viper"
)

const (
	MaxNotes       = 30   // notes kept per scope; the oldest are dropped
	MaxNoteRunes   = 150  // longer notes are cut
	MaxPromptRunes = 1500 // notes added to one request, newest first
	maxCommandRun  = 300  // longer messages are never treated as commands
	timeLayout     = "2006-01-02 15:04:05"
)

// Key memory modes (api_token.memory_mode).
const (
	KeyMemoryOff     = 0
	KeyMemoryAccount = 1
	KeyMemoryOwn     = 2
)

// Source tells where a request comes from.
type Source int

const (
	SourceWeb Source = iota
	SourceMainKey
	SourceSubKey
)

var ErrNotFound = errors.New("note not found")

// Note is one remembered item.
type Note struct {
	Id        int64  `json:"id"`
	Content   string `json:"content"`
	CreatedAt string `json:"created_at"`
	Source    string `json:"source"` // "auto" when the AI saved it by itself
}

// SourceAuto marks notes saved by automatic memory.
const SourceAuto = "auto"

// Settings are a user's memory switches. Memory is on unless the user turns
// it off; the main API key uses it only when the user allows it.
type Settings struct {
	Enabled    bool `json:"enabled"`
	MainKey    bool `json:"main_key"`
	NoticeSeen bool `json:"notice_seen"`
	// Auto: the AI saves what is worth remembering by itself (website
	// chat; on unless turned off; the site pays for it).
	Auto bool `json:"auto"`
	// Recall: related earlier website conversations are added to new
	// messages (off unless turned on; billed to the user).
	Recall bool `json:"recall"`
}

// Config is the site-wide setting (admin): memory can be turned off for the
// whole site, and some chat models can be left without memory.
type Config struct {
	Disabled       bool     `json:"disabled" mapstructure:"disabled" yaml:"disabled"`
	ExcludedModels []string `json:"excluded_models" mapstructure:"excludedmodels" yaml:"excludedmodels"`

	// Site switches for the features below (all on unless turned off) and
	// the cheap model that writes automatic notes and summaries.
	AutoOff    bool   `json:"auto_off" mapstructure:"autooff" yaml:"autooff"`
	SummaryOff bool   `json:"summary_off" mapstructure:"summaryoff" yaml:"summaryoff"`
	RecallOff  bool   `json:"recall_off" mapstructure:"recalloff" yaml:"recalloff"`
	Model      string `json:"model" mapstructure:"model" yaml:"model"`
}

// DefaultHelperModel writes automatic notes and conversation summaries.
const DefaultHelperModel = "claude-haiku-5-5"

// HelperModels are the models tried for automatic notes and summaries, in
// order: the admin's choice, then the cheap defaults.
func HelperModels() []string {
	models := []string{}
	if m := strings.TrimSpace(GetConfig().Model); m != "" {
		models = append(models, m)
	}
	for _, m := range []string{DefaultHelperModel, "gpt-6-luna"} {
		if len(models) == 0 || models[0] != m {
			models = append(models, m)
		}
	}
	return models
}

func GetConfig() Config {
	var conf Config
	_ = viper.UnmarshalKey("memory", &conf)
	return conf
}

func SaveConfig(conf Config) error {
	var models []string
	seen := map[string]bool{}
	for _, m := range conf.ExcludedModels {
		m = strings.TrimSpace(m)
		if m != "" && !seen[m] {
			seen[m] = true
			models = append(models, m)
		}
	}
	conf.ExcludedModels = models
	return utils.SaveConfig("memory", conf)
}

// ModelEligible reports whether chat requests to model carry memory: every
// chat model does, except image and video models and the admin's list.
func ModelEligible(model string) bool {
	conf := GetConfig()
	if conf.Disabled {
		return false
	}
	if globals.IsOpenAIDalleModel(model) || globals.IsGoogleImagenModel(model) || globals.IsVideoModel(model) {
		return false
	}
	for _, m := range conf.ExcludedModels {
		if strings.EqualFold(strings.TrimSpace(m), model) {
			return false
		}
	}
	return true
}

func pre(query string) string { return globals.PreflightSql(query) }

func now() string { return time.Now().Format(timeLayout) }

// GetSettings reads a user's switches (defaults when never changed).
func GetSettings(db *sql.DB, userID int64) Settings {
	s := Settings{Enabled: true, Auto: true}
	var disabled, mainKey, seen, autoOff, recall bool
	err := db.QueryRow(pre(`SELECT disabled, main_key, notice_seen, auto_off, recall_on FROM user_memory_setting WHERE user_id = ?`), userID).
		Scan(&disabled, &mainKey, &seen, &autoOff, &recall)
	if err == nil {
		s.Enabled, s.MainKey, s.NoticeSeen, s.Auto, s.Recall = !disabled, mainKey, seen, !autoOff, recall
	}
	return s
}

// SaveSettings stores a user's switches.
func SaveSettings(db *sql.DB, userID int64, s Settings) error {
	res, err := db.Exec(pre(`UPDATE user_memory_setting SET disabled = ?, main_key = ?, notice_seen = ?, auto_off = ?, recall_on = ? WHERE user_id = ?`),
		!s.Enabled, s.MainKey, s.NoticeSeen, !s.Auto, s.Recall, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n > 0 {
		return nil
	}
	_, err = db.Exec(pre(`INSERT INTO user_memory_setting (user_id, disabled, main_key, notice_seen, auto_off, recall_on) VALUES (?, ?, ?, ?, ?, ?)`),
		userID, !s.Enabled, s.MainKey, s.NoticeSeen, !s.Auto, s.Recall)
	if err != nil && GetSettings(db, userID) == s {
		return nil // inserted by a concurrent request
	}
	return err
}

// ResolveScope returns the memory a request uses, or ok=false when it uses
// none. mode is the sub-key's memory mode (ignored for other sources).
func ResolveScope(db *sql.DB, userID int64, src Source, tokenID int64, mode int) (scope int64, ok bool) {
	if userID <= 0 {
		return 0, false
	}
	switch src {
	case SourceWeb:
		return 0, GetSettings(db, userID).Enabled
	case SourceMainKey:
		s := GetSettings(db, userID)
		return 0, s.Enabled && s.MainKey
	case SourceSubKey:
		switch mode {
		case KeyMemoryAccount:
			return 0, GetSettings(db, userID).Enabled
		case KeyMemoryOwn:
			return tokenID, tokenID > 0
		}
	}
	return 0, false
}

// List returns the notes of a scope, oldest first.
func List(db *sql.DB, userID, scope int64) ([]Note, error) {
	rows, err := db.Query(pre(`SELECT id, content, created_at, source FROM user_memory
		WHERE user_id = ? AND token_id = ? ORDER BY id ASC`), userID, scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	notes := []Note{}
	for rows.Next() {
		var n Note
		var created sql.NullString
		if err := rows.Scan(&n.Id, &n.Content, &created, &n.Source); err != nil {
			return nil, err
		}
		n.CreatedAt = formatTime(created.String)
		notes = append(notes, n)
	}
	return notes, rows.Err()
}

func formatTime(value string) string {
	for _, layout := range []string{timeLayout, time.RFC3339, "2006-01-02T15:04:05Z"} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.Format(timeLayout)
		}
	}
	return value
}

// CleanNote trims a note and cuts it to MaxNoteRunes.
func CleanNote(content string) string {
	content = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(content, "\r", " "), "\n", " "))
	if utf8.RuneCountInString(content) > MaxNoteRunes {
		content = string([]rune(content)[:MaxNoteRunes])
	}
	return content
}

// normalize is used to compare notes: case, spaces and punctuation ignored.
func normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Add stores a note. A note equal to an existing one is not added again;
// beyond MaxNotes the oldest notes are dropped (automatic notes first).
func Add(db *sql.DB, userID, scope int64, content string) (*Note, error) {
	return addNote(db, userID, scope, content, "")
}

// AddAuto stores a note the AI saved by itself.
func AddAuto(db *sql.DB, userID, scope int64, content string) (*Note, error) {
	return addNote(db, userID, scope, content, SourceAuto)
}

func addNote(db *sql.DB, userID, scope int64, content, source string) (*Note, error) {
	content = CleanNote(content)
	if normalize(content) == "" {
		return nil, errors.New("note is empty")
	}
	notes, err := List(db, userID, scope)
	if err != nil {
		return nil, err
	}
	key := normalize(content)
	for i := range notes {
		if normalize(notes[i].Content) == key {
			return &notes[i], nil
		}
	}
	var exists int
	if db.QueryRow(pre(`SELECT 1 FROM auth WHERE id = ?`), userID).Scan(&exists) != nil {
		return nil, errors.New("account not found") // deleted meanwhile (19.71)
	}
	at := now()
	res, err := db.Exec(pre(`INSERT INTO user_memory (user_id, token_id, content, created_at, source) VALUES (?, ?, ?, ?, ?)`),
		userID, scope, content, at, source)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	if extra := len(notes) + 1 - MaxNotes; extra > 0 {
		// automatic notes go first, then the oldest of the user's own
		var order []Note
		for _, n := range notes {
			if n.Source == SourceAuto {
				order = append(order, n)
			}
		}
		for _, n := range notes {
			if n.Source != SourceAuto {
				order = append(order, n)
			}
		}
		for _, old := range order[:extra] {
			_, _ = db.Exec(pre(`DELETE FROM user_memory WHERE id = ? AND user_id = ?`), old.Id, userID)
		}
	}
	return &Note{Id: id, Content: content, CreatedAt: at, Source: source}, nil
}

// Update changes a note's text.
func Update(db *sql.DB, userID, id int64, content string) error {
	content = CleanNote(content)
	if normalize(content) == "" {
		return errors.New("note is empty")
	}
	res, err := db.Exec(pre(`UPDATE user_memory SET content = ? WHERE id = ? AND user_id = ?`), content, id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if db.QueryRow(pre(`SELECT COUNT(*) FROM user_memory WHERE id = ? AND user_id = ?`), id, userID).Scan(&exists); exists == 0 {
			return ErrNotFound
		}
	}
	return nil
}

// Delete removes one note.
func Delete(db *sql.DB, userID, id int64) error {
	res, err := db.Exec(pre(`DELETE FROM user_memory WHERE id = ? AND user_id = ?`), id, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Clear removes every note of a scope.
func Clear(db *sql.DB, userID, scope int64) error {
	_, err := db.Exec(pre(`DELETE FROM user_memory WHERE user_id = ? AND token_id = ?`), userID, scope)
	return err
}

// Forget removes the notes that match text (one contains the other, ignoring
// punctuation and spaces) and returns how many were removed.
func Forget(db *sql.DB, userID, scope int64, text string) int {
	key := normalize(text)
	if key == "" {
		return 0
	}
	notes, err := List(db, userID, scope)
	if err != nil {
		return 0
	}
	removed := 0
	for _, n := range notes {
		nk := normalize(n.Content)
		if nk == "" || !(strings.Contains(nk, key) || strings.Contains(key, nk)) {
			continue
		}
		if Delete(db, userID, n.Id) == nil {
			removed++
		}
	}
	return removed
}

// Prompt formats notes for a request: the newest notes that fit in
// MaxPromptRunes, oldest first. It returns "" when there are none.
func Prompt(notes []Note) string {
	var picked []string
	total := 0
	for i := len(notes) - 1; i >= 0; i-- {
		size := utf8.RuneCountInString(notes[i].Content)
		if total+size > MaxPromptRunes {
			break
		}
		total += size
		picked = append(picked, notes[i].Content)
	}
	if len(picked) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[用户备忘录] 以下是用户之前让你记住的信息，回答时请参考；与当前问题无关时不必提及：")
	for i := len(picked) - 1; i >= 0; i-- {
		b.WriteString("\n- ")
		b.WriteString(picked[i])
	}
	return b.String()
}

// Apply handles a remember/forget command in the latest user text, then
// returns the memory prompt of the scope ("" when there are no notes).
func Apply(db *sql.DB, userID, scope int64, latestUserText string) string {
	switch cmd := ParseCommand(latestUserText); cmd.Kind {
	case CommandRemember:
		if _, err := Add(db, userID, scope, cmd.Content); err != nil {
			globals.Warn(fmt.Sprintf("[memory] cannot save a note for user %d: %s", userID, err))
		}
	case CommandForget:
		Forget(db, userID, scope, cmd.Content)
	case CommandForgetAll:
		if err := Clear(db, userID, scope); err != nil {
			globals.Warn(fmt.Sprintf("[memory] cannot clear notes of user %d: %s", userID, err))
		}
	}
	notes, err := List(db, userID, scope)
	if err != nil {
		globals.Warn(fmt.Sprintf("[memory] cannot read notes of user %d: %s", userID, err))
		return ""
	}
	return Prompt(notes)
}
