package manager

import (
	"chat/globals"
	"encoding/base64"
	"strings"
	"testing"
)

func TestSlimOldImages(t *testing.T) {
	photo := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte(strings.Repeat("p", 3000)))
	history := []globals.Message{
		{Role: globals.User, Content: "看这张照片 " + photo},
		{Role: globals.Assistant, Content: "是一只猫"},
		{Role: globals.User, Content: "它是什么品种"},
		{Role: globals.Assistant, Content: "橘猫"},
		{Role: globals.User, Content: "第二张 " + photo},
		{Role: globals.Assistant, Content: "是一只狗"},
		{Role: globals.User, Content: "今天天气怎么样"},
	}
	out := slimOldImages(history)
	if strings.Contains(out[0].Content, "base64") || !strings.Contains(out[0].Content, "原有 1 张图片") || !strings.HasPrefix(out[0].Content, "看这张照片") {
		t.Fatalf("an old picture is left out: %q", out[0].Content)
	}
	if !strings.Contains(out[4].Content, "base64") {
		t.Fatal("the pictures of the last two questions are kept")
	}
	if !strings.Contains(history[0].Content, "base64") {
		t.Fatal("the stored history is not changed")
	}
	// asking about a picture keeps them all
	history[6].Content = "第一张图里的猫和第二张的狗谁大？"
	if out := slimOldImages(history); !strings.Contains(out[0].Content, "base64") {
		t.Fatal("a question about a picture keeps the pictures")
	}
	// the note of a carried picture does not count as asking about one
	history[6].Content = "再画一只\n\n" + globals.CarriedImageNote + "\n" + photo
	if out := slimOldImages(history); strings.Contains(out[0].Content, "base64") {
		t.Fatal("the carried-picture note is not a question about a picture")
	}
}

func TestAutoEffort(t *testing.T) {
	plain := []globals.Message{{Role: globals.User, Content: "x"}}
	for _, c := range []struct {
		text, want string
	}{
		{"你好", "saving"},
		{"谢谢，明白了", "saving"},
		{"今天周几", "saving"},
		{"为什么天空是蓝色的", ""},
		{"帮我写一封请假邮件", ""},
		{"how do I sort a list", ""},
		{"```go\nfunc main(){}\n```", ""},
		{strings.Repeat("这个问题有点长", 8), ""},
	} {
		if got := autoEffort(c.text, plain); got != c.want {
			t.Fatalf("%q: %q, want %q", c.text, got, c.want)
		}
	}
	withPicture := []globals.Message{{Role: globals.User, Content: "这是啥 data:image/png;base64,AAAA"}}
	if autoEffort("这是啥", withPicture) != "" {
		t.Fatal("a picture in the question keeps the default")
	}
}
