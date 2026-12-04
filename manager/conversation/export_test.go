package conversation

import (
	"archive/zip"
	"bytes"
	"chat/globals"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"io"
	"strings"
	"testing"
)

func pngDataURL(t *testing.T, w, h int) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 99, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestExportMarkdownAndWord(t *testing.T) {
	pic := pngDataURL(t, 1200, 600)
	c := &Conversation{Name: "季度 <总结> & 计划", Model: "claude-sonnet-5-5", Message: []globals.Message{
		{Role: globals.User, Content: "画一张图，再写段代码"},
		{Role: globals.Assistant, Content: "## 结果\n\n![image](" + pic + ")\n\n- 第一点 **重点**\n\n```go\nfmt.Println(\"<hi>\")\n```\n收尾\x01"},
	}}
	md := string(exportMarkdown(c))
	if !strings.HasPrefix(md, "# 季度 <总结> & 计划") || !strings.Contains(md, "## 我\n\n画一张图") || !strings.Contains(md, "## AI（claude-sonnet-5-5）") || !strings.Contains(md, pic) {
		t.Fatalf("markdown: %s", md[:200])
	}

	data, err := exportDocx(c)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal("not a zip:", err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		b, _ := io.ReadAll(r)
		files[f.Name] = string(b)
	}
	doc := files["word/document.xml"]
	for _, want := range []string{"季度 &lt;总结&gt; &amp; 计划", "画一张图，再写段代码", `w:val="Code"`, "fmt.Println(&quot;&lt;hi&gt;&quot;)", "• 第一点 重点", `r:embed="rIdImg1"`, `cx="5486400" cy="2743200"`} {
		if !strings.Contains(doc, want) {
			t.Fatalf("document.xml lacks %q", want)
		}
	}
	if strings.Contains(doc, "\x01") || strings.Contains(doc, "base64") {
		t.Fatal("control characters and picture text are not written")
	}
	if _, ok := files["word/media/image1.png"]; !ok || !strings.Contains(files["word/_rels/document.xml.rels"], "media/image1.png") {
		t.Fatal("the picture is embedded")
	}
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "word/styles.xml"} {
		if files[name] == "" {
			t.Fatalf("missing %s", name)
		}
	}
}
