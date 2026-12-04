package memory

import (
	"chat/connection"
	"chat/globals"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/spf13/viper"
)

func newDB(t *testing.T) *sql.DB {
	t.Helper()
	old := globals.SqliteEngine
	globals.SqliteEngine = true
	t.Cleanup(func() { globals.SqliteEngine = old })

	db, err := sql.Open("sqlite3", "file:"+filepath.Join(t.TempDir(), "memory.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	connection.CreateUserTable(db)
	connection.CreateApiTokenTable(db)
	connection.CreateMemoryTables(db)
	for _, stmt := range []string{
		`INSERT INTO auth (id, username, password, email, bind_id, token) VALUES (2, 'alice', 'h', 'a@x.com', 2, 'ta'), (3, 'bob', 'h', 'b@x.com', 3, 'tb')`,
		`INSERT INTO api_token (id, user_id, name, key_hash, key_preview, memory_mode) VALUES (7, 2, 'own', 'h7', 'p7', 2), (8, 2, 'shared', 'h8', 'p8', 1), (9, 3, 'bobkey', 'h9', 'p9', 2)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestParseCommand(t *testing.T) {
	cases := []struct {
		in      string
		kind    CommandKind
		content string
	}{
		{"记住我是做跨境电商的", CommandRemember, "我是做跨境电商的"},
		{"请记住：回答简洁点。", CommandRemember, "回答简洁点"},
		{"帮我记一下，我的店铺叫小鱼百货", CommandRemember, "我的店铺叫小鱼百货"},
		{"别忘了我下周三考试", CommandRemember, "我下周三考试"},
		{"以后都用中文回答", CommandRemember, "以后都用中文回答"},
		{"从现在开始叫我老王", CommandRemember, "从现在开始叫我老王"},
		{"Remember that I prefer short answers", CommandRemember, "I prefer short answers"},
		{"  记住 这个项目用 pnpm  ", CommandRemember, "这个项目用 pnpm"},
		{"忘掉我是做跨境电商的", CommandForget, "我是做跨境电商的"},
		{"清空记忆", CommandForgetAll, ""},
		{"忘掉所有", CommandForgetAll, ""},
		{"删除记忆", CommandForgetAll, ""},
		// not commands
		{"记住了吗？", CommandNone, ""},
		{"记住了", CommandNone, ""},
		{"记住", CommandNone, ""},
		{"你还记得我说过什么吗", CommandNone, ""},
		{"记得上次那个问题吗", CommandNone, ""},
		{"以后都会有AI吗", CommandNone, ""},
		{"忘记密码怎么办", CommandNone, ""},
		{"remembering the past is hard", CommandNone, ""},
		{"帮我写一段代码，记住要加注释", CommandNone, ""},
		{"记住" + strings.Repeat("长", 400), CommandNone, ""},
		{"", CommandNone, ""},
	}
	for _, tc := range cases {
		got := ParseCommand(tc.in)
		if got.Kind != tc.kind || got.Content != tc.content {
			t.Errorf("ParseCommand(%q) = %v %q, want %v %q", tc.in, got.Kind, got.Content, tc.kind, tc.content)
		}
	}
	if got := ParseCommand("记住" + strings.Repeat("字", 200)); got.Kind != CommandRemember || len([]rune(got.Content)) != MaxNoteRunes {
		t.Fatalf("a long note is cut to %d characters: %d", MaxNoteRunes, len([]rune(got.Content)))
	}
}

func TestStoreAndScopes(t *testing.T) {
	db := newDB(t)

	if s := GetSettings(db, 2); !s.Enabled || s.MainKey || s.NoticeSeen {
		t.Fatalf("defaults: memory on, main key off, notice not seen: %+v", s)
	}
	// web uses the account memory; the main key only when allowed
	if scope, ok := ResolveScope(db, 2, SourceWeb, 0, 0); !ok || scope != 0 {
		t.Fatal("web chat uses the account memory by default")
	}
	if _, ok := ResolveScope(db, 2, SourceMainKey, 0, 0); ok {
		t.Fatal("the main key uses no memory by default")
	}
	if _, ok := ResolveScope(db, 2, SourceSubKey, 5, KeyMemoryOff); ok {
		t.Fatal("a sub-key uses no memory by default")
	}
	if scope, ok := ResolveScope(db, 2, SourceSubKey, 8, KeyMemoryAccount); !ok || scope != 0 {
		t.Fatal("a shared sub-key uses the account memory")
	}
	if scope, ok := ResolveScope(db, 2, SourceSubKey, 7, KeyMemoryOwn); !ok || scope != 7 {
		t.Fatal("an own-memory sub-key uses its id")
	}
	if err := SaveSettings(db, 2, Settings{Enabled: false, MainKey: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok := ResolveScope(db, 2, SourceWeb, 0, 0); ok {
		t.Fatal("turned off: no memory on the website")
	}
	if _, ok := ResolveScope(db, 2, SourceMainKey, 0, 0); ok {
		t.Fatal("turned off: no memory for the main key either")
	}
	if _, ok := ResolveScope(db, 2, SourceSubKey, 7, KeyMemoryOwn); !ok {
		t.Fatal("a key's own memory follows the key setting")
	}
	if err := SaveSettings(db, 2, Settings{Enabled: true, MainKey: true, NoticeSeen: true}); err != nil {
		t.Fatal(err)
	}
	if s := GetSettings(db, 2); !s.Enabled || !s.MainKey || !s.NoticeSeen {
		t.Fatalf("settings saved: %+v", s)
	}

	// Apply: remember, duplicate, forget, scopes stay apart
	if p := Apply(db, 2, 0, "记住我是做跨境电商的"); !strings.Contains(p, "- 我是做跨境电商的") {
		t.Fatalf("note saved and returned in the prompt: %q", p)
	}
	Apply(db, 2, 0, "记住：我是做跨境电商的！")
	Apply(db, 2, 0, "以后都用中文回答")
	if notes, _ := List(db, 2, 0); len(notes) != 2 {
		t.Fatalf("a repeated note is not added twice: %v", notes)
	}
	if p := Apply(db, 2, 7, "今天天气怎么样"); p != "" {
		t.Fatalf("the key's own memory is separate: %q", p)
	}
	if p := Apply(db, 3, 0, "你好"); p != "" {
		t.Fatalf("another user sees nothing: %q", p)
	}
	p := Apply(db, 2, 0, "忘掉我是做跨境电商的")
	if strings.Contains(p, "跨境电商") || !strings.Contains(p, "以后都用中文回答") {
		t.Fatalf("only the matching note is forgotten: %q", p)
	}
	if p := Apply(db, 2, 0, "清空记忆"); p != "" {
		t.Fatalf("all notes cleared: %q", p)
	}

	// limit: the oldest notes are dropped
	for i := 0; i < MaxNotes+5; i++ {
		if _, err := Add(db, 2, 0, fmt.Sprintf("第%d条", i)); err != nil {
			t.Fatal(err)
		}
	}
	notes, _ := List(db, 2, 0)
	if len(notes) != MaxNotes || notes[0].Content != "第5条" {
		t.Fatalf("keeps the newest %d notes: %d, first %q", MaxNotes, len(notes), notes[0].Content)
	}

	// update and delete check the owner
	if err := Update(db, 3, notes[0].Id, "x"); err != ErrNotFound {
		t.Fatalf("another user cannot edit: %v", err)
	}
	if err := Delete(db, 3, notes[0].Id); err != ErrNotFound {
		t.Fatalf("another user cannot delete: %v", err)
	}
	if err := Update(db, 2, notes[0].Id, "改过的"); err != nil {
		t.Fatal(err)
	}
	if err := Update(db, 2, notes[0].Id, "改过的"); err != nil {
		t.Fatalf("saving the same text again is fine: %v", err)
	}
	if err := Delete(db, 2, notes[0].Id); err != nil {
		t.Fatal(err)
	}
	if !validScope(db, 2, 7) || validScope(db, 2, 9) || !validScope(db, 2, 0) {
		t.Fatal("scopes: own keys and the account only")
	}
	keys, err := keysWithMemory(db, 2)
	if err != nil || len(keys) != 1 || keys[0].Id != 7 {
		t.Fatalf("keys with their own memory: %v %v", keys, err)
	}
}

func TestPromptBudget(t *testing.T) {
	var notes []Note
	for i := 0; i < 30; i++ {
		notes = append(notes, Note{Content: fmt.Sprintf("%02d%s", i, strings.Repeat("字", 98))})
	}
	p := Prompt(notes)
	if strings.Contains(p, "- 14") || !strings.Contains(p, "- 15") || !strings.Contains(p, "- 29") {
		t.Fatalf("the newest notes that fit are used: %q", p[:80])
	}
	if strings.Index(p, "- 15") > strings.Index(p, "- 29") {
		t.Fatal("notes are listed oldest first")
	}
	if Prompt(nil) != "" {
		t.Fatal("no notes, no prompt")
	}
}

func TestModelEligible(t *testing.T) {
	viper.Set("memory", nil)
	t.Cleanup(func() { viper.Set("memory", nil) })
	for _, m := range []string{"gpt-6.1-sol", "gpt-6-luna", "claude-haiku-5-5", "grok-4.7"} {
		if !ModelEligible(m) {
			t.Errorf("%s is a chat model and carries memory", m)
		}
	}
	for _, m := range []string{"gpt-image-2.6-sunburst", "grok-imagine-image", "grok-imagine-video-1.5-lite", "dall-e-3"} {
		if ModelEligible(m) {
			t.Errorf("%s makes images or videos and carries no memory", m)
		}
	}
	// as stored by SaveConfig after an admin edit
	viper.Set("memory", Config{ExcludedModels: []string{"gpt-6-luna"}})
	if ModelEligible("gpt-6-luna") || !ModelEligible("gpt-6.1-sol") {
		t.Fatal("the admin's list is left out")
	}
	// as read from config.yaml after a restart
	viper.Set("memory", map[string]interface{}{"disabled": true})
	if ModelEligible("gpt-6.1-sol") {
		t.Fatal("turned off for the whole site")
	}
}

func TestInject(t *testing.T) {
	msgs := []globals.Message{{Role: "system", Content: "你是助手"}, {Role: "user", Content: "你好"}}
	out := InjectMessages(msgs, "[用户备忘录] x")
	if len(out) != 2 || out[0].Content != "你是助手\n\n[用户备忘录] x" || msgs[0].Content != "你是助手" {
		t.Fatalf("appended to the system message without changing the input: %+v", out)
	}
	out = InjectMessages(msgs[1:], "[用户备忘录] x")
	if len(out) != 2 || out[0].Role != "system" || out[1].Content != "你好" {
		t.Fatalf("a system message is added first: %+v", out)
	}
	if LatestUserText([]globals.Message{{Role: "user", Content: "a"}, {Role: "assistant", Content: "b"}}) != "a" {
		t.Fatal("latest user text")
	}

	// Anthropic: block list with cache_control keeps its blocks; text found
	// next to Claude Code's reminders; tool results ignored
	body := []byte(`{"model":"claude-sonnet-5-5","system":[{"type":"text","text":"sys","cache_control":{"type":"ephemeral"}}],"messages":[{"role":"user","content":[{"type":"text","text":"<system-reminder>x</system-reminder>"},{"type":"text","text":"记住这个项目用 pnpm"}]}],"max_tokens":10}`)
	if got := LatestAnthropicUserText(body); got != "记住这个项目用 pnpm" {
		t.Fatalf("anthropic user text: %q", got)
	}
	updated, err := InjectAnthropicBody(body, "MEM")
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		System   []map[string]interface{} `json:"system"`
		Model    string                   `json:"model"`
		Messages []interface{}            `json:"messages"`
	}
	if err := json.Unmarshal(updated, &req); err != nil {
		t.Fatal(err)
	}
	if len(req.System) != 2 || req.System[0]["cache_control"] == nil || req.System[1]["text"] != "MEM" || req.Model != "claude-sonnet-5-5" || len(req.Messages) != 1 {
		t.Fatalf("memory appended after the cached system blocks: %s", updated)
	}
	for _, tc := range []struct{ in, want string }{
		{`{"messages":[]}`, `MEM`},
		{`{"system":"sys","messages":[]}`, "sys\n\nMEM"},
	} {
		out, err := InjectAnthropicBody([]byte(tc.in), "MEM")
		if err != nil {
			t.Fatal(err)
		}
		var r struct {
			System string `json:"system"`
		}
		_ = json.Unmarshal(out, &r)
		if r.System != tc.want {
			t.Fatalf("system %q from %s", r.System, tc.in)
		}
	}
	toolOnly := []byte(`{"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"1","content":"记住x"}]}]}`)
	if got := LatestAnthropicUserText(toolOnly); got != "" {
		t.Fatalf("tool results are not user text: %q", got)
	}

	// Responses
	rbody := []byte(`{"model":"gpt-6.1-sol","instructions":"be brief","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>x</environment_context>"}]},{"type":"message","role":"user","content":[{"type":"input_text","text":"以后都用中文回答"}]}]}`)
	if got := LatestResponsesUserText(rbody); got != "以后都用中文回答" {
		t.Fatalf("responses user text: %q", got)
	}
	if got := LatestResponsesUserText([]byte(`{"input":"记住a"}`)); got != "记住a" {
		t.Fatalf("string input: %q", got)
	}
	rout, err := InjectResponsesBody(rbody, "MEM")
	if err != nil {
		t.Fatal(err)
	}
	var rr struct {
		Instructions string        `json:"instructions"`
		Input        []interface{} `json:"input"`
	}
	if err := json.Unmarshal(rout, &rr); err != nil || rr.Instructions != "be brief\n\nMEM" || len(rr.Input) != 2 {
		t.Fatalf("instructions appended: %s %v", rout, err)
	}
	rout, _ = InjectResponsesBody([]byte(`{"input":"hi"}`), "MEM")
	if !strings.Contains(string(rout), `"instructions":"MEM"`) {
		t.Fatalf("instructions added: %s", rout)
	}
}

func TestAutoNotesEvictedFirstAndSettingsDefaults(t *testing.T) {
	db := newDB(t)
	s := GetSettings(db, 2)
	if !s.Enabled || !s.Auto || s.Recall {
		t.Fatalf("defaults: %+v", s)
	}
	s.Recall, s.Auto = true, false
	if err := SaveSettings(db, 2, s); err != nil {
		t.Fatal(err)
	}
	if got := GetSettings(db, 2); got.Auto || !got.Recall {
		t.Fatalf("saved: %+v", got)
	}

	if _, err := Add(db, 2, 0, "own note"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxNotes; i++ {
		if _, err := AddAuto(db, 2, 0, fmt.Sprintf("auto note %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	notes, _ := List(db, 2, 0)
	if len(notes) != MaxNotes || notes[0].Content != "own note" || notes[0].Source != "" || notes[1].Source != SourceAuto {
		t.Fatalf("the user's own note must outlive automatic ones: %d notes, first %+v", len(notes), notes[0])
	}
}
