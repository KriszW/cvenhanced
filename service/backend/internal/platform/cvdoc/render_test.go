package cvdoc

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/golden")

var inlineData = regexp.MustCompile(`base64,[A-Za-z0-9+/=]+`)

// normalise replaces the inlined fonts and photo with a marker, so the golden files hold the
// markup and the styles, not megabytes of base64.
func normaliseHTML(html []byte) string {
	return inlineData.ReplaceAllString(string(html), "base64,…")
}

// Each template, in English and Hungarian, renders the sample as the golden file says. Run
// `go test ./internal/platform/cvdoc -run TestGolden -update` after an intended change and review
// the diff.
func TestGoldenHTML(t *testing.T) {
	for _, tpl := range Templates {
		for _, lang := range []string{"en", "hu"} {
			t.Run(string(tpl)+"_"+lang, func(t *testing.T) {
				d := Sample()
				d.Layout.Language = lang
				out, err := RenderHTML(d, RenderOptions{Template: tpl})
				if err != nil {
					t.Fatal(err)
				}
				got := normaliseHTML(out.HTML)
				path := filepath.Join("testdata", "golden", string(tpl)+"_"+lang+".html")
				if *update {
					if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
						t.Fatal(err)
					}
					return
				}
				want, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("%v (run with -update to create it)", err)
				}
				if got != string(want) {
					t.Errorf("%s differs from the rendering; run with -update and review the diff", path)
				}
			})
		}
	}
}

// The HTML is self-contained: no script, nothing loaded from elsewhere, fonts inline, total well
// under the 5 MB the brief allows.
func TestTheHTMLIsSelfContained(t *testing.T) {
	for _, tpl := range Templates {
		out, err := RenderHTML(Sample(), RenderOptions{Template: tpl})
		if err != nil {
			t.Fatal(err)
		}
		html := string(out.HTML)
		lower := strings.ToLower(html)
		for _, bad := range []string{"<script", "javascript:", "@import", "url(http", "url(//", `src="http`, `src="//`, "<link", "<iframe", "on" + "load="} {
			if strings.Contains(lower, bad) {
				t.Errorf("%s contains %q", tpl, bad)
			}
		}
		if !strings.Contains(html, "url(data:font/woff2;base64,") || !strings.Contains(html, templateFonts[tpl].Name) {
			t.Errorf("%s: fonts are not inline", tpl)
		}
		if len(out.HTML) > 1<<20 {
			t.Errorf("%s: %d bytes", tpl, len(out.HTML))
		}
		if !strings.Contains(html, `<html lang="en">`) || !strings.Contains(html, "<title>Jordan Sample - CV</title>") {
			t.Errorf("%s: lang or title missing", tpl)
		}
	}
}

