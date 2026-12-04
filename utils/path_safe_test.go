package utils

import (
	"chat/globals"
	"testing"
)

func TestDownloadNamesAndPaths(t *testing.T) {
	if !IsDownloadHash(RandomHex(16)) || !IsDownloadHash(Sha2Encrypt("x")) {
		t.Fatal("names this site makes")
	}
	for _, bad := range []string{"", "../config", "..%2fconfig", "ABCDEF0123456789ABCDEF0123456789", "abc", "0123456789abcdef0123456789abcdef/../x"} {
		if IsDownloadHash(bad) {
			t.Fatalf("%q", bad)
		}
	}
	for in, want := range map[string]string{
		"../../etc/passwd": "_.._etc_passwd", "我的文章": "我的文章", "..": "article", "a\x00b": "ab", " ./x ": "_x",
	} {
		if got := SafeFileName(in, "article"); got != want {
			t.Fatalf("%q → %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"src/main.go": "src/main.go", "./a/../b.txt": "b.txt", "../x": "", "/etc/x": "", "a/../../x": "", "..\\x": "", "": "",
	} {
		if got := SafeRelativePath(in); got != want {
			t.Fatalf("%q → %q, want %q", in, got, want)
		}
	}
}

func TestRetriesCountAPictureOnce(t *testing.T) {
	b := NewBuffer("gpt-4o", nil, testCharge(globals.TokenBilling))
	img := &Image{Content: "https://example.com/a.png"}
	before := b.InputTokens
	b.AddImage(img)
	once := b.InputTokens
	b.AddImage(img) // the same picture, sent again by a retry
	if b.InputTokens != once || len(b.Images) != 1 {
		t.Fatalf("counted twice: %d → %d → %d", before, once, b.InputTokens)
	}
	b.AddImage(&Image{Content: "https://example.com/b.png"})
	if len(b.Images) != 2 {
		t.Fatal("another picture counts")
	}
}

func TestCachePricesByFamily(t *testing.T) {
	read := 8000
	usage := globals.TokenUsage{CacheReadTokens: &read}
	for model, want := range map[string]float32{
		"grok-4.7":     2000 + 8000*0.25,
		"grok-4.3":     2000 + 8000*0.16,
		"grok-4.8":     2000 + 8000*0.25, // a newer Grok 4: the smallest discount of the family
		"gpt-6.2-sol":  2000 + 8000*0.05,
		"gpt-6.3-sol":  2000 + 8000*0.1, // newer GPT: 0.1x
		"gpt-7-astra":  2000 + 8000*0.1,
		"gemini-4-xe":  2000 + 8000*0.1,
		"llama-9":      10000, // unknown family: full price
		"grok-imagine": 10000,
	} {
		if got := BilledInputTokens(model, usage, 10000); got < want-0.5 || got > want+0.5 {
			t.Errorf("%s: %v, want %v", model, got, want)
		}
	}
	if !isOpenAILongContextModel("gpt-6.3-sol") || !isXAILongContextModel("grok-4.8") || isXAILongContextModel("grok-imagine-video") || isOpenAILongContextModel("gpt-4o") {
		t.Fatal("long-context rules by family")
	}
	if !openAIChargesCacheWrites("gpt-7-astra") || openAIChargesCacheWrites("gpt-5.5") || openAIChargesCacheWrites("grok-4.7") {
		t.Fatal("cache writes from GPT-5.6 on")
	}
}

func TestPlainTextDropsAttachments(t *testing.T) {
	in := "```file\n[[report.pdf]]\nlong text of the report\nmore\n```\n\n帮我总结 ![p](data:image/png;base64,QUJDRA==) 和 /conversation/media/1/2/" +
		"0123456789abcdef0123456789abcdef.0123456789abcdef0123456789abcdef.jpg"
	if got := PlainText(in); got != "[附件 report.pdf]\n\n帮我总结 ![p]([图片]) 和 [图片]" {
		t.Fatalf("%q", got)
	}
	if PlainText("  just words ") != "just words" {
		t.Fatal("plain")
	}
}
