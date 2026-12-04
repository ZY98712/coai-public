// Package ppt generates presentation outlines with a chat model. The model
// returns structured JSON; the web app lays the slides out and builds the
// .pptx in the browser, so switching themes or downloading again costs no
// extra points.
package ppt

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	MinPages = 3
	MaxPages = 30

	maxTopicLength        = 300
	maxRequirementsLength = 2000
)

// Layouts the web app can draw. Anything else falls back to bullets.
const (
	LayoutBullets   = "bullets"
	LayoutSection   = "section"
	LayoutTwoColumn = "two_column"
	LayoutStats     = "stats"
	LayoutQuote     = "quote"
	LayoutTimeline  = "timeline"
)

type Column struct {
	Heading string   `json:"heading"`
	Bullets []string `json:"bullets"`
}

type Stat struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Step struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

type Slide struct {
	Layout  string   `json:"layout"`
	Title   string   `json:"title"`
	Bullets []string `json:"bullets,omitempty"`
	Left    *Column  `json:"left,omitempty"`
	Right   *Column  `json:"right,omitempty"`
	Stats   []Stat   `json:"stats,omitempty"`
	Quote   string   `json:"quote,omitempty"`
	Author  string   `json:"author,omitempty"`
	Steps   []Step   `json:"steps,omitempty"`
	Notes   string   `json:"notes,omitempty"`
}

type Outline struct {
	Title    string  `json:"title"`
	Subtitle string  `json:"subtitle"`
	Slides   []Slide `json:"slides"`
	Closing  string  `json:"closing"`
}

type Request struct {
	Model        string `json:"model"`
	Topic        string `json:"topic"`
	Pages        int    `json:"pages"`
	Requirements string `json:"requirements"`
}

func (r *Request) Validate() error {
	r.Model = strings.TrimSpace(r.Model)
	r.Topic = strings.TrimSpace(r.Topic)
	r.Requirements = strings.TrimSpace(r.Requirements)
	if r.Model == "" {
		return errors.New("please choose a model")
	}
	if r.Topic == "" {
		return errors.New("please enter a topic")
	}
	if utf8.RuneCountInString(r.Topic) > maxTopicLength {
		return fmt.Errorf("the topic can be at most %d characters", maxTopicLength)
	}
	if utf8.RuneCountInString(r.Requirements) > maxRequirementsLength {
		return fmt.Errorf("the requirements can be at most %d characters", maxRequirementsLength)
	}
	if r.Pages < MinPages || r.Pages > MaxPages {
		return fmt.Errorf("the number of slides must be between %d and %d", MinPages, MaxPages)
	}
	return nil
}

// Prompt is the instruction sent to the model.
func (r *Request) Prompt() string {
	var b strings.Builder
	fmt.Fprintf(&b, `You are an expert presentation designer. Write the content of a presentation about the topic below.

Topic: %s
Number of content slides: %d (not counting the title and closing slides)
`, r.Topic, r.Pages)
	if r.Requirements != "" {
		fmt.Fprintf(&b, "Extra requirements from the user: %s\n", r.Requirements)
	}
	b.WriteString(`
Write in the same language as the topic (if the topic is in Chinese, write in Simplified Chinese). Be specific and informative: use concrete facts, numbers and examples, not filler. Keep each bullet short (at most about 25 Chinese characters or 15 English words). Vary the layouts so the deck is visually interesting, and start each major part with a "section" slide.

Reply with ONLY one JSON object, no markdown fences and no other text, in exactly this shape:
{
  "title": "presentation title",
  "subtitle": "one-line subtitle",
  "slides": [
    {"layout": "section", "title": "part title"},
    {"layout": "bullets", "title": "slide title", "bullets": ["3 to 6 points"], "notes": "speaker notes, 1-3 sentences"},
    {"layout": "two_column", "title": "slide title", "left": {"heading": "left heading", "bullets": ["2 to 5 points"]}, "right": {"heading": "right heading", "bullets": ["2 to 5 points"]}},
    {"layout": "stats", "title": "slide title", "stats": [{"value": "85%", "label": "what the number means"}]},
    {"layout": "timeline", "title": "slide title", "steps": [{"title": "step or date", "text": "short description"}]},
    {"layout": "quote", "quote": "a short memorable quote or key message", "author": "source, may be empty"}
  ],
  "closing": "short closing line, e.g. Thank you"
}

Rules: "stats" has 2 to 4 items; "timeline" has 3 to 5 steps; every slide except "quote" has a title; the "slides" array has exactly the requested number of content slides.`)
	return b.String()
}

