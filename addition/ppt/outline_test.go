package ppt

import (
	"strings"
	"testing"
)

func TestParseOutlineFromAFencedReply(t *testing.T) {
	reply := "好的，这是大纲：\n```json\n" + `{
  "title": "新能源汽车行业分析",
  "subtitle": "2026 年市场概览",
  "slides": [
    {"layout": "section", "title": "第一部分：市场"},
    {"layout": "bullets", "title": "市场规模", "bullets": ["销量增长 35%", "渗透率超过 50%", ""], "notes": "强调增长"},
    {"layout": "two_column", "title": "优势与挑战", "left": {"heading": "优势", "bullets": ["成本下降"]}, "right": {"heading": "挑战", "bullets": ["充电设施"]}},
    {"layout": "stats", "title": "关键数据", "stats": [{"value": "35%", "label": "销量增长"}, {"value": "1200万", "label": "年销量"}]},
    {"layout": "timeline", "title": "发展历程", "steps": [{"title": "2015", "text": "起步"}, {"title": "2020", "text": "加速"}, {"title": "2026", "text": "普及"}]},
    {"layout": "quote", "quote": "电动化是不可逆的趋势", "author": ""}
  ],
  "closing": "谢谢"
}` + "\n```\n希望对你有帮助！"

	o, err := ParseOutline(reply)
	if err != nil {
		t.Fatal(err)
	}
	if o.Title != "新能源汽车行业分析" || len(o.Slides) != 6 || o.Closing != "谢谢" {
		t.Fatalf("outline: %+v", o)
	}
	if got := o.Slides[1].Bullets; len(got) != 2 {
		t.Fatalf("empty bullets should be dropped: %q", got)
	}
	want := []string{LayoutSection, LayoutBullets, LayoutTwoColumn, LayoutStats, LayoutTimeline, LayoutQuote}
	for i, s := range o.Slides {
		if s.Layout != want[i] {
			t.Errorf("slide %d layout %q, want %q", i, s.Layout, want[i])
		}
	}
}

func TestCleanFixesLayoutsTheAppCannotDraw(t *testing.T) {
	o, err := ParseOutline(`{"title":"T","slides":[
		{"layout":"chart","title":"Unknown layout","bullets":["a"]},
		{"layout":"two_column","title":"Half","left":{"heading":"L","bullets":["l1","l2"]}},
		{"layout":"stats","title":"One stat","stats":[{"value":"1","label":"x"}],"bullets":["fallback"]},
		{"layout":"section","title":""},
		{"layout":"quote","quote":""},
		{"layout":"TIMELINE","title":"Steps","steps":[{"title":"a"},{"title":"b"}]}
	]}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Slides) != 4 {
		t.Fatalf("empty section and empty quote should be dropped, got %d slides: %+v", len(o.Slides), o.Slides)
	}
	if o.Slides[0].Layout != LayoutBullets {
		t.Error("unknown layouts become bullets")
	}
	if o.Slides[1].Layout != LayoutBullets || len(o.Slides[1].Bullets) != 2 {
		t.Errorf("a two-column slide with one column becomes bullets: %+v", o.Slides[1])
	}
	if o.Slides[2].Layout != LayoutBullets {
		t.Error("stats with fewer than two numbers become bullets")
	}
	if o.Slides[3].Layout != LayoutTimeline {
		t.Error("layout names are case-insensitive")
	}
}

func TestCleanClipsLongText(t *testing.T) {
	long := strings.Repeat("长", 500)
	bullets := `"` + strings.Repeat(`a","`, 20) + `a"`
	o, err := ParseOutline(`{"title":"` + long + `","slides":[{"layout":"bullets","title":"x","bullets":[` + bullets + `]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(o.Title)); n > 81 {
		t.Errorf("title not clipped: %d runes", n)
	}
	if len(o.Slides[0].Bullets) != 7 {
		t.Errorf("bullets capped at 7, got %d", len(o.Slides[0].Bullets))
	}
}

func TestParseOutlineErrors(t *testing.T) {
	for _, reply := range []string{"", "sorry, I cannot help", `{"title":"x","slides":[]}`, `{"title": "x", "slides": [`} {
		if _, err := ParseOutline(reply); err == nil {
			t.Errorf("expected an error for %q", reply)
		}
	}
}

func TestRequestValidation(t *testing.T) {
	ok := Request{Model: " gpt-6-sol ", Topic: " 人工智能 ", Pages: 10}
	if err := ok.Validate(); err != nil || ok.Model != "gpt-6-sol" || ok.Topic != "人工智能" {
		t.Fatalf("valid request: %v %+v", err, ok)
	}
	bad := []Request{
		{Model: "", Topic: "x", Pages: 10},
		{Model: "m", Topic: " ", Pages: 10},
		{Model: "m", Topic: "x", Pages: 2},
		{Model: "m", Topic: "x", Pages: 31},
		{Model: "m", Topic: strings.Repeat("x", 301), Pages: 10},
	}
	for _, r := range bad {
		if err := r.Validate(); err == nil {
			t.Errorf("expected an error for %+v", r)
		}
	}
	p := ok.Prompt()
	if !strings.Contains(p, "人工智能") || !strings.Contains(p, "Number of content slides: 10") {
		t.Fatal("prompt must include the topic and slide count")
	}
}
