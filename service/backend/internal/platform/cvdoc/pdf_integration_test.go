//go:build integration

package cvdoc

import (
	"context"
	"math"
	"os"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/google/uuid"
)

// TEST_GOTENBERG_URL points at a Gotenberg like the stack's (gotenberg/gotenberg:8.40.0-chromium,
// JavaScript off, Chromium limited to the request's files); scripts/test.sh starts one.
const envGotenberg = "TEST_GOTENBERG_URL"

var mediaBox = regexp.MustCompile(`/MediaBox\s*\[\s*0 0 ([0-9.]+) ([0-9.]+)\s*\]`)

// Every template prints to a real PDF of the layout's paper size, with the photo, through a real
// Gotenberg: what the stack does.
func TestEveryTemplatePrintsThroughGotenberg(t *testing.T) {
	url := os.Getenv(envGotenberg)
	if url == "" {
		t.Skip(envGotenberg + " is not set (scripts/test.sh sets it)")
	}
	r, err := NewRenderer(Settings{Config: config.Render{GotenbergURL: url, Timeout: 60 * time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	photo := &Photo{ContentType: "image/jpeg", Data: testJPEG(t)}
	sizes := map[PageSize][2]float64{PageA4: {595.28, 841.89}, PageLetter: {612, 792}}
	for _, tpl := range Templates {
		for size, want := range sizes {
			for _, lang := range []string{"en", "hu"} {
				t.Run(string(tpl)+"_"+string(size)+"_"+lang, func(t *testing.T) {
					d := Sample()
					id := uuid.Must(uuid.NewV7())
					d.Basics.PhotoID, d.Layout.PhotoVisible = &id, true
					d.Layout.PageSize, d.Layout.Language = size, lang
					f, err := r.PDF(context.Background(), d, RenderOptions{Template: tpl, Photo: photo})
					if err != nil {
						t.Fatal(err)
					}
					if string(f.Data[:5]) != "%PDF-" {
						t.Fatal("not a PDF")
					}
					boxes := mediaBox.FindAllSubmatch(f.Data, -1)
					if len(boxes) == 0 {
						t.Fatal("no page size in the PDF")
					}
					for _, m := range boxes {
						w, _ := strconv.ParseFloat(string(m[1]), 64)
						h, _ := strconv.ParseFloat(string(m[2]), 64)
						if math.Abs(w-want[0]) > 2 || math.Abs(h-want[1]) > 2 {
							t.Errorf("page %.1f×%.1f pt, want %.1f×%.1f", w, h, want[0], want[1])
						}
					}
					if tpl == TemplateCompact && size == PageA4 {
						d.Layout.PhotoVisible = false
						f, err := r.PDF(context.Background(), d, RenderOptions{Template: tpl})
						if err != nil {
							t.Fatal(err)
						}
						if n := len(mediaBox.FindAllSubmatch(f.Data, -1)); n != 1 {
							t.Errorf("the compact sample takes %d pages", n)
						}
					}
				})
			}
		}
	}
}

// A cover letter prints through a real Gotenberg in every template, on one page of the CV's paper.
func TestEveryTemplatePrintsALetterThroughGotenberg(t *testing.T) {
	url := os.Getenv(envGotenberg)
	if url == "" {
		t.Skip(envGotenberg + " is not set (scripts/test.sh sets it)")
	}
	r, err := NewRenderer(Settings{Config: config.Render{GotenbergURL: url, Timeout: 60 * time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tpl := range Templates {
		t.Run(string(tpl), func(t *testing.T) {
			d := Sample()
			d.Layout.PageSize, d.Layout.Language = PageLetter, "hu"
			f, err := r.LetterPDF(context.Background(), d, sampleLetter(), RenderOptions{Template: tpl})
			if err != nil {
				t.Fatal(err)
			}
			if string(f.Data[:5]) != "%PDF-" || f.ContentType != "application/pdf" {
				t.Fatal("not a PDF")
			}
			boxes := mediaBox.FindAllSubmatch(f.Data, -1)
			if len(boxes) != 1 {
				t.Fatalf("the letter takes %d pages, want 1", len(boxes))
			}
			w, _ := strconv.ParseFloat(string(boxes[0][1]), 64)
			h, _ := strconv.ParseFloat(string(boxes[0][2]), 64)
			if math.Abs(w-612) > 2 || math.Abs(h-792) > 2 {
				t.Errorf("page %.1f×%.1f pt, want Letter", w, h)
			}
		})
	}
}
