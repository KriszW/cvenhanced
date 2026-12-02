package cvdoc

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func sampleLetter() Letter {
	return Letter{
		Date:       "2026-11-28",
		Recipient:  "Example Systems Kft.",
		Subject:    LetterSubject("en", "Senior Go Developer"),
		Greeting:   "Dear Hiring Team,",
		Paragraphs: []string{"I build payment services in Go <and> PostgreSQL.", "  ", "I would like to join your team."},
		Closing:    "Kind regards,",
		Signature:  "Jordan Sample",
	}
}

func TestLetterHTMLIsSelfContainedAndEscaped(t *testing.T) {
	for _, tpl := range Templates {
		t.Run(string(tpl), func(t *testing.T) {
			r, err := RenderLetterHTML(Sample(), sampleLetter(), RenderOptions{Template: tpl, Photo: &Photo{ContentType: "image/jpeg", Data: []byte{1}}})
			if err != nil {
				t.Fatal(err)
			}
			html := string(r.HTML)
			for _, want := range []string{
				"<title>Jordan Sample - Cover letter</title>", "Application: Senior Go Developer", "Example Systems Kft.",
				"Nov 28, 2026", "Dear Hiring Team,", "Go &lt;and&gt; PostgreSQL", "jordan.sample@example.com", `class="t-` + string(tpl) + ` letter"`,
				".letter .letter-body",
			} {
				if !strings.Contains(html, want) {
					t.Errorf("missing %q", want)
				}
			}
			if strings.Contains(html, "<script") || strings.Contains(html, "data:image/jpeg") || strings.Contains(html, `src="http`) {
				t.Error("a letter has no scripts, no photo and nothing external")
			}
			if strings.Count(html, `class="letter-paragraph"`) != 2 {
				t.Error("blank paragraphs are left out")
			}
			if r.Template != tpl || r.Title != "Jordan Sample - Cover letter" {
				t.Errorf("rendered %s %q", r.Template, r.Title)
			}
		})
	}
}

func TestLetterWordsFollowTheCVLanguage(t *testing.T) {
	d := Sample()
	d.Layout.Language = "hu"
	r, err := RenderLetterHTML(d, Letter{Date: "2026-11-28", Subject: LetterSubject("hu", "Go fejlesztő"), Paragraphs: []string{"Szia"}}, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	html := string(r.HTML)
	if !strings.Contains(html, "Jelentkezés: Go fejlesztő") || !strings.Contains(html, "2026. nov. 28.") || !strings.Contains(html, `lang="hu"`) {
		t.Errorf("hu letter: %s", html[strings.Index(html, "<body"):])
	}
	if CoverLetterWord("de") != "Anschreiben" || LetterSubject("en", " ") != "" {
		t.Error("words")
	}
}

func TestLetterPDFAndDOCX(t *testing.T) {
	srv, calls := fakeGotenberg(t, func(w http.ResponseWriter) { _, _ = w.Write([]byte("%PDF-1.7 letter")) })
	r, reader := newTestRenderer(t, srv.URL, time.Second)
	f, err := r.LetterPDF(context.Background(), Sample(), sampleLetter(), RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if string(f.Data) != "%PDF-1.7 letter" || f.Filename != "Jordan Sample - Cover letter.pdf" || f.ContentType != ContentTypePDF {
		t.Errorf("pdf %q %s", f.Data, f.Filename)
	}
	if len(*calls) != 1 || !strings.Contains((*calls)[0].files["index.html"], "Dear Hiring Team,") {
		t.Error("the letter's HTML was not sent")
	}
	if !hasMetric(t, reader, "cvdoc_render_duration", "") {
		t.Error("no duration")
	}

	f, err = r.LetterDOCX(context.Background(), Sample(), sampleLetter(), RenderOptions{Template: TemplateCompact})
	if err != nil {
		t.Fatal(err)
	}
	if f.Filename != "Jordan Sample - Cover letter.docx" || f.ContentType != ContentTypeDOCX {
		t.Errorf("docx %s %s", f.Filename, f.ContentType)
	}
	zr, err := zip.NewReader(bytes.NewReader(f.Data), int64(len(f.Data)))
	if err != nil {
		t.Fatal(err)
	}
	var doc string
	for _, file := range zr.File {
		if file.Name == "word/document.xml" {
			rc, _ := file.Open()
			data, _ := io.ReadAll(rc)
			_ = rc.Close()
			doc = string(data)
		}
	}
	for _, want := range []string{"Jordan Sample", "Dear Hiring Team,", "Go &lt;and&gt; PostgreSQL", "Application: Senior Go Developer", "Kind regards,"} {
		if !strings.Contains(doc, want) {
			t.Errorf("document.xml misses %q", want)
		}
	}
	again, _, _ := WriteLetterDOCX(Sample(), sampleLetter(), RenderOptions{Template: TemplateCompact})
	if !bytes.Equal(again, f.Data) {
		t.Error("the same letter gives the same bytes")
	}
}

func TestCleanFilenamePart(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Example: Systems/Kft.", "Example Systems Kft"},
		{"  ..Senior * Go?  Developer..  ", "Senior Go Developer"},
		{"a\tb\nc", "a b c"},
		{`"<|>"`, ""},
		{strings.Repeat("x", 90), strings.Repeat("x", 60)},
	}
	for _, tt := range tests {
		if got := CleanFilenamePart(tt.in, 60); got != tt.want {
			t.Errorf("CleanFilenamePart(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
