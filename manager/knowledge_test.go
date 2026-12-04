package manager

import (
	"chat/connection"
	"chat/globals"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"unicode/utf8"
)

func TestChunkText(t *testing.T) {
	if chunkText("  \n ") != nil {
		t.Fatal("blank text has no chunks")
	}
	if got := chunkText("短文"); len(got) != 1 || got[0] != "短文" {
		t.Fatalf("short: %q", got)
	}
	var b strings.Builder
	for i := 0; i < 60; i++ {
		b.WriteString(strings.Repeat("字", 70) + "\n")
	}
	b.WriteString(strings.Repeat("长", 3000)) // one very long line
	chunks := chunkText(b.String())
	if len(chunks) < 8 {
		t.Fatalf("%d chunks", len(chunks))
	}
	total := 0
	for i, c := range chunks {
		n := utf8.RuneCountInString(c)
		if n > knowledgeChunkRunes {
			t.Fatalf("chunk %d has %d runes", i, n)
		}
		total += n
	}
	if total < 60*71+3000 {
		t.Fatalf("text lost: %d", total)
	}
	// each chunk starts with the end of the previous one
	tail := []rune(chunks[0])
	if !strings.HasPrefix(chunks[1], strings.TrimSpace(string(tail[len(tail)-40:]))) {
		t.Fatalf("no overlap: %q / %q", string(tail[len(tail)-40:]), chunks[1][:60])
	}
}

func TestKnowledgeAddSearchDelete(t *testing.T) {
	var calls int32
	upstream := fakeMemoryUpstream(t, &calls)
	defer upstream.Close()
	db, user := memoryTestDB(t, upstream)
	connection.CreateKnowledgeTables(db)

	if _, err := addKnowledge(db, user, "空.txt", "   "); err == nil {
		t.Fatal("empty document")
	}
	shop, err := addKnowledge(db, user, "店铺手册.pdf", "我们的电商店铺七天无理由退货，运费由买家承担。")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := addKnowledge(db, user, "天气.txt", "本地天气：冬天常下雨。"); err != nil {
		t.Fatal(err)
	}
	docs, _ := listKnowledge(db, 2)
	if len(docs) != 2 || docs[0].Name != "天气.txt" || docs[1].Chunks != 1 {
		t.Fatalf("docs: %+v", docs)
	}

	prompt := knowledgePrompt(db, user, "电商退货的运费谁出")
	if !strings.Contains(prompt, "【店铺手册.pdf】") || !strings.Contains(prompt, "七天无理由") || strings.Contains(prompt, "下雨") {
		t.Fatalf("prompt: %q", prompt)
	}
	if knowledgePrompt(db, user, "随便聊聊") != "" {
		t.Fatal("unrelated question brings nothing")
	}

	// three index calls and two searches of 12,000 tokens, charged to the user
	var rows int
	var charged float64
	db.QueryRow(`SELECT COUNT(*), SUM(quota) FROM usage_log WHERE model = 'text-embedding-3-small'`).Scan(&rows, &charged)
	if rows != 4 || charged < 0.12 || balance(t, db) >= 100 {
		t.Fatalf("charged to the user: %d rows, %v points, balance %v", rows, charged, balance(t, db))
	}

	if err := deleteKnowledge(db, 3, shop.Id); err == nil {
		t.Fatal("another user cannot delete it")
	}
	if err := deleteKnowledge(db, 2, shop.Id); err != nil {
		t.Fatal(err)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM knowledge_chunk`).Scan(&n)
	if n != 1 {
		t.Fatalf("chunks left: %d", n)
	}

	// no balance: nothing indexed, nothing charged
	db.Exec(`UPDATE quota SET quota = 0 WHERE user_id = 2`)
	if _, err := addKnowledge(db, user, "店铺手册.pdf", "电商"); err == nil {
		t.Fatal("indexing needs points")
	}
}

func TestWithKnowledgeKeepsHistory(t *testing.T) {
	segment := []globals.Message{{Role: globals.System, Content: "sys"}, {Role: globals.User, Content: "q1"}, {Role: globals.Assistant, Content: "a1"}, {Role: globals.User, Content: "q2"}}
	out := withKnowledge(segment, "[知识库资料] x")
	if out[0].Content != "sys" || out[1].Content != "q1" || segment[3].Content != "q2" {
		t.Fatalf("only the latest message changes: %+v / %+v", out, segment)
	}
	if out[3].Content != "[知识库资料] x\n\n[用户的问题]\nq2" {
		t.Fatalf("latest: %q", out[3].Content)
	}
}

// 19.71 (the owner's choice): a document that cannot be indexed completely
// costs nothing. The second batch fails here; the first batch's charge is
// given back, and the usage list shows the refund.
func TestKnowledgeRefundsWhenIndexingFails(t *testing.T) {
	var calls int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) > 1 {
			http.Error(w, `{"error":"busy"}`, http.StatusServiceUnavailable)
			return
		}
		var req struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		data := make([]map[string]interface{}, len(req.Input))
		for i := range req.Input {
			data[i] = map[string]interface{}{"index": i, "embedding": []float32{1, 0, 0}}
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": data, "usage": map[string]int{"prompt_tokens": 50000}})
	}))
	defer upstream.Close()
	db, user := memoryTestDB(t, upstream)
	connection.CreateKnowledgeTables(db)
	before := balance(t, db)

	// more than one batch of chunks
	text := strings.Repeat("这是一段用来建立索引的测试文字，内容会被切成很多块。", 2000)
	if _, err := addKnowledge(db, user, "长文档.txt", text); err == nil {
		t.Fatal("the second batch failed: the document must not be saved")
	}
	if atomic.LoadInt32(&calls) < 2 {
		t.Fatalf("the document was one batch only (%d calls)", calls)
	}
	if after := balance(t, db); after < before-0.0001 || after > before+0.0001 {
		t.Fatalf("balance %v -> %v: the first batch was not given back", before, after)
	}
	var net float64
	db.QueryRow(`SELECT COALESCE(SUM(quota), 0) FROM usage_log WHERE user_id = 2`).Scan(&net)
	if net > 0.0001 || net < -0.0001 {
		t.Fatalf("usage list nets %v, want 0 (charge and refund)", net)
	}
}
