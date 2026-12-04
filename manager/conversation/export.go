package conversation

import (
	"archive/zip"
	"bytes"
	"chat/auth"
	"chat/globals"
	"chat/utils"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// Exporting a conversation (19.80): Markdown (the messages as written,
// pictures kept inside as data URLs) or a Word document (headings per
// message, code in a fixed-width font, pictures embedded).

func roleTitle(m globals.Message, model string) string {
	switch m.Role {
	case globals.User:
		return "我"
	case globals.Assistant:
		if model != "" {
			return "AI（" + model + "）"
		}
		return "AI"
	case globals.System:
		return "设定"
	}
	return m.Role
}

func exportMarkdown(c *Conversation) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", strings.TrimSpace(c.Name))
	fmt.Fprintf(&b, "> 导出时间：%s\n\n", time.Now().Format("2006-01-02 15:04"))
	for _, m := range c.Message {
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		fmt.Fprintf(&b, "## %s\n\n%s\n\n", roleTitle(m, c.Model), strings.TrimSpace(m.Content))
	}
	return []byte(b.String())
}

// ---- Word ----

func xmlText(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		default:
			// characters XML 1.0 does not allow are left out
			if r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r != 0xFFFE && r != 0xFFFF {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

type docxImage struct {
	name string // media/imageN.png
	ext  string
	data []byte
	w, h int // pixels
}

type docxBuilder struct {
	body   strings.Builder
	images []docxImage
}

func (d *docxBuilder) paragraph(style, text string, bold bool) {
	d.body.WriteString("<w:p>")
	if style != "" {
		fmt.Fprintf(&d.body, `<w:pPr><w:pStyle w:val="%s"/></w:pPr>`, style)
	}
	for i, line := range strings.Split(text, "\n") {
		d.body.WriteString("<w:r>")
		if bold {
			d.body.WriteString("<w:rPr><w:b/></w:rPr>")
		}
		if i > 0 {
			d.body.WriteString("<w:br/>")
		}
		fmt.Fprintf(&d.body, `<w:t xml:space="preserve">%s</w:t></w:r>`, xmlText(line))
	}
	d.body.WriteString("</w:p>")
}

// picture embeds an image (PNG, JPEG, GIF), at most 6 inches wide; other
// kinds are written as "[图片]".
func (d *docxBuilder) picture(kind, payload string) {
	data, _, ok := decodePicture(payload)
	ext := mediaExt(kind)
	if !ok || (ext != "png" && ext != "jpg" && ext != "gif") {
		d.paragraph("", "[图片]", false)
		return
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 {
		d.paragraph("", "[图片]", false)
		return
	}
	n := len(d.images) + 1
	d.images = append(d.images, docxImage{name: fmt.Sprintf("image%d.%s", n, ext), ext: ext, data: data, w: config.Width, h: config.Height})
	const emuPerPixel, maxWidth = 9525, 5486400 // 96 dpi; 6 inches
	cx, cy := int64(config.Width)*emuPerPixel, int64(config.Height)*emuPerPixel
	if cx > maxWidth {
		cy = cy * maxWidth / cx
		cx = maxWidth
	}
	fmt.Fprintf(&d.body, `<w:p><w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="%d" cy="%d"/><wp:docPr id="%d" name="Picture %d"/><a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:nvPicPr><pic:cNvPr id="%d" name="image%d.%s"/><pic:cNvPicPr/></pic:nvPicPr><pic:blipFill><a:blip r:embed="rIdImg%d"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill><pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`,
		cx, cy, n, n, n, n, ext, n, cx, cy)
}

// markdownBlock writes a message's text: code fences as code, headings
// bold, list marks as bullets, pictures embedded.
func (d *docxBuilder) markdownBlock(content string) {
	images := findDataImages(content)
	last := 0
	flushText := func(text string) {
		inCode := false
		var code []string
		for _, line := range strings.Split(text, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "```") {
				if inCode {
					d.paragraph("Code", strings.Join(code, "\n"), false)
					code = nil
				}
				inCode = !inCode
				continue
			}
			if inCode {
				code = append(code, line)
				continue
			}
			switch {
			case trimmed == "":
				continue
			case strings.HasPrefix(trimmed, "#"):
				d.paragraph("", strings.ReplaceAll(strings.TrimSpace(strings.TrimLeft(trimmed, "#")), "**", ""), true)
			case strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "* "):
				d.paragraph("", "• "+strings.ReplaceAll(strings.TrimSpace(trimmed[2:]), "**", ""), false)
			default:
				d.paragraph("", strings.ReplaceAll(line, "**", ""), false)
			}
		}
		if inCode && len(code) > 0 {
			d.paragraph("Code", strings.Join(code, "\n"), false)
		}
	}
	for _, img := range images {
		text := content[last:img.start]
		// "![alt](" before the picture and ")" after it are markdown
		if i := strings.LastIndex(text, "!["); i >= 0 && strings.HasSuffix(strings.TrimSpace(text), "(") {
			text = text[:i]
		}
		flushText(text)
		d.picture(img.kind, img.payload)
		last = img.end
		if strings.HasPrefix(content[last:], ")") {
			last++
		}
	}
	flushText(content[last:])
}

const docxStyles = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Microsoft YaHei"/><w:sz w:val="22"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="120" w:line="300" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>
<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>
<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:basedOn w:val="Normal"/><w:pPr><w:spacing w:after="240"/></w:pPr><w:rPr><w:b/><w:sz w:val="36"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="240" w:after="80"/><w:outlineLvl w:val="1"/></w:pPr><w:rPr><w:b/><w:color w:val="1F6F5C"/><w:sz w:val="26"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Code"><w:name w:val="Code"/><w:basedOn w:val="Normal"/><w:pPr><w:shd w:val="clear" w:color="auto" w:fill="F3F3F3"/><w:spacing w:after="120" w:line="260" w:lineRule="auto"/></w:pPr><w:rPr><w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:eastAsia="Microsoft YaHei"/><w:sz w:val="19"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Note"><w:name w:val="Note"/><w:basedOn w:val="Normal"/><w:rPr><w:color w:val="808080"/><w:sz w:val="18"/></w:rPr></w:style>
</w:styles>`

func exportDocx(c *Conversation) ([]byte, error) {
	d := &docxBuilder{}
	d.paragraph("Title", strings.TrimSpace(c.Name), false)
	d.paragraph("Note", "导出时间："+time.Now().Format("2006-01-02 15:04"), false)
	for _, m := range c.Message {
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		d.paragraph("Heading2", roleTitle(m, c.Model), false)
		d.markdownBlock(m.Content)
	}

	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	write := func(name, content string) error {
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(content))
		return err
	}
	types := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Default Extension="png" ContentType="image/png"/><Default Extension="jpg" ContentType="image/jpeg"/><Default Extension="gif" ContentType="image/gif"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`
	rels := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`
	var docRels strings.Builder
	docRels.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rIdStyles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>`)
	for i, img := range d.images {
		fmt.Fprintf(&docRels, `<Relationship Id="rIdImg%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="media/%s"/>`, i+1, img.name)
	}
	docRels.WriteString(`</Relationships>`)
	document := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"><w:body>` +
		d.body.String() +
		`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr></w:body></w:document>`

	for _, part := range []struct{ name, content string }{
		{"[Content_Types].xml", types}, {"_rels/.rels", rels},
		{"word/_rels/document.xml.rels", docRels.String()}, {"word/styles.xml", docxStyles},
		{"word/document.xml", document},
	} {
		if err := write(part.name, part.content); err != nil {
			return nil, err
		}
	}
	for _, img := range d.images {
		w, err := z.Create("word/media/" + img.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(img.data); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportAPI: GET /conversation/export?id=3&format=md|docx
func ExportAPI(c *gin.Context) {
	user := auth.GetUser(c)
	if user == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": "user not found"})
		return
	}
	id, err := strconv.ParseInt(c.Query("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": "invalid conversation id"})
		return
	}
	db := utils.GetDBFromContext(c)
	conversation := LoadConversation(db, user.GetID(db), id)
	if conversation == nil {
		c.JSON(http.StatusOK, gin.H{"status": false, "message": "conversation not found"})
		return
	}
	name := utils.SafeFileName(strings.TrimSpace(conversation.Name), "conversation")
	var data []byte
	var contentType, ext string
	switch c.DefaultQuery("format", "md") {
	case "docx":
		if data, err = exportDocx(conversation); err != nil {
			c.JSON(http.StatusOK, gin.H{"status": false, "message": err.Error()})
			return
		}
		contentType, ext = "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "docx"
	default:
		data, contentType, ext = exportMarkdown(conversation), "text/markdown; charset=utf-8", "md"
	}
	file := name + "." + ext
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="conversation.%s"; filename*=UTF-8''%s`, ext, url.PathEscape(file)))
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, contentType, data)
}
