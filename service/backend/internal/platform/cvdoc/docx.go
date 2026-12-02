package cvdoc

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"image"
	_ "image/jpeg" // photo sizes
	_ "image/png"  // photo sizes
	"strings"
	"time"
)

// The DOCX (D-07, D-22) is written here as Office Open XML, without a library: a handful of
// parts, real heading styles (Heading 1 for sections, Heading 2 for entries), real bullet lists
// (a numbering definition) and plain paragraphs in reading order, so applicant tracking systems
// read it like the ATS-classic template. Every template gives one column in the DOCX, with the
// sections in the layout's order; the template chooses the type size and the font, the accent
// colours the headings.

// docxFonts are the fonts the DOCX names: Office's own defaults, present wherever Word is (and
// metric-compatible substitutes in LibreOffice), since the web fonts are not embedded in it.
var docxFonts = map[TemplateID]string{
	TemplateATSClassic:      "Cambria",
	TemplateModernTwoColumn: "Calibri",
	TemplateCompact:         "Calibri",
}

// page sizes in twentieths of a point.
var docxPages = map[PageSize][2]int{
	PageA4:     {11906, 16838},
	PageLetter: {12240, 15840},
}

const (
	relStyles    = "rIdStyles"
	relNumbering = "rIdNumbering"
	relSettings  = "rIdSettings"
	relPhoto     = "rIdPhoto"
	// bulletNumID is the numbering instance of the bullet lists.
	bulletNumID = 1
	emuPerMM    = 36000
)

// docxWriter collects document.xml and its external links.
type docxWriter struct {
	body  strings.Builder
	links []string // relationship targets of hyperlinks, rIdLink<n>
	// rightTab is the position of the right-aligned dates (the text width), in twips.
	rightTab int
}

