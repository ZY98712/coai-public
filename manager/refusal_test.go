package manager

import (
	"chat/auth"
	"chat/channel"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// 19.96: a request Anthropic's safeguards declined before anything was
// shown is not charged; declined before any output, Anthropic bills only
// bio / frontier_llm / reasoning_extraction, noted as a loss.

func refusalStream(category string, output int, text string) string {
	cat := "null"
	if category != "" {
		cat = `"` + category + `"`
	}
	s := `event: message_start
data: {"type":"message_start","message":{"usage":{"input_tokens":2,"cache_creation_input_tokens":41741,"cache_read_input_tokens":0,"output_tokens":1}}}

`
	if text != "" {
		s += `event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"` + text + `"}}

`
	}
	s += `event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"refusal","stop_sequence":null,"stop_details":{"type":"refusal","category":` + cat + `,"explanation":null}},"usage":{"output_tokens":` + itoa(output) + `}}

event: message_stop
data: {"type":"message_stop"}

`
	return s
}

func itoa(n int) string { return strconv.Itoa(n) }

func relayRefusal(t *testing.T, body string) (*gin.Context, bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
	buffer := testBuffer("claude-opus-5-5")
	if err := relayMessagesStream(c, resp, buffer, func() {}); err != nil {
		t.Fatal(err)
	}
	_, refused := c.Get(refusalKey)
	return c, refused
}

// refusalOutcome relays a refusal and settles it: the balance after, the
// usage rows and the loss rows with their points.
func refusalOutcome(t *testing.T, category string, output int, siteCovers bool) (balance float64, usageRows, lossRows int, lossPoints float64) {
	t.Helper()
	withSiteConfig(t, false)
	channel.SystemInstance.Site.ViolationFree = siteCovers
	uc, db := newUsageContext(t)
	auth.CreateLossTable(db)
	user := &auth.User{Username: "alice"}
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(refusalStream(category, output, ""))), Header: http.Header{}}
	buffer := testBuffer("claude-opus-5-5")
	if err := relayMessagesStream(c, resp, buffer, func() {}); err != nil {
		t.Fatal(err)
	}
	v, ok := c.Get(refusalKey)
	if !ok || !buffer.IsEmpty() || buffer.FinishReason() != "content_filter" {
		t.Fatalf("%s: a refusal before anything was shown (marked %v, empty %v)", category, ok, buffer.IsEmpty())
	}
	noteRefusal(db, user, buffer, v.(messagesStop))
	CollectQuota(uc, user, buffer, false, nil, nil)
	_ = db.QueryRow(`SELECT quota FROM quota WHERE user_id = 1`).Scan(&balance)
	_ = db.QueryRow(`SELECT COUNT(*) FROM usage_log`).Scan(&usageRows)
	_ = db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(points), 0) FROM usage_loss`).Scan(&lossRows, &lossPoints)
	return
}

// 2 plain + 41741 written to the cache at 1.25x, 1 point per 1K input
const refusedPromptPoints = (2 + 41741*1.25) / 1000

func TestRefusalBeforeOutputIsFree(t *testing.T) {
	// Anthropic does not bill these before any output: free, no loss
	for _, category := range []string{"cyber", "general_harms", ""} {
		balance, usageRows, lossRows, _ := refusalOutcome(t, category, 0, false)
		if balance != 100 || usageRows != 0 || lossRows != 0 {
			t.Fatalf("%q: balance %v, usage rows %d, loss rows %d", category, balance, usageRows, lossRows)
		}
	}
}

// 19.98: the categories Anthropic bills are the user's (user agreement);
// with "violation_free" on, the site pays them (a loss)
func TestBilledRefusalIsTheUsers(t *testing.T) {
	for _, category := range []string{"bio", "frontier_llm", "reasoning_extraction"} {
		balance, usageRows, lossRows, _ := refusalOutcome(t, category, 0, false)
		if math.Abs((100-balance)-refusedPromptPoints) > 1e-3 || usageRows != 1 || lossRows != 0 {
			t.Fatalf("%s: charged %v (want %v), usage rows %d, loss rows %d", category, 100-balance, refusedPromptPoints, usageRows, lossRows)
		}
		balance, usageRows, lossRows, points := refusalOutcome(t, category, 0, true)
		if balance != 100 || usageRows != 0 || lossRows != 1 || math.Abs(points-refusedPromptPoints) > 1e-3 {
			t.Fatalf("%s with the switch on: balance %v, usage rows %d, loss rows %d (%v points)", category, balance, usageRows, lossRows, points)
		}
	}
}

func TestRefusalAfterThinkingIsTheUsers(t *testing.T) {
	// the model thought (5 output tokens, nothing shown) and declined:
	// Anthropic bills it, so does the site
	balance, usageRows, lossRows, _ := refusalOutcome(t, "cyber", 5, false)
	want := refusedPromptPoints + 5*2.0/1000 // testBuffer: 2 points per 1K output
	if math.Abs((100-balance)-want) > 1e-3 || usageRows != 1 || lossRows != 0 {
		t.Fatalf("charged %v (want %v), usage rows %d, loss rows %d", 100-balance, want, usageRows, lossRows)
	}
	balance, _, lossRows, _ = refusalOutcome(t, "cyber", 5, true)
	if balance != 100 || lossRows != 1 {
		t.Fatalf("switch on: balance %v, loss rows %d", balance, lossRows)
	}
}

func TestRefusalAfterTextIsBilled(t *testing.T) {
	_, refused := relayRefusal(t, refusalStream("cyber", 5, "Here is"))
	if refused {
		t.Fatal("a refusal after part of the answer was shown is billed like any cut answer")
	}
	// and a normal reply is not a refusal
	if _, refused = relayRefusal(t, sampleStream); refused {
		t.Fatal("a normal reply is not a refusal")
	}
}

func TestRefusalWholeAnswer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	body := `{"id":"msg","type":"message","content":[],"stop_reason":"refusal","stop_details":{"type":"refusal","category":"bio","explanation":null},"usage":{"input_tokens":2,"cache_creation_input_tokens":41741,"output_tokens":0}}`
	resp := &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
	buffer := testBuffer("claude-opus-5-5")
	if err := relayMessagesJSON(c, resp, buffer, false); err != nil {
		t.Fatal(err)
	}
	v, ok := c.Get(refusalKey)
	if !ok || v.(messagesStop).Category != "bio" || !buffer.IsEmpty() {
		t.Fatalf("whole answer refused: %v %+v empty %v", ok, v, buffer.IsEmpty())
	}
}
