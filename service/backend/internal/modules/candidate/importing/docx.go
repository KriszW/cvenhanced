package importing

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

const (
	docxMain = "word/document.xml"
	docxRels = "word/_rels/document.xml.rels"
	nsW      = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	nsMC     = "http://schemas.openxmlformats.org/markup-compatibility/2006"
	// maxDOCXPart bounds one part's unpacked size (a ZIP bomb stops here).
	maxDOCXPart = 30 << 20
	// maxDOCXSideParts bounds the headers and footers read.
	maxDOCXSideParts = 12
	// minVisibleDOCXHalfPt drops microscopic hidden Word runs (< 3.5 pt; OOXML w:sz is half-points).
	minVisibleDOCXHalfPt = 7
)

// ExtractDOCX reads the text of a DOCX: the paragraphs of its headers, body and footers in that
// order, one line each (list items start with "• ", table cells are paragraphs too, text boxes are
// read once), and the addresses of its hyperlinks. Deleted (tracked) text and field codes are left
// out. A damaged package is ErrUnreadable; one without text ErrNoText.
func ExtractDOCX(data []byte) (Text, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Text{}, ErrUnreadable
	}
	parts := map[string]*zip.File{}
	var headers, footers []string
	for _, f := range zr.File {
		parts[f.Name] = f
		switch {
		case strings.HasPrefix(f.Name, "word/header") && strings.HasSuffix(f.Name, ".xml"):
			headers = append(headers, f.Name)
		case strings.HasPrefix(f.Name, "word/footer") && strings.HasSuffix(f.Name, ".xml"):
			footers = append(footers, f.Name)
		}
	}
	main, ok := parts[docxMain]
	if !ok {
		return Text{}, ErrUnreadable
	}
	sort.Strings(headers)
	sort.Strings(footers)

	var lines []string
	seen := map[string]bool{}
	side := func(names []string) error {
		for i, name := range names {
			if i >= maxDOCXSideParts {
				break
			}
			part, err := docxParagraphs(parts[name])
			if err != nil {
				return err
			}
			for _, l := range part {
				// Headers repeat (first page, even pages): each line once.
				if !seen[l] {
					seen[l] = true
					lines = append(lines, l)
				}
			}
		}
		return nil
	}
	if err := side(headers); err != nil {
		return Text{}, err
	}
	body, err := docxParagraphs(main)
	if err != nil {
		return Text{}, err
	}
	lines = append(lines, body...)
	if err := side(footers); err != nil {
		return Text{}, err
	}
	text := Text{Body: cleanLines(lines)}
	if rels, ok := parts[docxRels]; ok {
		text.Links = docxLinks(rels)
	}
	if !hasText(text.Body) {
		return Text{}, ErrNoText
	}
	return text, nil
}

func readPart(f *zip.File) ([]byte, error) {
	if f.UncompressedSize64 > maxDOCXPart {
		return nil, ErrUnreadable
	}
	rc, err := f.Open()
	if err != nil {
		return nil, ErrUnreadable
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, maxDOCXPart+1))
	if err != nil || len(data) > maxDOCXPart {
		return nil, ErrUnreadable
	}
	return data, nil
}

// paragraph is a paragraph being read; paragraphs nest (a text box inside a run).
type paragraph struct {
	b    strings.Builder
	list bool
}

