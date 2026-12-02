package cvdoc

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	pdf "github.com/Detective-XH/gopdf"
)

// CountPDFPages returns the number of pages in a PDF using gopdf (pure Go).
func CountPDFPages(data []byte) (pages int, err error) {
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return 0, errors.New("cvdoc: not a PDF")
	}
	defer func() {
		if r := recover(); r != nil {
			pages, err = 0, errors.New("cvdoc: panic while reading PDF page count")
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, fmt.Errorf("cvdoc: count PDF pages: %w", err)
	}
	n := r.NumPage()
	if n < 1 {
		return 0, errors.New("cvdoc: PDF has no pages")
	}
	return n, nil
}

// PageCount renders the document to PDF through Gotenberg and returns its printed page count.
func (r *Renderer) PageCount(ctx context.Context, d Document, o RenderOptions) (int, error) {
	f, err := r.PDF(ctx, d, o)
	if err != nil {
		return 0, err
	}
	return CountPDFPages(f.Data)
}
