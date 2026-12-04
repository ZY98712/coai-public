package utils

import "regexp"

var inlineImageData = regexp.MustCompile(`data:image/[a-zA-Z0-9.+-]+;base64,[A-Za-z0-9+/=]+`)

// EstimatedImageTokens is the local estimate for one inline image (a
// 1024x1024 image in 512px tiles: 85 + 170*4). Upstream usage, when
// reported, replaces local estimates at settlement.
const EstimatedImageTokens = 765

// CountInlineImages counts base64 image payloads in content.
func CountInlineImages(content string) int {
	return len(inlineImageData.FindAllStringIndex(content, -1))
}

// StripInlineImageData replaces base64 image payloads with a short marker so
// local token estimates only count real text.
func StripInlineImageData(content string) string {
	return inlineImageData.ReplaceAllString(content, "data:image;base64,")
}

var inlineImageMarkdown = regexp.MustCompile(`!\[[^\]]*\]\(data:image/[a-zA-Z0-9.+-]+;base64,[A-Za-z0-9+/=]+\)`)

// ReplaceInlineImageMarkdown replaces markdown images whose source is inline
// base64 data with marker; remaining inline data URLs are stripped as well.
func ReplaceInlineImageMarkdown(content, marker string) string {
	content = inlineImageMarkdown.ReplaceAllString(content, marker)
	return StripInlineImageData(content)
}
