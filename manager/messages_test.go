package manager

import (
	"bytes"
	"chat/adapter/claude"
	"chat/channel"
	"chat/globals"
	"chat/utils"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// the relay builds the Claude API address through claude.Upstream (19.64)
func TestUpstreamMessagesURL(t *testing.T) {
	url := func(endpoint, suffix string) string {
		p, err := claude.Upstream{Platform: claude.PlatformAnthropic, Endpoint: endpoint, Secret: "k"}.
			Prepare(context.Background(), "m", []byte(`{}`), false, suffix, "", "")
		if err != nil {
			t.Fatal(err)
		}
		return p.URL
	}
	for _, endpoint := range []string{"https://api.anthropic.com", "https://api.anthropic.com/", "https://api.anthropic.com/v1", " https://api.anthropic.com/v1/ "} {
		if got := url(endpoint, ""); got != "https://api.anthropic.com/v1/messages" {
			t.Errorf("%q -> %q", endpoint, got)
		}
	}
	if got := url("https://api.anthropic.com", "/count_tokens"); got != "https://api.anthropic.com/v1/messages/count_tokens" {
		t.Errorf("count_tokens: %q", got)
	}
}

func TestReplaceModelKeepsOtherFields(t *testing.T) {
	in := []byte(`{"model":"alias","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"hi"}],"thinking":{"type":"adaptive"}}`)
	out, err := replaceModel(in, "claude-sonnet-5-5")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]interface{}
	json.Unmarshal(out, &got)
	if got["model"] != "claude-sonnet-5-5" || got["max_tokens"] != float64(100) || got["stream"] != true || got["thinking"] == nil {
		t.Fatalf("fields changed: %s", out)
	}
}

func TestCollectTextSkipsBase64(t *testing.T) {
	var b strings.Builder
	collectText(json.RawMessage(`[{"role":"user","content":[{"type":"text","text":"hello"},{"type":"image","source":{"type":"base64","data":"QUJDREVG"}}]}]`), &b)
	if !strings.Contains(b.String(), "hello") || strings.Contains(b.String(), "QUJDREVG") {
		t.Fatalf("collected: %q", b.String())
	}
}

const sampleStream = "event: message_start\n" +
	`data: {"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":10,"cache_read_input_tokens":1000,"cache_creation_input_tokens":200,"cache_creation":{"ephemeral_5m_input_tokens":150,"ephemeral_1h_input_tokens":50},"output_tokens":1}}}` + "\n\n" +
	"event: content_block_delta\n" +
	`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}` + "\n\n" +
	"event: message_delta\n" +
	`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":30}}` + "\n\n" +
	"event: message_stop\n" +
	`data: {"type":"message_stop"}` + "\n\n"

func testBuffer(model string) *utils.Buffer {
	return utils.NewBuffer(model, []globals.Message{{Role: globals.User, Content: "x"}},
		&channel.Charge{Type: globals.TokenBilling, Models: []string{model}, Input: 1, Output: 2})
}

// 10 plain + 150*1.25 + 50*2 + 1000*0.05 (Sonnet 5.5 cache hits) = 347.5
// input-equivalent tokens at 1 point/1K, plus 30 output tokens at 2/1K.
const wantSonnetQuota = 0.3475 + 0.06

func TestRelayMessagesStreamPassesThroughAndBills(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(sampleStream)), Header: http.Header{}}
	buffer := testBuffer("claude-sonnet-5-5")
	if err := relayMessagesStream(c, resp, buffer, func() {}); err != nil {
		t.Fatal(err)
	}

	if w.Body.String() != sampleStream {
		t.Fatalf("the stream must be passed through unchanged:\n%s", w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type: %q", ct)
	}
	if buffer.CountInputToken() != 1210 || buffer.CountOutputToken(false) != 30 {
		t.Fatalf("usage: in %d out %d", buffer.CountInputToken(), buffer.CountOutputToken(false))
	}
	if math.Abs(float64(buffer.GetQuota())-wantSonnetQuota) > 1e-4 {
		t.Fatalf("quota: got %v want %v", buffer.GetQuota(), wantSonnetQuota)
	}
	if buffer.UsageSource() != "upstream" {
		t.Fatalf("usage source: %s", buffer.UsageSource())
	}
}

func TestRelayMessagesJSONBills(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body := `{"id":"msg_1","type":"message","content":[{"type":"text","text":"Hello"}],"usage":{"input_tokens":10,"cache_read_input_tokens":1000,"cache_creation_input_tokens":200,"cache_creation":{"ephemeral_5m_input_tokens":150,"ephemeral_1h_input_tokens":50},"output_tokens":30}}`
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
	buffer := testBuffer("claude-sonnet-5-5")
	if err := relayMessagesJSON(c, resp, buffer, false); err != nil {
		t.Fatal(err)
	}
	if w.Body.String() != body {
		t.Fatal("the body must be passed through unchanged")
	}
	if math.Abs(float64(buffer.GetQuota())-wantSonnetQuota) > 1e-4 {
		t.Fatalf("quota: got %v want %v", buffer.GetQuota(), wantSonnetQuota)
	}
}

