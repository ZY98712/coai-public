package web

import (
	"strings"
	"testing"
)

func TestSearchQueryLeavesOutFiles(t *testing.T) {
	msg := "```file\n[[report.pdf]]\n" + strings.Repeat("内容", 5000) + "\n```\n\n帮我查一下 data:image/png;base64," + strings.Repeat("A", 4000) + " 今天上海的天气"
	q := searchQuery(msg)
	if strings.Contains(q, "内容内容") || strings.Contains(q, "base64") || !strings.Contains(q, "今天上海的天气") {
		t.Fatalf("query: %q", q)
	}
	if len([]rune(searchQuery(strings.Repeat("长", 1000)))) != 300 {
		t.Fatal("at most 300 characters")
	}
}
