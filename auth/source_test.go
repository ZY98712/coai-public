package auth

import "testing"

func TestSourceOf(t *testing.T) {
	cases := []struct {
		from, ref string
		invited   bool
		want      string
	}{
		{"zhihu", "https://www.zhihu.com/question/1", false, "zhihu"},
		{"  XHS ", "", true, "xhs"},           // the link's tag comes first
		{"知乎<script>", "", false, "知乎script"}, // only letters and digits are kept
		{"<>!!", "", false, SourceDirect},
		{"juejin.cn-2026_a", "", false, "juejin.cn-2026_a"},
		{"", "", true, SourceInvite},
		{"", "https://m.v2ex.com/t/123?x=1", false, "ref:v2ex.com"},
		{"", "https://chat.example.com/why.html", false, SourceDirect},    // this site's own page
		{"", "android-app://com.tencent.mm", false, "ref:com.tencent.mm"}, // inside the WeChat app
		{"", "", false, SourceDirect},
	}
	for _, c := range cases {
		if got, _ := SourceOf(c.from, c.ref, c.invited, "chat.example.com"); got != c.want {
			t.Errorf("SourceOf(%q, %q, %v) = %q, want %q", c.from, c.ref, c.invited, got, c.want)
		}
	}
	if got := CleanSource("abcdefghijklmnopqrstuvwxyz0123456789"); len([]rune(got)) != 32 {
		t.Fatalf("at most 32 characters: %q", got)
	}
	if got := cleanLanding("/pricing.html?token=abc"); got != "/pricing.html" {
		t.Fatalf("landing without its query: %q", got)
	}
	if got := cleanLanding("https://evil.example/x"); got != "/x" {
		t.Fatalf("only the path is kept: %q", got)
	}
}
