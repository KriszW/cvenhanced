package cvsuggestions

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRead(t *testing.T) {
	tests := []struct {
		name     string
		data     []byte
		wantType string
		wantErr  apierrors.Entry
		contains []string
		pages    int
	}{
		{name: "pdf", data: fixture(t, "cv.pdf"), wantType: TypePDF, pages: 2,
			contains: []string{"Senior Backend Engineer\n", "Go microservices with PostgreSQL and Kafka", "Software Engineer - Harrowgate Labs"}},
		{name: "docx", data: fixture(t, "cv.docx"), wantType: TypeDOCX,
			contains: []string{"Szoftverfejlesztő\n", "Senior backend fejlesztő\tFenyvesi Adatműhely Zrt.\nGo és PostgreSQL", "Rendszermérnök"}},
		{name: "text without its byte order mark", data: fixture(t, "cv.txt"), wantType: TypeText,
			contains: []string{"Softwareentwickler\n", "Backend-Entwickler (m/w/d)"}},
		{name: "image-only pdf", data: fixture(t, "image-only.pdf"), wantType: TypePDF, pages: 1, wantErr: apierrors.DiscoverCvNoText},
		{name: "broken pdf", data: fixture(t, "broken.pdf"), wantType: TypePDF, wantErr: apierrors.DiscoverCvUnreadable},
		{name: "zip bomb", data: fixture(t, "bomb.docx"), wantType: TypeDOCX, wantErr: apierrors.DiscoverCvUnreadable},
		{name: "too many zip entries", data: fixture(t, "many-entries.docx"), wantType: TypeDOCX, wantErr: apierrors.DiscoverCvUnreadable},
		{name: "a zip that is not a DOCX", data: zipWithout(t), wantType: TypeDOCX, wantErr: apierrors.DiscoverCvUnsupportedType},
		{name: "picture", data: fixture(t, "picture.png"), wantErr: apierrors.DiscoverCvUnsupportedType},
		{name: "UTF-16 text", data: []byte("\xff\xfeB\x00a\x00c\x00k\x00"), wantErr: apierrors.DiscoverCvUnsupportedType},
		{name: "Latin-1 text", data: []byte("Backend-Entwickler in M\xfcnchen"), wantErr: apierrors.DiscoverCvUnsupportedType},
		{name: "empty", data: nil, wantType: TypeText, wantErr: apierrors.DiscoverCvNoText},
		{name: "only spaces", data: []byte(" \n\t "), wantType: TypeText, wantErr: apierrors.DiscoverCvNoText},
		{name: "over 5 MB", data: bytes.Repeat([]byte("a"), MaxFileBytes+1), wantErr: apierrors.DiscoverCvTooLarge},
		{name: "exactly 5 MB", data: bytes.Repeat([]byte("go "), MaxFileBytes/3), wantType: TypeText},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc, err := Read(context.Background(), tt.data)
			if tt.wantErr.Name != "" {
				var apiErr *apierrors.Error
				if !errors.As(err, &apiErr) || apiErr.Entry != tt.wantErr {
					t.Fatalf("error %v, want %s", err, tt.wantErr.Name)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if doc.Type != tt.wantType {
				t.Errorf("type %q, want %q", doc.Type, tt.wantType)
			}
			if doc.Pages != tt.pages {
				t.Errorf("pages %d, want %d", doc.Pages, tt.pages)
			}
			for _, want := range tt.contains {
				if !strings.Contains(doc.Text, want) {
					t.Errorf("text lacks %q:\n%s", want, doc.Text)
				}
			}
			if len(doc.Text) > MaxTextBytes {
				t.Errorf("kept %d bytes of text, more than %d", len(doc.Text), MaxTextBytes)
			}
		})
	}
}

func zipWithout(t *testing.T) []byte {
	t.Helper()
	data := fixture(t, "cv.docx")
	// The same archive with the document renamed (same length, so the zip stays valid).
	return bytes.ReplaceAll(data, []byte("word/document.xml"), []byte("word/document.xmX"))
}

// A PDF whose reading outlasts the time limit is unreadable, and Read returns at the limit.
func TestReadPDFStopsAtTheTimeLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Read(ctx, fixture(t, "cv.pdf"))
	var apiErr *apierrors.Error
	if !errors.As(err, &apiErr) || apiErr.Entry != apierrors.DiscoverCvUnreadable {
		t.Fatalf("error %v, want DISCOVER_CV_UNREADABLE", err)
	}
}

// The browser tests upload the same PDF (service/frontend/e2e/tests/fixtures/cv.pdf).
func TestTheBrowserTestsUseTheSamePDF(t *testing.T) {
	e2e, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "..", "frontend", "e2e", "tests", "fixtures", "cv.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(e2e, fixture(t, "cv.pdf")) {
		t.Error("the browser tests' cv.pdf differs from testdata/cv.pdf: run go generate ./...")
	}
}
