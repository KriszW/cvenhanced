package importing

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	pdf "github.com/Detective-XH/gopdf"
)

// MaxPDFPages is how many pages of a PDF are read; a CV has a few.
const MaxPDFPages = 30

const (
	// minVisibleWordPt drops microscopic hidden PDF text (e.g. 0.5-2pt prompt-injection text tucked
	// into margins or between lines). Legible CV footnotes are 6pt or larger.
	minVisibleWordPt = 3.5
	// maxPopplerBytes bounds pdftotext's stdout so a crafted PDF cannot exhaust memory.
	maxPopplerBytes = 16 << 20
)

// ExtractPDF reads the text of a PDF with Poppler's pdftotext (-bbox-layout, -nodiag) for accurate
// font/CMap decoding and column-major layout, while filtering out microscopic (< 3.5 pt) and
// off-page hidden text used in prompt-injection attacks. Link annotations are read with gopdf. If
// pdftotext is not installed on the host (e.g. bare unit tests outside Docker), it falls back to
// gopdf's column-major Blocks extraction. An encrypted, damaged or unparsable PDF is ErrUnreadable;
// one without text (a scan: no OCR here) is ErrNoText.
func ExtractPDF(ctx context.Context, data []byte) (Text, error) {
	if err := ctx.Err(); err != nil {
		return Text{}, err
	}
	if bin, err := exec.LookPath("pdftotext"); err == nil {
		return extractPDFWithPoppler(ctx, bin, data)
	}
	return extractPDFWithGoPDF(ctx, data)
}

func extractPDFWithPoppler(ctx context.Context, bin string, data []byte) (Text, error) {
	//nolint:gosec // bin is resolved via exec.LookPath("pdftotext") with constant flags and stdin/stdout pipes.
	cmd := exec.CommandContext(ctx, bin,
		"-q",
		"-f", "1",
		"-l", strconv.Itoa(MaxPDFPages),
		"-enc", "UTF-8",
		"-nodiag",
		"-bbox-layout",
		"-", "-",
	)
	// Never pass host/container secrets or environment variables to the PDF parser subprocess.
	cmd.Env = []string{"LC_ALL=C.UTF-8", "LANG=C.UTF-8"}
	cmd.Stdin = bytes.NewReader(data)
	out := &cappedBuffer{max: maxPopplerBytes}
	cmd.Stdout = out
	cmd.Stderr = io.Discard

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Text{}, ctx.Err()
		}
		return Text{}, fmt.Errorf("%w: pdftotext: %w", ErrUnreadable, err)
	}
	if out.overflow {
		return Text{}, fmt.Errorf("%w: extracted PDF text exceeds limit", ErrUnreadable)
	}

	lines, pages, err := parseBBoxLayout(out.buf.Bytes())
	if err != nil {
		return Text{}, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	goPDFPages, links := extractPDFMetadata(data)
	if goPDFPages > pages {
		pages = goPDFPages
	}
	text := Text{
		Body:  cleanLines(splitLines(lines)),
		Links: links,
		Pages: pages,
	}
	if !hasText(text.Body) {
		return Text{}, ErrNoText
	}
	return text, nil
}

type cappedBuffer struct {
	buf      bytes.Buffer
	max      int
	overflow bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.overflow {
		return len(p), nil
	}
	rem := c.max - c.buf.Len()
	if len(p) > rem {
		c.buf.Write(p[:rem])
		c.overflow = true
		return len(p), nil
	}
	return c.buf.Write(p)
}

// parseBBoxLayout reads Poppler's -bbox-layout XHTML into reading-order lines grouped by block,
// dropping microscopic (< minVisibleWordPt) and off-page words.
func parseBBoxLayout(raw []byte) ([]string, int, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity

	var (
		lines     []string
		lineWords []string
		pages     int
		pageW     float64
		pageH     float64
		inLine    bool
	)
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, 0, err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "page":
				pages++
				pageW = attrFloat(el.Attr, "width")
				pageH = attrFloat(el.Attr, "height")
			case "line":
				inLine = true
				lineWords = lineWords[:0]
			case "word":
				var word struct {
					Text string `xml:",chardata"`
				}
				if err := dec.DecodeElement(&word, &el); err != nil {
					return nil, 0, err
				}
				if !inLine {
					continue
				}
				if !visibleWordBox(el.Attr, pageW, pageH) {
					continue
				}
				if w := cleanLine(word.Text); w != "" {
					lineWords = append(lineWords, w)
				}
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "line":
				if len(lineWords) > 0 {
					lines = append(lines, strings.Join(lineWords, " "))
				}
				inLine = false
			case "block":
				lines = append(lines, "")
			}
		}
	}
	return lines, pages, nil
}

func visibleWordBox(attrs []xml.Attr, pageW, pageH float64) bool {
	xMin := attrFloat(attrs, "xMin")
	yMin := attrFloat(attrs, "yMin")
	xMax := attrFloat(attrs, "xMax")
	yMax := attrFloat(attrs, "yMax")
	if yMax-yMin < minVisibleWordPt {
		return false
	}
	if pageW > 0 && pageH > 0 {
		if xMax <= 0 || xMin >= pageW || yMax <= 0 || yMin >= pageH {
			return false
		}
	}
	return true
}

func attrFloat(attrs []xml.Attr, name string) float64 {
	for _, a := range attrs {
		if a.Name.Local == name {
			v, _ := strconv.ParseFloat(strings.TrimSpace(a.Value), 64)
			return v
		}
	}
	return 0
}

// extractPDFMetadata reads page count and link annotations with gopdf, returning zero values if
// gopdf cannot parse a PDF that Poppler handled.
func extractPDFMetadata(data []byte) (pages int, links []string) {
	defer func() {
		if r := recover(); r != nil {
			pages, links = 0, nil
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return 0, nil
	}
	pages = r.NumPage()
	if rawLinks, err := r.Links(); err == nil {
		for _, l := range rawLinks {
			if l.URI != "" {
				links = append(links, l.URI)
			}
		}
	}
	return pages, links
}

func extractPDFWithGoPDF(ctx context.Context, data []byte) (text Text, err error) {
	defer func() {
		// gopdf recovers its own parser panics; this guards the rest of the walk.
		if r := recover(); r != nil {
			text, err = Text{}, fmt.Errorf("%w: panic while reading the PDF", ErrUnreadable)
		}
	}()
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Text{}, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	pages := r.NumPage()
	var lines []string
	for i := 1; i <= min(pages, MaxPDFPages); i++ {
		if err := ctx.Err(); err != nil {
			return Text{}, err
		}
		p := r.Page(i)
		if p.V.IsNull() {
			continue
		}
		blocks, err := p.Blocks()
		if err != nil || len(blocks) == 0 {
			plain, perr := p.GetPlainText(nil)
			if perr != nil {
				continue
			}
			lines = append(lines, plain, "")
			continue
		}
		for _, b := range blocks {
			lines = append(lines, b.S, "")
		}
	}
	text = Text{Body: cleanLines(splitLines(lines)), Pages: pages}
	if links, err := r.Links(); err == nil {
		for _, l := range links {
			if l.URI != "" {
				text.Links = append(text.Links, l.URI)
			}
		}
	}
	if !hasText(text.Body) {
		return Text{}, ErrNoText
	}
	return text, nil
}

// splitLines splits entries that hold several lines (a page's plain text).
func splitLines(in []string) []string {
	var out []string
	for _, s := range in {
		out = append(out, strings.Split(s, "\n")...)
	}
	return out
}
