package cvdoc

import (
	"archive/zip"
	"bytes"
	"context"
	"embed"
	"fmt"
	"html/template"
	"strings"
	"time"
)

// A cover letter is rendered with the styling of a CV's template (D-22): the same header (name,
// headline, contact), fonts, accent and page as the CV it goes with, then the date, the
// recipient, the subject and the letter's text. HTML (the preview), PDF through Gotenberg and DOCX
// written here, like the CV.

//go:embed templates/letter.html.tmpl templates/cv.html.tmpl
var letterFiles embed.FS

var letterTemplate = template.Must(template.New("letter.html.tmpl").Funcs(template.FuncMap{
	"join": strings.Join,
}).ParseFS(letterFiles, "templates/letter.html.tmpl", "templates/cv.html.tmpl"))

// The rendering formats of a letter (the metric's format label).
const (
	FormatLetterHTML = "letter_html"
	FormatLetterPDF  = "letter_pdf"
	FormatLetterDOCX = "letter_docx"
)

// Letter is a cover letter's text. The applicant's name, headline and contact come from the CV
// document it is rendered with.
type Letter struct {
	// Date is the letter's date (YYYY-MM-DD), written in the CV's language; empty: none.
	Date string
	// Recipient is who the letter goes to (the company).
	Recipient string
	// Subject is the line above the text (e.g. the position applied for); empty: none.
	Subject    string
	Greeting   string
	Paragraphs []string
	Closing    string
	Signature  string
}

type letterView struct {
	view
	CSS        template.CSS
	Date       string
	Recipient  string
	Subject    string
	Greeting   string
	Paragraphs []string
	Closing    string
	Signature  string
}

func buildLetterView(d Document, l Letter, o RenderOptions) letterView {
	o.Photo = nil // a letter carries no photo
	v := buildView(d, o)
	words := WordsFor(d.Layout.Language, d.Labels)
	v.Title = words.Get("letter_title", "name", d.Basics.Name)
	paragraphs := make([]string, 0, len(l.Paragraphs))
	for _, p := range l.Paragraphs {
		if p = strings.TrimSpace(p); p != "" {
			paragraphs = append(paragraphs, p)
		}
	}
	return letterView{
		view:       v,
		Date:       DatesFor(d.Layout.Language).Format(strings.TrimSpace(l.Date)),
		Recipient:  strings.TrimSpace(l.Recipient),
		Subject:    strings.TrimSpace(l.Subject),
		Greeting:   strings.TrimSpace(l.Greeting),
		Paragraphs: paragraphs,
		Closing:    strings.TrimSpace(l.Closing),
		Signature:  strings.TrimSpace(l.Signature),
	}
}

// LetterSubject is the subject line of a letter for a position, in the CV's language
// ("Application: <title>"); empty without a title.
func LetterSubject(language, title string) string {
	if title = strings.TrimSpace(title); title == "" {
		return ""
	}
	return WordsFor(language, nil).Get("letter_subject", "title", title)
}

// CoverLetterWord is "Cover letter" in a language (for file names).
func CoverLetterWord(language string) string {
	return WordsFor(language, nil).Get("cover_letter")
}

// RenderLetterHTML renders a cover letter as one self-contained HTML page in the styling of the
// document's template: inline CSS, the fonts as data: URIs, no scripts, nothing loaded from
// elsewhere.
func RenderLetterHTML(d Document, l Letter, o RenderOptions) (Rendered, error) {
	v := buildLetterView(d, l, o)
	page, ok := pages[v.PageSize]
	if !ok {
		page = pages[DefaultPageSize]
	}
	style := templateStyles[v.Template]
	css := rootCSS(v.view, page, style) + fontFaceCSS(templateFonts[v.Template]) + mustCSS("base.css") +
		mustCSS(string(v.Template)+".css") + mustCSS("letter.css")
	v.CSS = template.CSS(css) //nolint:gosec // the CSS is the renderer's own files and palette, never the letter's text
	var buf bytes.Buffer
	if err := letterTemplate.Execute(&buf, v); err != nil {
		return Rendered{}, fmt.Errorf("render letter HTML: %w", err)
	}
	return Rendered{HTML: buf.Bytes(), Template: v.Template, Page: page, MarginMM: style.MarginMM, Title: v.Title}, nil
}

