package utils

import (
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strings"
)

// When a provider's gateway fails (Cloudflare 502/524 pages, nginx error
// pages, a firewall block), the answer is a web page instead of API data.
// It used to be shown to the user as a wall of HTML. Now it is replaced by
// a short message with the status code and what it usually means.

var htmlTitle = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// LooksLikeHTML tells whether a response body is a web page.
func LooksLikeHTML(body string) bool {
	head := body
	if len(head) > 1024 {
		head = head[:1024]
	}
	head = strings.ToLower(strings.TrimSpace(head))
	return strings.HasPrefix(head, "<!doctype html") || strings.HasPrefix(head, "<html") ||
		(strings.HasPrefix(head, "<") && (strings.Contains(head, "<head") || strings.Contains(head, "<body") || strings.Contains(head, "<title")))
}

// UpstreamHTMLMessage is the message shown instead of the page.
func UpstreamHTMLMessage(status int, body string) string {
	title := ""
	if m := htmlTitle.FindStringSubmatch(body); m != nil {
		title = strings.Join(strings.Fields(html.UnescapeString(m[1])), " ")
		if r := []rune(title); len(r) > 80 {
			title = string(r[:80])
		}
	}
	hint := ""
	switch {
	case status == 403:
		hint = "通常是服务商的防火墙拦截了这次请求，"
	case status == 404:
		hint = "接口地址不对（渠道配置问题），"
	case status == 413:
		hint = "这次发送的内容太大，"
	case status == 429:
		hint = "服务商那边请求太多，"
	case status == 502 || status == 503 || status == 504 || (status >= 520 && status <= 530):
		hint = "通常是服务商的网关故障或超时，"
	}
	code := fmt.Sprintf("HTTP %d", status)
	if title != "" {
		code += "，" + title
	}
	return fmt.Sprintf("上游服务暂时不可用（%s）：服务商返回了一个网页而不是接口数据，%s本次没有扣点，请稍后再试；一直这样请联系客服。", code, hint)
}

// UpstreamHTMLErrorBody is a JSON error body (the shape both OpenAI and
// Anthropic errors have) carrying that message, used instead of the page.
func UpstreamHTMLErrorBody(status int, body string) string {
	data, _ := json.Marshal(map[string]interface{}{
		"type": "error",
		"error": map[string]string{
			"type":    "upstream_unavailable",
			"message": UpstreamHTMLMessage(status, body),
		},
	})
	return string(data)
}
