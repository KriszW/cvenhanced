package cvdoc

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCountPDFPages(t *testing.T) {
	t.Parallel()
	samplePath := filepath.Join("..", "..", "modules", "candidate", "importing", "testdata", "sample-cv.pdf")
	data, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatalf("read sample PDF: %v", err)
	}
	n, err := CountPDFPages(data)
	if err != nil {
		t.Fatalf("CountPDFPages(sample-cv.pdf): %v", err)
	}
	if n != 2 {
		t.Fatalf("CountPDFPages(sample-cv.pdf) = %d, want 2", n)
	}
	if _, err := CountPDFPages([]byte("not a pdf")); err == nil {
		t.Fatal("CountPDFPages(non-PDF) = nil, want error")
	}
}
