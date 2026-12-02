package cvdoc

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"strings"
)

//go:embed templates/cv.html.tmpl templates/*.css
var templateFiles embed.FS

var cvTemplate = template.Must(template.New("cv.html.tmpl").Funcs(template.FuncMap{
	"join": strings.Join,
}).ParseFS(templateFiles, "templates/cv.html.tmpl"))

// pageGeometry is a paper size and a template's margins.
type pageGeometry struct {
	// CSS is the @page size keyword; Width and Height are CSS lengths.
	CSS, Width, Height string
	// WidthIn and HeightIn are the paper in inches (the PDF renderer's units).
	WidthIn, HeightIn float64
}

var pages = map[PageSize]pageGeometry{
	PageA4:     {CSS: "A4", Width: "210mm", Height: "297mm", WidthIn: 210 / 25.4, HeightIn: 297 / 25.4},
	PageLetter: {CSS: "letter", Width: "8.5in", Height: "11in", WidthIn: 8.5, HeightIn: 11},
}

// templateStyle is what differs between templates besides their CSS file: the margin (mm) and
// the base type size (pt).
type templateStyle struct {
	MarginMM float64
	BasePt   float64
}

var templateStyles = map[TemplateID]templateStyle{
	TemplateATSClassic:      {MarginMM: 17, BasePt: 10.5},
	TemplateModernTwoColumn: {MarginMM: 13, BasePt: 10},
	TemplateCompact:         {MarginMM: 11, BasePt: 9},
}

var fontScales = map[FontScale]string{FontSmall: "0.92", FontNormal: "1", FontLarge: "1.08"}

// Rendered is a document rendered as HTML, with what the PDF renderer needs to print it.
type Rendered struct {
	HTML     []byte
	Template TemplateID
	Page     pageGeometry
	MarginMM float64
	Title    string
}

// RenderHTML renders the document as one self-contained HTML page: inline CSS, the fonts and the
// photo as data: URIs, no scripts and nothing loaded from elsewhere. The same page is the web
// preview and what the PDF is printed from (D-22).
func RenderHTML(d Document, o RenderOptions) (Rendered, error) {
	v := buildView(d, o)
	page, ok := pages[v.PageSize]
	if !ok {
		page = pages[DefaultPageSize]
	}
	style := templateStyles[v.Template]
	css := rootCSS(v, page, style) + fontFaceCSS(templateFonts[v.Template]) + mustCSS("base.css") + mustCSS(string(v.Template)+".css")

	var buf bytes.Buffer
	err := cvTemplate.Execute(&buf, struct {
		view
		CSS template.CSS
	}{view: v, CSS: template.CSS(css)}) //nolint:gosec // the CSS is the renderer's own files and palette, never the document's text
	if err != nil {
		return Rendered{}, fmt.Errorf("render CV HTML: %w", err)
	}
	return Rendered{HTML: buf.Bytes(), Template: v.Template, Page: page, MarginMM: style.MarginMM, Title: v.Title}, nil
}

// rootCSS writes the variables every stylesheet reads and the @page rule.
func rootCSS(v view, page pageGeometry, style templateStyle) string {
	p := v.Palette
	scale, ok := fontScales[v.FontScale]
	if !ok {
		scale = fontScales[FontNormal]
	}
	margin := fmt.Sprintf("%gmm", style.MarginMM)
	return fmt.Sprintf(":root{--accent:%s;--accent-dark:%s;--accent-tint:%s;--on-accent-dark:%s;"+
		"--text:%s;--muted:%s;--rule:%s;--paper:%s;--desk:%s;--shadow:%s;"+
		"--font:%s;--base-size:%gpt;--scale:%s;--page-width:%s;--page-height:%s;--margin:%s}\n"+
		"@page{size:%s;margin:%s}\n",
		p.Accent, p.AccentDark, p.AccentTint, p.OnAccentDark, p.Text, p.Muted, p.Rule, p.Paper, p.Desk, p.Shadow,
		fontStack(templateFonts[v.Template]), style.BasePt, scale, page.Width, page.Height, margin,
		page.CSS, margin)
}

func mustCSS(name string) string {
	data, err := templateFiles.ReadFile("templates/" + name)
	if err != nil {
		panic(fmt.Sprintf("cvdoc: stylesheet missing: %v", err)) // embedded: caught by the tests
	}
	return string(data)
}
