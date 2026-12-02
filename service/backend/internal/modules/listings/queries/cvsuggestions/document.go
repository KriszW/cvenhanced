package cvsuggestions

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	pdf "github.com/Detective-XH/gopdf"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
)

// Limits on what a CV may be (D-27) and on the work spent reading one: a hostile file costs at
// most these.
const (
	// MaxFileBytes is the largest CV accepted.
	MaxFileBytes = 5 << 20
	// MaxPDFPages is the most pages a PDF CV may have.
	MaxPDFPages = 30
	// PDFTimeout bounds the time spent reading a PDF.
	PDFTimeout = 10 * time.Second
	// MaxZipEntries is the most entries a DOCX may have (a real CV has a few dozen).
	MaxZipEntries = 1000
	// MaxDocumentXMLBytes caps word/document.xml after decompression.
	MaxDocumentXMLBytes = 20 << 20
	// MaxTextBytes is how much text is kept from a CV for matching; the rest is ignored.
	MaxTextBytes = 512 << 10
)

// Document types, as the API names them.
const (
	TypePDF  = "pdf"
	TypeDOCX = "docx"
	TypeText = "text"
)

// Document is a CV's text, in memory only.
type Document struct {
	Type  string
	Pages int // PDF only
	Text  string
}

// The reading errors, as catalogue errors with fixed messages: nothing from the file ever reaches
// an error, a log line or a span.
var (
	errUnsupported = apierrors.DiscoverCvUnsupportedType.Err()
	errTooLarge    = apierrors.DiscoverCvTooLarge.Err()
	errUnreadable  = apierrors.DiscoverCvUnreadable.Err()
	errNoText      = apierrors.DiscoverCvNoText.Err()
)

// Read recognises the CV by its content (never its name or declared type) and returns its text.
// It never writes the file anywhere.
func Read(ctx context.Context, data []byte) (Document, error) {
	if len(data) > MaxFileBytes {
		return Document{}, errTooLarge
	}
	var doc Document
	var err error
	switch {
	case isPDF(data):
		doc.Type = TypePDF
		doc.Text, doc.Pages, err = readPDF(ctx, data)
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		doc.Type = TypeDOCX
		doc.Text, err = readDOCX(data)
	case utf8.Valid(data) && !bytes.ContainsRune(data, 0):
		doc.Type = TypeText
		doc.Text = string(bytes.TrimPrefix(data, []byte("\ufeff")))
	default:
		return Document{}, errUnsupported
	}
	if err != nil {
		return doc, err
	}
	if len(doc.Text) > MaxTextBytes {
		doc.Text = strings.ToValidUTF8(doc.Text[:MaxTextBytes], "")
	}
	if strings.TrimSpace(doc.Text) == "" {
		return doc, errNoText
	}
	return doc, nil
}

// isPDF: "%PDF-" within the first kilobyte (readers allow some junk before it).
func isPDF(data []byte) bool {
	return bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-"))
}

// ---- PDF -----------------------------------------------------------------------------------

// readPDF reads every page's text, in a goroutine bounded by PDFTimeout. The PDF library panics on
// some malformed files; a panic is an unreadable file. When the time is up, the file's reader
// fails every further read, so the library stops soon after.
func readPDF(ctx context.Context, data []byte) (string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, PDFTimeout)
	defer cancel()
	type result struct {
		text  string
		pages int
		err   error
	}
	done := make(chan result, 1)
	go func() {
		var res result
		defer func() {
			if recover() != nil {
				res = result{err: errUnreadable}
			}
			done <- res
		}()
		res.text, res.pages, res.err = pdfText(ctx, data)
	}()
	select {
	case res := <-done:
		return res.text, res.pages, res.err
	case <-ctx.Done():
		return "", 0, errUnreadable
	}
}

func pdfText(ctx context.Context, data []byte) (string, int, error) {
	r, err := pdf.NewReader(ctxReaderAt{ctx: ctx, r: bytes.NewReader(data)}, int64(len(data)))
	if err != nil {
		return "", 0, errUnreadable // includes encrypted files
	}
	pages := r.NumPage()
	if pages <= 0 || pages > MaxPDFPages {
		return "", pages, errUnreadable
	}
	var b strings.Builder
	for i := 1; i <= pages && b.Len() < MaxTextBytes; i++ {
		if ctx.Err() != nil {
			return "", pages, errUnreadable
		}
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		writeLines(&b, p.Content().Text)
	}
	if ctx.Err() != nil {
		return "", pages, errUnreadable
	}
	return b.String(), pages, nil
}

// writeLines lays a page's glyphs out as text: a new line where the baseline moves, a space where
// a gap between glyphs is wider than a fraction of the font size (PDFs often position words
// instead of writing spaces).
func writeLines(b *strings.Builder, glyphs []pdf.Text) {
	var prev *pdf.Text
	for i := range glyphs {
		g := &glyphs[i]
		if prev != nil {
			size := math.Max(math.Max(g.FontSize, prev.FontSize), 1)
			switch {
			case math.Abs(g.Y-prev.Y) > size/2:
				b.WriteByte('\n')
			case g.X > prev.X+prev.W+size/5 || g.X < prev.X-size/5:
				b.WriteByte(' ')
			}
		}
		b.WriteString(g.S)
		prev = g
	}
	b.WriteByte('\n')
}

// ctxReaderAt fails every read once ctx is done.
type ctxReaderAt struct {
	ctx context.Context //nolint:containedctx // the reader is handed to a library that takes no context
	r   io.ReaderAt
}

func (c ctxReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.ReadAt(p, off)
}

// ---- DOCX ----------------------------------------------------------------------------------

// readDOCX reads word/document.xml from the zip: at most MaxZipEntries entries, the document at
// most MaxDocumentXMLBytes after decompression (counted while reading, never trusting the size the
// zip states). A zip without it is not a DOCX.
func readDOCX(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errUnreadable
	}
	if len(zr.File) > MaxZipEntries {
		return "", errUnreadable
	}
	var doc *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			doc = f
			break
		}
	}
	if doc == nil {
		return "", errUnsupported
	}
	rc, err := doc.Open()
	if err != nil {
		return "", errUnreadable
	}
	defer func() { _ = rc.Close() }()
	capped := &capReader{r: rc, left: MaxDocumentXMLBytes}
	text, err := documentText(capped)
	if capped.left < 0 {
		return "", errUnreadable
	}
	return text, err
}

var errOverCap = errors.New("over the size cap")

// capReader fails once more than left bytes were read.
type capReader struct {
	r    io.Reader
	left int64
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.left < 0 {
		return 0, errOverCap
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	if c.left < 0 {
		return n, errOverCap
	}
	return n, err
}

// The WordprocessingML namespace.
const wordML = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

// documentText is the text of a WordprocessingML document: the w:t runs, a tab for w:tab, a line
// break for w:br, w:cr and the end of every paragraph.
func documentText(r io.Reader) (string, error) {
	dec := xml.NewDecoder(r)
	var b strings.Builder
	inText := false
	for b.Len() < MaxTextBytes {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", errUnreadable
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Space != wordML {
				continue
			}
			switch t.Name.Local {
			case "t":
				inText = true
			case "tab":
				b.WriteByte('\t')
			case "br", "cr":
				b.WriteByte('\n')
			}
		case xml.EndElement:
			if t.Name.Space != wordML {
				continue
			}
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				b.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				b.Write(t)
			}
		}
	}
	return b.String(), nil
}