func TestRelayMessagesStreamWithoutUsageEstimates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	// The stream ends before message_start usage arrives (e.g. cut off).
	partial := "event: content_block_delta\n" + `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"Hello there, this is a partial answer"}}` + "\n\n"
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(partial)), Header: http.Header{}}
	buffer := testBuffer("claude-sonnet-5-5")
	relayMessagesStream(c, resp, buffer, func() {})

	if buffer.IsEmpty() || buffer.CountOutputToken(false) == 0 || buffer.GetQuota() <= 0 {
		t.Fatalf("partial output must still be estimated and charged: out %d quota %v", buffer.CountOutputToken(false), buffer.GetQuota())
	}
	if buffer.UsageSource() == "upstream" {
		t.Fatal("usage must be marked as estimated")
	}
}

func TestToolOnlyReplyIsStillSettled(t *testing.T) {
	buffer := testBuffer("claude-sonnet-5-5")
	in, out := 1200, 40
	writeMessagesResult(buffer, &claude.ResponseUsage{InputTokens: &in, OutputTokens: &out}, "")
	if buffer.IsEmpty() {
		t.Fatal("a reply with only tool calls (usage reported) must not skip settlement")
	}
	// nothing at all came back (an error before the answer started): not charged (19.67)
	empty := testBuffer("claude-sonnet-5-5")
	writeMessagesResult(empty, nil, "")
	if !empty.IsEmpty() {
		t.Fatal("no text and no usage must leave nothing to charge")
	}
}

// message_start already reports output_tokens 1; a stream cut after it
// (client pressed ESC, network cut) must not be billed as one token.
func TestRelayMessagesStreamCutAfterStartEstimates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	answer := strings.Repeat("这是一段已经收到的回答内容，用来估算输出。", 40)
	stream := "event: message_start\n" + `data: {"type":"message_start","message":{"usage":{"input_tokens":2000,"output_tokens":1}}}` + "\n\n" +
		"event: content_block_delta\n" + `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"` + answer + `"}}` + "\n\n"
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(stream)), Header: http.Header{}}
	buffer := testBuffer("claude-sonnet-5-5")
	relayMessagesStream(c, resp, buffer, func() {})
	if out := buffer.CountOutputToken(false); out < 200 {
		t.Fatalf("output billed as %d tokens for %d characters received", out, len([]rune(answer)))
	}
	if in := buffer.CountInputToken(); in != 2000 {
		t.Fatalf("input from message_start: %d", in)
	}

	// with the final message_delta the reported count is used as is
	full := stream + "event: message_delta\n" + `data: {"type":"message_delta","usage":{"output_tokens":5000}}` + "\n\n"
	resp = &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(full)), Header: http.Header{}}
	buffer = testBuffer("claude-sonnet-5-5")
	relayMessagesStream(c, resp, buffer, func() {})
	if out := buffer.CountOutputToken(false); out != 5000 {
		t.Fatalf("reported output: %d", out)
	}
}

// Anthropic's web search (Claude Code's WebSearch) costs $10 per 1,000
// searches on top of the tokens: charged at the site's rate.
func TestWebSearchFeeIsCharged(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	stream := "event: message_start\n" + `data: {"type":"message_start","message":{"usage":{"input_tokens":1000,"output_tokens":1}}}` + "\n\n" +
		"event: content_block_delta\n" + `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"查到了"}}` + "\n\n" +
		"event: message_delta\n" + `data: {"type":"message_delta","usage":{"output_tokens":100,"server_tool_use":{"web_search_requests":3}}}` + "\n\n"
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewBufferString(stream)), Header: http.Header{}}
	buffer := testBuffer("claude-sonnet-5-5")
	relayMessagesStream(c, resp, buffer, func() {})
	want := float32(3 * 0.01 * utils.UpstreamPointsPerUSD)
	if got := buffer.ExtraQuota(); math.Abs(float64(got-want)) > 1e-4 {
		t.Fatalf("web search fee %.4f, want %.4f", got, want)
	}
	plain := testBuffer("claude-sonnet-5-5")
	usage := buffer.Usage
	plain.WriteChunk(&globals.Chunk{Usage: &usage})
	if buffer.GetQuota()-plain.GetQuota() < want-1e-3 {
		t.Fatal("the fee is part of the charge")
	}
}

func TestResponsesWebSearchCalls(t *testing.T) {
	out := []json.RawMessage{json.RawMessage(`{"type":"web_search_call","id":"ws_1"}`), json.RawMessage(`{"type":"message"}`), json.RawMessage(`{"type":"web_search_call"}`)}
	if n := webSearchCalls(out); n != 2 {
		t.Fatalf("calls: %d", n)
	}
}