// ParseOutline extracts and validates the JSON outline in a model reply.
func ParseOutline(reply string) (*Outline, error) {
	text := strings.TrimSpace(reply)
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return nil, errors.New("the model did not return an outline")
	}

	var outline Outline
	if err := json.Unmarshal([]byte(text[start:end+1]), &outline); err != nil {
		return nil, errors.New("the model returned an outline that could not be read")
	}
	outline.clean()
	if len(outline.Slides) == 0 {
		return nil, errors.New("the model returned no slides")
	}
	return &outline, nil
}

func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max]) + "…"
}

func clipList(items []string, maxItems, maxLen int) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item = clip(item, maxLen); item != "" {
			out = append(out, item)
		}
		if len(out) == maxItems {
			break
		}
	}
	return out
}

func cleanColumn(c *Column) *Column {
	if c == nil {
		return nil
	}
	c.Heading = clip(c.Heading, 40)
	c.Bullets = clipList(c.Bullets, 6, 120)
	if c.Heading == "" && len(c.Bullets) == 0 {
		return nil
	}
	return c
}

// clean trims text, caps list sizes and fixes layouts the web app cannot
// draw, so a sloppy reply still renders.
func (o *Outline) clean() {
	o.Title = clip(o.Title, 80)
	o.Subtitle = clip(o.Subtitle, 120)
	o.Closing = clip(o.Closing, 60)
	if len(o.Slides) > MaxPages+10 {
		o.Slides = o.Slides[:MaxPages+10]
	}

	slides := make([]Slide, 0, len(o.Slides))
	for _, s := range o.Slides {
		s.Layout = strings.ToLower(strings.TrimSpace(s.Layout))
		s.Title = clip(s.Title, 80)
		s.Notes = clip(s.Notes, 600)
		s.Bullets = clipList(s.Bullets, 7, 160)
		s.Left, s.Right = cleanColumn(s.Left), cleanColumn(s.Right)
		s.Quote, s.Author = clip(s.Quote, 200), clip(s.Author, 60)

		stats := make([]Stat, 0, len(s.Stats))
		for _, st := range s.Stats {
			st.Value, st.Label = clip(st.Value, 16), clip(st.Label, 60)
			if st.Value != "" && len(stats) < 4 {
				stats = append(stats, st)
			}
		}
		s.Stats = stats

		steps := make([]Step, 0, len(s.Steps))
		for _, st := range s.Steps {
			st.Title, st.Text = clip(st.Title, 30), clip(st.Text, 100)
			if (st.Title != "" || st.Text != "") && len(steps) < 6 {
				steps = append(steps, st)
			}
		}
		s.Steps = steps

		switch s.Layout {
		case LayoutSection:
			if s.Title == "" {
				continue
			}
		case LayoutTwoColumn:
			if s.Left == nil || s.Right == nil {
				s.Layout = LayoutBullets
				s.Bullets = mergeColumns(s)
			}
		case LayoutStats:
			if len(s.Stats) < 2 {
				s.Layout = LayoutBullets
			}
		case LayoutTimeline:
			if len(s.Steps) < 2 {
				s.Layout = LayoutBullets
			}
		case LayoutQuote:
			if s.Quote == "" {
				s.Layout = LayoutBullets
			}
		default:
			s.Layout = LayoutBullets
		}

		if s.Layout == LayoutBullets && s.Title == "" && len(s.Bullets) == 0 {
			continue
		}
		slides = append(slides, s)
	}
	o.Slides = slides
	if o.Title == "" && len(slides) > 0 {
		o.Title = slides[0].Title
	}
}

func mergeColumns(s Slide) []string {
	bullets := s.Bullets
	for _, c := range []*Column{s.Left, s.Right} {
		if c != nil {
			bullets = append(bullets, c.Bullets...)
		}
	}
	return clipList(bullets, 7, 160)
}
