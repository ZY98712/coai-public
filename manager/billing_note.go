package manager

import (
	"chat/auth"
	"chat/globals"
	"fmt"
	"regexp"
	"strings"

	"github.com/gin-gonic/gin"
)

// A sub-key can ask for a line at the end of each chat completion reply
// telling the points held for the request and what was actually charged,
// so chat apps (Cherry Studio, Chatbox ...) show it to the user. Apps send
// the reply back as history, so the line is removed from incoming messages.

const billingNotePrefix = "\n\n> 本次扣费 "

var billingNotePattern = regexp.MustCompile(`\n\n> 本次扣费 [0-9.]+ 点[^\n]*$`)

func wantsBillingNote(c *gin.Context, form RelayForm) bool {
	t := auth.GetTokenContext(c)
	return t != nil && t.BillingNote && !form.Official
}

// billingNote is the line appended to a reply.
func billingNote(frozen, charged, balance float32) string {
	var b strings.Builder
	b.WriteString(billingNotePrefix)
	b.WriteString(fmt.Sprintf("%.2f 点", charged))
	switch {
	case frozen > 0 && charged <= frozen:
		b.WriteString(fmt.Sprintf("（生成前预冻结 %.2f 点，已退回 %.2f 点）", frozen, frozen-charged))
	case frozen > 0:
		b.WriteString(fmt.Sprintf("（生成前预冻结 %.2f 点，超出部分已按实际用量扣除）", frozen))
	}
	b.WriteString(fmt.Sprintf("，当前余额 %.2f 点", balance))
	return b.String()
}

// stripBillingNotes removes notes added to earlier replies from the history
// a client sends back.
func stripBillingNotes(messages []globals.Message) []globals.Message {
	for i := range messages {
		if messages[i].Role == globals.Assistant && strings.Contains(messages[i].Content, billingNotePrefix) {
			messages[i].Content = billingNotePattern.ReplaceAllString(messages[i].Content, "")
		}
	}
	return messages
}