// LetterHTML renders the letter as the self-contained HTML page (the preview).
func (r *Renderer) LetterHTML(ctx context.Context, d Document, l Letter, o RenderOptions) (Rendered, error) {
	start := time.Now()
	rendered, err := RenderLetterHTML(d, l, o)
	r.observe(ctx, FormatLetterHTML, rendered.Template, start, err)
	return rendered, err
}

// LetterPDF prints the letter's HTML through Gotenberg. The file is named
// "<name> - <Cover letter>.pdf" in the CV's language; callers may rename it.
func (r *Renderer) LetterPDF(ctx context.Context, d Document, l Letter, o RenderOptions) (File, error) {
	start := time.Now()
	rendered, err := RenderLetterHTML(d, l, o)
	var data []byte
	if err == nil {
		data, err = r.printPDF(ctx, rendered)
	}
	r.observe(ctx, FormatLetterPDF, rendered.Template, start, err)
	if err != nil {
		return File{}, err
	}
	return File{Data: data, ContentType: ContentTypePDF, Filename: letterFilename(d, FormatPDF)}, nil
}

// LetterDOCX writes the letter as Office Open XML.
func (r *Renderer) LetterDOCX(ctx context.Context, d Document, l Letter, o RenderOptions) (File, error) {
	start := time.Now()
	data, template, err := WriteLetterDOCX(d, l, o)
	r.observe(ctx, FormatLetterDOCX, template, start, err)
	if err != nil {
		return File{}, err
	}
	return File{Data: data, ContentType: ContentTypeDOCX, Filename: letterFilename(d, FormatDOCX)}, nil
}

func letterFilename(d Document, ext string) string {
	word := CleanFilenamePart(CoverLetterWord(d.Layout.Language), 40)
	if name := CleanFilenamePart(d.Basics.Name, 80); name != "" {
		return name + " - " + word + "." + ext
	}
	return word + "." + ext
}

// WriteLetterDOCX writes the letter as a .docx file in the styles of the CV's DOCX (the
// template's font and size, the accent on the name); it also returns the template it used.
func WriteLetterDOCX(d Document, l Letter, o RenderOptions) ([]byte, TemplateID, error) {
	v := buildLetterView(d, l, o)
	page, ok := docxPages[v.PageSize]
	if !ok {
		page = docxPages[DefaultPageSize]
	}
	style := templateStyles[v.Template]
	margin := int(style.MarginMM / 25.4 * 1440)
	w := &docxWriter{rightTab: page[0] - 2*margin}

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
	if v.Date != "" {
		w.paragraph("Meta", nil, run{text: v.Date})
	}
	if v.Recipient != "" {
		w.paragraph("BodyText", nil, run{text: v.Recipient, bold: true})
	}
	if v.Subject != "" {
		w.paragraph("Heading2", nil, run{text: v.Subject})
	}
	if v.Greeting != "" {
		w.paragraph("BodyText", nil, run{text: v.Greeting})
	}
	for _, p := range v.Paragraphs {
		w.paragraph("BodyText", nil, run{text: p})
	}
	if v.Closing != "" {
		w.paragraph("BodyText", nil, run{text: v.Closing})
	}
	if v.Signature != "" {
		w.paragraph("BodyText", nil, run{text: v.Signature, bold: true})
	}
	w.sectionProperties(page, margin)

	files := []struct {
		name string
		data []byte
	}{
		{"[Content_Types].xml", contentTypesXML(false)},
		{"_rels/.rels", []byte(packageRelsXML)},
		{"docProps/core.xml", coreXML(v.Title, v.Lang)},
		{"docProps/app.xml", []byte(appXML)},
		{"word/document.xml", w.documentXML()},
		{"word/_rels/document.xml.rels", w.documentRelsXML(false)},
		{"word/styles.xml", []byte(stylesXML(v.view))},
		{"word/numbering.xml", []byte(numberingXML)},
		{"word/settings.xml", []byte(settingsXML(v.Lang))},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		// A fixed time keeps the file identical for the same letter.
		fw, err := zw.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			return nil, v.Template, fmt.Errorf("write letter DOCX %s: %w", f.name, err)
		}
		if _, err := fw.Write(f.data); err != nil {
			return nil, v.Template, fmt.Errorf("write letter DOCX %s: %w", f.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		return nil, v.Template, fmt.Errorf("write letter DOCX: %w", err)
	}
	return buf.Bytes(), v.Template, nil
}