func TestRenderRespectsTheLayout(t *testing.T) {
	d := Sample()
	d.Layout.SectionOrder = []SectionKey{SectionEducation, SectionWork}
	d.Layout.HiddenSections = []SectionKey{SectionAwards, CustomSectionKey(d.CustomSections[0].ID)}
	d.Layout.PageSize = PageLetter
	d.Layout.Accent = AccentBurgundy
	d.Labels = &Labels{Education: "Studies"}
	out, err := RenderHTML(d, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	html := string(out.HTML)
	edu, work, summary := strings.Index(html, `id="cv-education"`), strings.Index(html, `id="cv-work"`), strings.Index(html, `id="cv-summary"`)
	if edu < 0 || work < 0 || summary < 0 || edu > work || work > summary {
		t.Errorf("order: education %d, work %d, summary %d", edu, work, summary)
	}
	if strings.Contains(html, `id="cv-awards"`) || strings.Contains(html, "Speaking") {
		t.Error("a hidden section is rendered")
	}
	if !strings.Contains(html, ">Studies</h2>") {
		t.Error("the label does not replace the heading")
	}
	if !strings.Contains(html, "@page{size:letter;") || !strings.Contains(html, PaletteFor(AccentBurgundy).Accent) || out.Page.WidthIn != 8.5 {
		t.Error("page size or accent not applied")
	}
	// Options override the layout for one rendering.
	out, _ = RenderHTML(d, RenderOptions{Template: TemplateCompact, Accent: AccentBlue})
	if out.Template != TemplateCompact || !strings.Contains(string(out.HTML), PaletteFor(AccentBlue).Accent) {
		t.Error("options do not override the layout")
	}
	// An empty section is left out.
	d = Sample()
	d.Awards = nil
	out, _ = RenderHTML(d, RenderOptions{})
	if strings.Contains(string(out.HTML), `id="cv-awards"`) {
		t.Error("an empty section is rendered")
	}
}

func TestRenderEscapesTheDocument(t *testing.T) {
	d := Sample()
	d.Basics.Name = `<script>alert(1)</script>`
	d.Work[0].Highlights[0] = `<img src=x onerror=alert(1)>`
	d.Basics.Website = "https://example.com/?q=<b>"
	out, err := RenderHTML(d, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	html := string(out.HTML)
	if strings.Contains(html, "<script>") || strings.Contains(html, "<img src=x") {
		t.Error("document text reaches the HTML unescaped")
	}
	if !strings.Contains(html, "&lt;script&gt;") {
		t.Error("the name is missing")
	}
}

func TestThePhoto(t *testing.T) {
	photo := &Photo{ContentType: "image/jpeg", Data: []byte{0xff, 0xd8, 0xff, 0xd9}}
	id := uuid.Must(uuid.NewV7())
	tests := []struct {
		name    string
		visible bool
		photoID *uuid.UUID
		photo   *Photo
		want    bool
	}{
		{"visible with a photo", true, &id, photo, true},
		{"switched off", false, &id, photo, false},
		{"no photo id", true, nil, photo, false},
		{"no bytes", true, &id, nil, false},
	}
	for _, tt := range tests {
		for _, tpl := range Templates {
			d := Sample()
			d.Layout.PhotoVisible, d.Basics.PhotoID = tt.visible, tt.photoID
			out, err := RenderHTML(d, RenderOptions{Template: tpl, Photo: tt.photo})
			if err != nil {
				t.Fatal(err)
			}
			got := bytes.Contains(out.HTML, []byte(`<img class="photo" src="data:image/jpeg;base64,/9j/2Q==" alt="Photo of Jordan Sample">`))
			if got != tt.want {
				t.Errorf("%s %s: photo shown %v", tt.name, tpl, got)
			}
		}
	}
}

func TestFilename(t *testing.T) {
	tests := []struct{ name, want string }{
		{"Jordan Sample", "Jordan Sample - CV.pdf"},
		{"Árvíztűrő Tükörfúrógép", "Árvíztűrő Tükörfúrógép - CV.pdf"},
		{`a/b\c:d*e?f"g<h>i|j`, "a b c d e f g h i j - CV.pdf"},
		{"  ..evil..  ", "evil - CV.pdf"},
		{"line\nbreak", "line break - CV.pdf"},
		{"", "CV.pdf"},
		{strings.Repeat("x", 200), strings.Repeat("x", 80) + " - CV.pdf"},
	}
	for _, tt := range tests {
		if got := Filename(tt.name, "pdf"); got != tt.want {
			t.Errorf("%q: got %q, want %q", tt.name, got, tt.want)
		}
	}
	if got := ContentDisposition("Árvíz Tükör - CV.pdf"); got != `attachment; filename="_rv_z T_k_r - CV.pdf"; filename*=UTF-8''%C3%81rv%C3%ADz%20T%C3%BCk%C3%B6r%20-%20CV.pdf` {
		t.Errorf("content disposition %q", got)
	}
}

func TestCountryNamesFollowTheCVLanguage(t *testing.T) {
	l := Location{City: "Budapest", PostalCode: "1011", CountryCode: "HU"}
	if got := locationText(l, "en"); got != "1011 Budapest, Hungary" {
		t.Errorf("en %q", got)
	}
	if got := locationText(l, "hu"); got != "1011 Budapest, Magyarország" {
		t.Errorf("hu %q", got)
	}
	if got := locationText(l, "de"); got != "1011 Budapest, Ungarn" {
		t.Errorf("de %q", got)
	}
}