// docxParagraphs reads one WordprocessingML part into its paragraphs' lines, skipping hidden runs
// (w:vanish, w:webHidden, or microscopic font size < 3.5 pt) used in prompt-injection attacks.
func docxParagraphs(f *zip.File) ([]string, error) {
	data, err := readPart(f)
	if err != nil {
		return nil, err
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	var (
		lines    []string
		stack    []*paragraph
		runStack []bool
		inPPr    int
		inRPr    int
	)
	top := func() *paragraph {
		if len(stack) == 0 {
			return nil
		}
		return stack[len(stack)-1]
	}
	runHidden := func() bool {
		return len(runStack) > 0 && runStack[len(runStack)-1]
	}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrUnreadable, err)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			if el.Name.Space == nsMC && el.Name.Local == "Fallback" {
				// The same content as the Choice next to it, for older readers.
				if err := dec.Skip(); err != nil {
					return nil, ErrUnreadable
				}
				continue
			}
			if el.Name.Space != nsW {
				continue
			}
			p := top()
			switch el.Name.Local {
			case "p":
				stack = append(stack, &paragraph{})
			case "pPr":
				inPPr++
			case "r":
				runStack = append(runStack, false)
			case "rPr":
				if inPPr == 0 && len(runStack) > 0 {
					inRPr++
				}
			case "vanish", "webHidden":
				if inRPr > 0 && len(runStack) > 0 && isWordToggleOn(el.Attr) {
					runStack[len(runStack)-1] = true
				}
			case "sz":
				if inRPr > 0 && len(runStack) > 0 && isMicroscopicWordSize(el.Attr) {
					runStack[len(runStack)-1] = true
				}
			case "t":
				var t struct {
					Text string `xml:",chardata"`
				}
				if err := dec.DecodeElement(&t, &el); err != nil {
					return nil, ErrUnreadable
				}
				if p != nil && !runHidden() {
					p.b.WriteString(t.Text)
				}
			case "tab", "ptab":
				if p != nil && !runHidden() {
					p.b.WriteByte(' ')
				}
			case "br", "cr":
				if p != nil && !runHidden() {
					p.b.WriteByte('\n')
				}
			case "noBreakHyphen":
				if p != nil && !runHidden() {
					p.b.WriteByte('-')
				}
			case "numPr":
				if p != nil {
					p.list = true
				}
			}
		case xml.EndElement:
			if el.Name.Space != nsW {
				continue
			}
			switch el.Name.Local {
			case "pPr":
				if inPPr > 0 {
					inPPr--
				}
			case "rPr":
				if inPPr == 0 && inRPr > 0 {
					inRPr--
				}
			case "r":
				if len(runStack) > 0 {
					runStack = runStack[:len(runStack)-1]
				}
			case "p":
				if len(stack) == 0 {
					continue
				}
				p := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				for i, l := range strings.Split(p.b.String(), "\n") {
					l = cleanLine(l)
					if l == "" {
						continue
					}
					if p.list && i == 0 {
						l = "• " + l
					}
					lines = append(lines, l)
				}
			}
		}
	}
	return lines, nil
}

func isWordToggleOn(attrs []xml.Attr) bool {
	for _, a := range attrs {
		if a.Name.Local == "val" {
			v := strings.ToLower(strings.TrimSpace(a.Value))
			return v != "0" && v != "false" && v != "off"
		}
	}
	return true
}

func isMicroscopicWordSize(attrs []xml.Attr) bool {
	for _, a := range attrs {
		if a.Name.Local == "val" {
			v, err := strconv.Atoi(strings.TrimSpace(a.Value))
			return err == nil && v > 0 && v < minVisibleDOCXHalfPt
		}
	}
	return false
}

// docxLinks reads the external hyperlink targets of the main part's relationships.
func docxLinks(f *zip.File) []string {
	data, err := readPart(f)
	if err != nil {
		return nil
	}
	var rels struct {
		Items []struct {
			Type       string `xml:"Type,attr"`
			Target     string `xml:"Target,attr"`
			TargetMode string `xml:"TargetMode,attr"`
		} `xml:"Relationship"`
	}
	if xml.Unmarshal(data, &rels) != nil {
		return nil
	}
	var out []string
	for _, r := range rels.Items {
		if strings.HasSuffix(r.Type, "/hyperlink") && strings.EqualFold(r.TargetMode, "External") && r.Target != "" {
			out = append(out, r.Target)
		}
	}
	return out
}
