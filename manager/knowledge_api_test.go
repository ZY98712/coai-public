package manager

import (
	"chat/connection"
	"chat/globals"
	"encoding/json"
	"strings"
	"testing"
)

func TestPlainChatTurn(t *testing.T) {
	user := []globals.Message{{Role: globals.User, Content: "hi"}}
	tools := globals.FunctionTools{{}}
	if !plainChatTurn(user, nil) || !plainChatTurn(user, &globals.FunctionTools{}) {
		t.Fatal("a plain chat turn")
	}
	if plainChatTurn(user, &tools) {
		t.Fatal("requests with tools (agents) are left alone")
	}
	if plainChatTurn([]globals.Message{{Role: globals.User, Content: "q"}, {Role: globals.Tool, Content: "r"}}, nil) {
		t.Fatal("a tool result is not a user turn")
	}
}

func TestAnthropicKnowledge(t *testing.T) {
	text := `{"model":"claude-sonnet-5-5","system":"s","messages":[{"role":"user","content":"退货运费谁出？"}]}`
	out, ok := anthropicKnowledge([]byte(text), "[知识库资料] x")
	var req struct {
		System   string `json:"system"`
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	if !ok || json.Unmarshal(out, &req) != nil || req.System != "s" {
		t.Fatalf("string content: %v %s", ok, out)
	}
	var content string
	_ = json.Unmarshal(req.Messages[0].Content, &content)
	if content != "[知识库资料] x\n\n[用户的问题]\n退货运费谁出？" {
		t.Fatalf("content: %q", content)
	}

	blocks := `{"model":"m","messages":[{"role":"user","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA"}},{"type":"text","text":"这是什么"}]}]}`
	out, ok = anthropicKnowledge([]byte(blocks), "[知识库资料] x")
	if !ok || !strings.Contains(string(out), `[{"text":"[知识库资料] x\n\n[用户的问题]\n","type":"text"},{"source"`) {
		t.Fatalf("blocks: passages go first: %s", out)
	}

	for name, body := range map[string]string{
		"tools":       `{"model":"m","tools":[{"name":"t","input_schema":{}}],"messages":[{"role":"user","content":"q"}]}`,
		"tool result": `{"model":"m","messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"x","content":"r"}]}]}`,
		"assistant":   `{"model":"m","messages":[{"role":"user","content":"q"},{"role":"assistant","content":"prefill"}]}`,
	} {
		if anthropicPlainTurn([]byte(body)) {
			t.Fatalf("%s: not a plain chat turn", name)
		}
	}
	if !anthropicPlainTurn([]byte(text)) {
		t.Fatal("plain turn")
	}
}

func TestPromptCacheBeforeKnowledge(t *testing.T) {
	long := strings.Repeat("context ", 800)
	turn := func(q string) []byte {
		return []byte(`{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"` + long + `"},{"role":"assistant","content":"ok"},{"role":"user","content":"[知识库资料] p ` + q + `"}]}`)
	}
	addPromptCache(turn("1"), false, true)
	var req struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	_ = json.Unmarshal(addPromptCache(turn("2"), false, true), &req)
	if !strings.Contains(string(req.Messages[1]["content"]), "cache_control") || strings.Contains(string(req.Messages[2]["content"]), "cache_control") {
		t.Fatalf("the breakpoint goes on the answer before the passages: %s / %s", req.Messages[1]["content"], req.Messages[2]["content"])
	}
}

func TestKnowledgeQueryIgnoresImages(t *testing.T) {
	var calls int32
	upstream := fakeMemoryUpstream(t, &calls)
	defer upstream.Close()
	db, user := memoryTestDB(t, upstream)
	connection.CreateKnowledgeTables(db)
	if _, err := addKnowledge(db, user, "店铺手册.pdf", "电商店铺七天无理由退货。"); err != nil {
		t.Fatal(err)
	}
	if knowledgePrompt(db, user, "data:image/png;base64,"+strings.Repeat("A", 4000)) != "" {
		t.Fatal("an image alone is not a question")
	}
	if p := knowledgePrompt(db, user, "data:image/png;base64,AAAA 电商退货怎么办"); !strings.Contains(p, "七天无理由") {
		t.Fatalf("the text next to an image is the question: %q", p)
	}
}
