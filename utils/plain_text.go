package utils

import (
	"regexp"
	"strings"
)

var (
	plainFileBlock = regexp.MustCompile("(?s)```file\\n\\[\\[(.*?)]]\\n.*?\\n```")
	plainDataURL   = regexp.MustCompile(`data:[a-zA-Z0-9/+.-]+;base64,[A-Za-z0-9+/=]+`)
	plainMediaLink = regexp.MustCompile(`(?:https?://[^\s()<>"']*?)?/conversation/media/\d+/-?\d+/[0-9a-f]{32}\.[0-9a-f]{32}\.[a-z0-9]{1,10}`)
)

// PlainText is what a person typed in a message: attached files become
// "[附件 name]" and pictures "[图片]". Used for what is given to helper
// models and searches (memory notes, summaries, recall, knowledge base,
// web search), which used to receive whole attached documents and the
// base64 text of pictures: slow, costly, and sometimes refused.
func PlainText(text string) string {
	if !strings.Contains(text, "```file") && !strings.Contains(text, "base64,") && !strings.Contains(text, "/conversation/media/") {
		return strings.TrimSpace(text)
	}
	text = plainFileBlock.ReplaceAllString(text, "[附件 $1]")
	text = plainDataURL.ReplaceAllString(text, "[图片]")
	text = plainMediaLink.ReplaceAllString(text, "[图片]")
	return strings.TrimSpace(text)
}
