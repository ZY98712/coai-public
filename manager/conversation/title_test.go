package conversation

import (
	"strings"
	"testing"
)

func TestConversationTitle(t *testing.T) {
	img := "```file\n[[image.jpg]]\ndata:image/jpeg;base64," + strings.Repeat("/9j/4AAQ", 50) + "\n```"
	doc := "```file\n[[合同.pdf]]\n第一条 甲方……\n第二条\n```"
	cases := []struct{ in, want string }{
		{"你好，帮我写个周报", "你好，帮我写个周报"},
		{img + "\n\n这张图里是什么？", "这张图里是什么？"},
		{img + "\n\n", "图片"},
		{img + "\n\n" + img + "\n\n", "图片"},
		{doc + "\n\n", "合同.pdf"},
		{doc + "\n\n" + img + "\n\n  总结一下\n要点 ", "总结一下 要点"},
		{"", ""},
	}
	for _, c := range cases {
		if got := conversationTitle(c.in); got != c.want {
			t.Errorf("conversationTitle(%.40q) = %q, want %q", c.in, got, c.want)
		}
	}
}