// WriteDOCX writes the document as a .docx file; it also returns the template it used.
func WriteDOCX(d Document, o RenderOptions) ([]byte, TemplateID, error) {
	v := buildView(d, o)
	page, ok := docxPages[v.PageSize]
	if !ok {
		page = docxPages[DefaultPageSize]
	}
	style := templateStyles[v.Template]
	margin := int(style.MarginMM / 25.4 * 1440)
	w := &docxWriter{rightTab: page[0] - 2*margin}

	var photo []byte
	var photoCX, photoCY int
	if v.Photo != nil {
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(v.Photo.Data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
			photo = v.Photo.Data
			photoCX = 28 * emuPerMM
			photoCY = photoCX * cfg.Height / cfg.Width
		}
	}
	if photo != nil {
		w.photoParagraph(photoCX, photoCY, v.PhotoAlt)
	}
	w.paragraph("Title", nil, run{text: v.Name})
	if v.Headline != "" {
		w.paragraph("Subtitle", nil, run{text: v.Headline})
	}
	if len(v.Contact) > 0 {
		var runs []run
		for i, c := range v.Contact {
			if i > 0 {
				runs = append(runs, run{text: "  |  ", muted: true})
			}
			if c.Label != "" {
				runs = append(runs, run{text: c.Label + ": ", muted: true})
			}
			runs = append(runs, run{text: c.Text, link: c.Href})
		}
		w.paragraph("Contact", nil, runs...)
	}
	for _, s := range v.Sections {
		w.section(s)
	}
	w.sectionProperties(page, margin)

	files := []struct {
		name string
		data []byte
	}{
		{"[Content_Types].xml", contentTypesXML(photo != nil)},
		{"_rels/.rels", []byte(packageRelsXML)},
		{"docProps/core.xml", coreXML(v.Title, v.Lang)},
		{"docProps/app.xml", []byte(appXML)},
		{"word/document.xml", w.documentXML()},
		{"word/_rels/document.xml.rels", w.documentRelsXML(photo != nil)},
		{"word/styles.xml", []byte(stylesXML(v))},
		{"word/numbering.xml", []byte(numberingXML)},
		{"word/settings.xml", []byte(settingsXML(v.Lang))},
	}
	if photo != nil {
		files = append(files, struct {
			name string
			data []byte
		}{"word/media/photo.jpeg", photo})
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		// A fixed time keeps the file identical for the same document.
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return nil, v.Template, fmt.Errorf("write DOCX %s: %w", f.name, err)
		}
		if _, err := fw.Write(f.data); err != nil {
			return nil, v.Template, fmt.Errorf("write DOCX %s: %w", f.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, v.Template, fmt.Errorf("write DOCX: %w", err)
	}
	return buf.Bytes(), v.Template, nil
}

type run struct {
	text  string
	bold  bool
	muted bool
	link  string // an http(s) or mailto address
}

// paragraph writes one paragraph with a style and optional extra properties (inside <w:pPr>).
func (w *docxWriter) paragraph(style string, extra []string, runs ...run) {
	w.body.WriteString(`<w:p><w:pPr><w:pStyle w:val="` + style + `"/>`)
	for _, e := range extra {
		w.body.WriteString(e)
	}
	w.body.WriteString(`</w:pPr>`)
	for _, r := range runs {
		w.run(r)
	}
	w.body.WriteString(`</w:p>`)
}

func (w *docxWriter) run(r run) {
	if r.text == "" {
		return
	}
	props := ""
	if r.bold {
		props += `<w:b/>`
	}
	if r.muted {
		props += `<w:rStyle w:val="Muted"/>`
	}
	if r.link != "" {
		w.links = append(w.links, r.link)
		fmt.Fprintf(&w.body, `<w:hyperlink r:id="rIdLink%d" w:history="1">`, len(w.links))
		props = `<w:rStyle w:val="Hyperlink"/>` + props
	}
	if props != "" {
		props = `<w:rPr>` + props + `</w:rPr>`
	}
	// Line breaks in a text become <w:br/>; tabs <w:tab/>.
	lines := strings.Split(r.text, "\n")
	for i, line := range lines {
		w.body.WriteString(`<w:r>` + props)
		if i > 0 {
			w.body.WriteString(`<w:br/>`)
		}
		parts := strings.Split(line, "\t")
		for j, part := range parts {
			if j > 0 {
				w.body.WriteString(`<w:tab/>`)
			}
			if part != "" {
				w.body.WriteString(`<w:t xml:space="preserve">` + escapeXML(part) + `</w:t>`)
			}
		}
		w.body.WriteString(`</w:r>`)
	}
	if r.link != "" {
		w.body.WriteString(`</w:hyperlink>`)
	}
}

func (w *docxWriter) section(s section) {
	w.paragraph("Heading1", nil, run{text: s.Heading})
	switch s.Kind {
	case kindText:
		w.paragraph("BodyText", nil, run{text: s.Text})
	case kindSkills:
		for _, e := range s.Entries {
			runs := []run{{text: e.Title, bold: true}}
			if m := e.MetaLine(); m != "" {
				runs = append(runs, run{text: " (" + m + ")", muted: true})
			}
			if len(e.Keywords) > 0 {
				runs = append(runs, run{text: ": " + strings.Join(e.Keywords, ", ")})
			}
			w.paragraph("Item", nil, runs...)
		}
	case kindLanguages:
		for _, e := range s.Entries {
			w.paragraph("Item", nil, run{text: e.Title, bold: true}, run{text: " – " + e.MetaLine(), muted: true})
		}
	case kindTags:
		names := make([]string, 0, len(s.Entries))
		for _, e := range s.Entries {
			name := e.Title
			if len(e.Keywords) > 0 {
				name += " (" + strings.Join(e.Keywords, ", ") + ")"
			}
			names = append(names, name)
		}
		w.paragraph("Item", nil, run{text: strings.Join(names, " · ")})
	default:
		for _, e := range s.Entries {
			w.entry(e)
		}
	}
}

func (w *docxWriter) entry(e entry) {
	runs := []run{{text: e.Title}}
	if e.Subtitle != "" {
		runs = append(runs, run{text: ", " + e.Subtitle, muted: false})
	}
	if e.Dates != "" {
		runs = append(runs, run{text: "\t" + e.Dates, muted: true})
	}
	tab := fmt.Sprintf(`<w:tabs><w:tab w:val="right" w:pos="%d"/></w:tabs>`, w.rightTab)
	w.paragraph("Heading2", []string{tab}, runs...)
	if m := e.MetaLine(); m != "" {
		w.paragraph("Meta", nil, run{text: m})
	}
	if e.Text != "" {
		w.paragraph("BodyText", nil, run{text: e.Text})
	}
	for _, b := range e.Bullets {
		w.paragraph("ListBullet", []string{fmt.Sprintf(`<w:numPr><w:ilvl w:val="0"/><w:numId w:val="%d"/></w:numPr>`, bulletNumID)}, run{text: b})
	}
	if e.Courses != "" {
		w.paragraph("Meta", nil, run{text: e.Courses})
	}
	if len(e.Keywords) > 0 {
		w.paragraph("Meta", nil, run{text: strings.Join(e.Keywords, " · ")})
	}
	if e.Link != "" {
		w.paragraph("Meta", nil, run{text: e.LinkText, link: e.Link})
	}
}

func (w *docxWriter) photoParagraph(cx, cy int, alt string) {
	fmt.Fprintf(&w.body, `<w:p><w:pPr><w:jc w:val="right"/></w:pPr><w:r><w:drawing>`+
		`<wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="%d" cy="%d"/>`+
		`<wp:docPr id="1" name="Photo" descr="%s"/>`+
		`<wp:cNvGraphicFramePr><a:graphicFrameLocks noChangeAspect="1"/></wp:cNvGraphicFramePr>`+
		`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">`+
		`<pic:pic><pic:nvPicPr><pic:cNvPr id="1" name="photo.jpeg" descr="%s"/><pic:cNvPicPr/></pic:nvPicPr>`+
		`<pic:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
		`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%d" cy="%d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr>`+
		`</pic:pic></a:graphicData></a:graphic></wp:inline></w:drawing></w:r></w:p>`,
		cx, cy, escapeXML(alt), escapeXML(alt), relPhoto, cx, cy)
}

func (w *docxWriter) sectionProperties(page [2]int, margin int) {
	fmt.Fprintf(&w.body, `<w:sectPr><w:pgSz w:w="%d" w:h="%d"/>`+
		`<w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="567" w:footer="567" w:gutter="0"/></w:sectPr>`,
		page[0], page[1], margin, margin, margin, margin)
}

const nsMain = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" ` +
	`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`

func (w *docxWriter) documentXML() []byte {
	return []byte(xml.Header + `<w:document ` + nsMain + ` ` +
		`xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing" ` +
		`xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" ` +
		`xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture">` +
		`<w:body>` + w.body.String() + `</w:body></w:document>`)
}

func (w *docxWriter) documentRelsXML(photo bool) []byte {
	var b strings.Builder
	b.WriteString(xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	rel := func(id, typ, target, mode string) {
		b.WriteString(`<Relationship Id="` + id + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/` + typ +
			`" Target="` + escapeXML(target) + `"`)
		if mode != "" {
			b.WriteString(` TargetMode="` + mode + `"`)
		}
		b.WriteString(`/>`)
	}
	rel(relStyles, "styles", "styles.xml", "")
	rel(relNumbering, "numbering", "numbering.xml", "")
	rel(relSettings, "settings", "settings.xml", "")
	if photo {
		rel(relPhoto, "image", "media/photo.jpeg", "")
	}
	for i, l := range w.links {
		rel(fmt.Sprintf("rIdLink%d", i+1), "hyperlink", l, "External")
	}
	b.WriteString(`</Relationships>`)
	return []byte(b.String())
}

func contentTypesXML(photo bool) []byte {
	var b strings.Builder
	b.WriteString(xml.Header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>`)
	if photo {
		b.WriteString(`<Default Extension="jpeg" ContentType="image/jpeg"/>`)
	}
	for _, o := range [][2]string{
		{"/word/document.xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"},
		{"/word/styles.xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"},
		{"/word/numbering.xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"},
		{"/word/settings.xml", "application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"},
		{"/docProps/core.xml", "application/vnd.openxmlformats-package.core-properties+xml"},
		{"/docProps/app.xml", "application/vnd.openxmlformats-officedocument.extended-properties+xml"},
	} {
		b.WriteString(`<Override PartName="` + o[0] + `" ContentType="` + o[1] + `"/>`)
	}
	b.WriteString(`</Types>`)
	return []byte(b.String())
}

const packageRelsXML = xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
	`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>` +
	`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/>` +
	`</Relationships>`

const appXML = xml.Header + `<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties">` +
	`<Application>CVEnhanced</Application></Properties>`

func coreXML(title, lang string) []byte {
	return []byte(xml.Header + `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" ` +
		`xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" ` +
		`xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
		`<dc:title>` + escapeXML(title) + `</dc:title><dc:language>` + escapeXML(lang) + `</dc:language>` +
		`<dc:creator>CVEnhanced</dc:creator></cp:coreProperties>`)
}

func settingsXML(lang string) string {
	return xml.Header + `<w:settings ` + nsMain + `><w:defaultTabStop w:val="720"/>` +
		`<w:themeFontLang w:val="` + escapeXML(lang) + `"/><w:compat><w:compatSetting w:name="compatibilityMode" ` +
		`w:uri="http://schemas.microsoft.com/office/word" w:val="15"/></w:compat></w:settings>`
}

// numberingXML defines the one bullet list (numId 1).
const numberingXML = xml.Header + `<w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
	`<w:abstractNum w:abstractNumId="0"><w:multiLevelType w:val="singleLevel"/>` +
	`<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="•"/><w:lvlJc w:val="left"/>` +
	`<w:pPr><w:ind w:left="360" w:hanging="240"/></w:pPr></w:lvl></w:abstractNum>` +
	`<w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num></w:numbering>`

// stylesXML defines the paragraph styles the document uses, in the template's font and size and
// with the accent on the headings.
func stylesXML(v view) string {
	font := docxFonts[v.Template]
	style := templateStyles[v.Template]
	scale := map[FontScale]float64{FontSmall: 0.92, FontNormal: 1, FontLarge: 1.08}[v.FontScale]
	if scale == 0 {
		scale = 1
	}
	half := func(pt float64) int { return int(pt*scale*2 + 0.5) }
	base := style.BasePt
	accent := strings.TrimPrefix(v.Palette.Accent, "#")
	muted := strings.TrimPrefix(v.Palette.Muted, "#")
	text := strings.TrimPrefix(v.Palette.Text, "#")

	para := func(id, name string, ppr, rpr string) string {
		return `<w:style w:type="paragraph" w:styleId="` + id + `"><w:name w:val="` + name + `"/>` +
			`<w:basedOn w:val="Normal"/><w:qFormat/><w:pPr>` + ppr + `</w:pPr><w:rPr>` + rpr + `</w:rPr></w:style>`
	}
	return xml.Header + `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">` +
		`<w:docDefaults><w:rPrDefault><w:rPr>` +
		fmt.Sprintf(`<w:rFonts w:ascii="%s" w:hAnsi="%s" w:cs="%s" w:eastAsia="%s"/>`, font, font, font, font) +
		fmt.Sprintf(`<w:color w:val="%s"/><w:sz w:val="%d"/><w:szCs w:val="%d"/><w:lang w:val="%s"/>`, text, half(base), half(base), escapeXML(v.Lang)) +
		`</w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="60" w:line="264" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>` +
		`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:qFormat/></w:style>` +
		para("Title", "Title", `<w:spacing w:after="40"/>`, fmt.Sprintf(`<w:b/><w:color w:val="%s"/><w:sz w:val="%d"/><w:szCs w:val="%d"/>`, accent, half(base*2.1), half(base*2.1))) +
		para("Subtitle", "Subtitle", `<w:spacing w:after="60"/>`, fmt.Sprintf(`<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, half(base*1.15), half(base*1.15))) +
		para("Contact", "Contact", `<w:spacing w:after="120"/>`, fmt.Sprintf(`<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, half(base*0.95), half(base*0.95))) +
		para("Heading1", "heading 1", fmt.Sprintf(`<w:keepNext/><w:spacing w:before="240" w:after="80"/><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="%s"/></w:pBdr><w:outlineLvl w:val="0"/>`, accent),
			fmt.Sprintf(`<w:b/><w:caps/><w:color w:val="%s"/><w:sz w:val="%d"/><w:szCs w:val="%d"/>`, accent, half(base*1.05), half(base*1.05))) +
		para("Heading2", "heading 2", `<w:keepNext/><w:keepLines/><w:spacing w:before="120" w:after="20"/><w:outlineLvl w:val="1"/>`,
			fmt.Sprintf(`<w:b/><w:sz w:val="%d"/><w:szCs w:val="%d"/>`, half(base), half(base))) +
		para("Meta", "Meta", `<w:keepNext/><w:spacing w:after="20"/>`, fmt.Sprintf(`<w:color w:val="%s"/><w:sz w:val="%d"/><w:szCs w:val="%d"/>`, muted, half(base*0.95), half(base*0.95))) +
		para("BodyText", "Body Text", `<w:spacing w:after="60"/>`, ``) +
		para("ListBullet", "List Bullet", `<w:spacing w:after="20"/><w:contextualSpacing/>`, ``) +
		para("Item", "Item", `<w:spacing w:after="40"/>`, ``) +
		`<w:style w:type="character" w:styleId="Muted"><w:name w:val="Muted"/><w:rPr>` + fmt.Sprintf(`<w:color w:val="%s"/>`, muted) + `</w:rPr></w:style>` +
		`<w:style w:type="character" w:styleId="Hyperlink"><w:name w:val="Hyperlink"/><w:rPr>` + fmt.Sprintf(`<w:color w:val="%s"/>`, accent) + `</w:rPr></w:style>` +
		`</w:styles>`
}

func escapeXML(s string) string {
	var b strings.Builder
	// Characters XML 1.0 does not allow are dropped (a pasted control character must not break the file).
	for _, r := range s {
		if r == '\t' || r == '\n' || r == '\r' || (r >= 0x20 && r <= 0xD7FF) || (r >= 0xE000 && r <= 0xFFFD) || (r >= 0x10000 && r <= 0x10FFFF) {
			b.WriteRune(r)
		}
	}
	var out bytes.Buffer
	_ = xml.EscapeText(&out, []byte(b.String()))
	return out.String()
}
