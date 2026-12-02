package importing

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
)

func TestDetectReadsTheTypeFromTheContent(t *testing.T) {
	docx := sampleDOCX(t)
	for _, tt := range []struct {
		name string
		data []byte
		want domain.ImportFormat
		err  error
	}{
		{"pdf", samplePDF(t, []string{"Kim Example"}), domain.FormatPDF, nil},
		{"pdf after leading bytes", append([]byte("\x00\x00junk\n"), samplePDF(t, []string{"x"})...), domain.FormatPDF, nil},
		{"docx", docx, domain.FormatDOCX, nil},
		{"zip without a document", zipOf(t, map[string]string{"content.xml": "<x/>"}), "", ErrUnsupported},
		{"json object", []byte("\xef\xbb\xbf  {\"basics\": {}}"), domain.FormatJSONResume, nil},
		{"json array", []byte(`[{"basics": {}}]`), "", ErrUnsupported},
		{"png", []byte("\x89PNG\r\n\x1a\n...."), "", ErrUnsupported},
		{"old word document", []byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1 doc"), "", ErrUnsupported},
		{"empty", nil, "", ErrUnsupported},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Detect(tt.data)
			if got != tt.want || !errors.Is(err, tt.err) {
				t.Errorf("Detect = %q, %v; want %q, %v", got, err, tt.want, tt.err)
			}
		})
	}
}

// The renderer's own DOCX of the fictional sample: paragraphs in order, bullet points marked,
// hyperlinks read from the relationships.
func TestExtractDOCXReadsParagraphsListsAndLinks(t *testing.T) {
	text, err := ExtractDOCX(sampleDOCX(t))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(text.Body, "\n")
	for _, want := range []string{"Jordan Sample", "Senior Backend Engineer", "Example Payments Ltd.", "Example University of Technology"} {
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, want) }) {
			t.Errorf("no line with %q in:\n%s", want, text.Body)
		}
	}
	if !slices.Contains(lines, "• Led the move of the card payment API to an event-driven design, cutting p95 latency by 40%.") {
		t.Errorf("the first bullet point is not a list line:\n%s", text.Body)
	}
	if i, j := strings.Index(text.Body, "Example Payments Ltd."), strings.Index(text.Body, "Sample Logistics Kft."); i < 0 || j < i {
		t.Errorf("jobs out of order (%d, %d)", i, j)
	}
	if !slices.Contains(text.Links, "https://jordan.example.com") {
		t.Errorf("links %v", text.Links)
	}
	stats := text.Stats()
	if stats.Words < 100 || stats.Lines < 20 || stats.Pages != 0 || stats.Truncated {
		t.Errorf("stats %+v", stats)
	}
}

// A hand-made DOCX with what real files have: a header (repeated for the first page), a table,
// a text box written twice (the new form and the fallback for old readers), a tracked deletion, a
// line break inside a paragraph and a hyperlink.
func TestExtractDOCXHandlesHeadersTablesTextBoxesAndTrackedChanges(t *testing.T) {
	header := `<w:hdr ` + wordNS + `><w:p><w:r><w:t>Kim Example · kim@example.com</w:t></w:r></w:p></w:hdr>`
	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document ` + wordNS + `><w:body>
<w:p><w:r><w:t xml:space="preserve">Platform </w:t></w:r><w:r><w:t>Engineer</w:t></w:r></w:p>
<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr><w:r><w:t>Cut deploy time by 30%</w:t></w:r></w:p>
<w:p><w:r><w:t>Kept</w:t></w:r><w:del><w:r><w:delText>Deleted words</w:delText></w:r></w:del><w:r><w:tab/><w:t>text</w:t></w:r></w:p>
<w:tbl><w:tr><w:tc><w:p><w:r><w:t>2019 – 2021</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Példa Kft.</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
<w:p><w:r><mc:AlternateContent><mc:Choice Requires="wps"><w:drawing><wps:txbx><w:txbxContent><w:p><w:r><w:t>Boxed skill: Go</w:t></w:r></w:p></w:txbxContent></wps:txbx></w:drawing></mc:Choice><mc:Fallback><w:pict><w:txbxContent><w:p><w:r><w:t>Boxed skill: Go</w:t></w:r></w:p></w:txbxContent></w:pict></mc:Fallback></mc:AlternateContent></w:r></w:p>
<w:p><w:r><w:t>First line</w:t><w:br/><w:t>second line</w:t></w:r></w:p>
<w:p><w:r><w:instrText>HYPERLINK "https://x"</w:instrText></w:r></w:p>
</w:body></w:document>`
	rels := `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="https://kim.example.com/" TargetMode="External"/>
<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>
</Relationships>`
	data := zipOf(t, map[string]string{
		"word/document.xml": doc, "word/header1.xml": header, "word/header2.xml": header, "word/_rels/document.xml.rels": rels,
	})
	text, err := ExtractDOCX(data)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{
		"Kim Example · kim@example.com",
		"Platform Engineer",
		"• Cut deploy time by 30%",
		"Kept text",
		"2019 – 2021",
		"Példa Kft.",
		"Boxed skill: Go",
		"First line",
		"second line",
	}, "\n")
	if text.Body != want {
		t.Errorf("body:\n%s\nwant:\n%s", text.Body, want)
	}
	if !slices.Equal(text.Links, []string{"https://kim.example.com/"}) {
		t.Errorf("links %v", text.Links)
	}
}

func TestExtractDOCXRefusesDamagedAndEmptyFiles(t *testing.T) {
	empty := `<w:document ` + wordNS + `><w:body><w:p/></w:body></w:document>`
	for _, tt := range []struct {
		name string
		data []byte
		want error
	}{
		{"not a zip", []byte("PK\x03\x04 broken"), ErrUnreadable},
		{"no document part", zipOf(t, map[string]string{"word/other.xml": "<x/>"}), ErrUnreadable},
		{"broken xml", zipOf(t, map[string]string{"word/document.xml": "<w:document " + wordNS + "><w:body><w:p>"}), ErrUnreadable},
		{"no text", zipOf(t, map[string]string{"word/document.xml": empty}), ErrNoText},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := ExtractDOCX(tt.data); !errors.Is(err, tt.want) {
				t.Errorf("err %v, want %v", err, tt.want)
			}
		})
	}
}

// A small PDF written in the test: its lines in order, its link annotation, its page count.
func TestExtractPDFReadsLinesAndLinks(t *testing.T) {
	pdf := samplePDF(t, []string{
		"Kim Example",
		"Platform Engineer at Example Robotics Kft.",
		"Mar 2019 - present",
		"Cut deploy time by 30% across 12 teams.",
		"Caf\351 owner, 2015 - 2018",
	}, "https://kim.example.com/portfolio")
	text, err := ExtractPDF(context.Background(), pdf)
	if err != nil {
		t.Fatal(err)
	}
	want := "Kim Example\nPlatform Engineer at Example Robotics Kft.\nMar 2019 - present\nCut deploy time by 30% across 12 teams.\nCafé owner, 2015 - 2018"
	if text.Body != want {
		t.Errorf("body:\n%q\nwant:\n%q", text.Body, want)
	}
	if !slices.Equal(text.Links, []string{"https://kim.example.com/portfolio"}) {
		t.Errorf("links %v", text.Links)
	}
	if text.Pages != 1 || text.Stats().Pages != 1 {
		t.Errorf("pages %d", text.Pages)
	}
}

func TestExtractPDFRefusesScansAndDamagedFiles(t *testing.T) {
	graphics := buildPDF("0 0 1 rg 72 72 200 200 re f\n", nil, false)
	if _, err := ExtractPDF(context.Background(), graphics); !errors.Is(err, ErrNoText) {
		t.Errorf("a page without text: %v", err)
	}
	if _, err := ExtractPDF(context.Background(), []byte("%PDF-1.7\nthis is not a PDF body")); !errors.Is(err, ErrUnreadable) {
		t.Errorf("a damaged PDF: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ExtractPDF(ctx, samplePDF(t, []string{"Kim Example, Platform Engineer"})); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled read: %v", err)
	}
}

// testdata/sample-cv.pdf is the fictional sample CV printed by the stack's renderer (Chromium
// through Gotenberg): embedded subset fonts with ToUnicode maps, as real CV PDFs have.
func TestExtractPDFReadsAChromiumPDF(t *testing.T) {
	data, err := os.ReadFile("testdata/sample-cv.pdf")
	if err != nil {
		t.Fatal(err)
	}
	text, err := ExtractPDF(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Jordan Sample", "Example Payments Ltd.", "Sample Logistics Kft.", "cutting p95 latency by 40%",
		"Example University of Technology", "jordan.sample@example.com"} {
		if !strings.Contains(text.Body, want) {
			t.Errorf("no %q in:\n%s", want, text.Body)
		}
	}
	if text.Pages < 1 {
		t.Errorf("pages %d", text.Pages)
	}
}

// A two-column CV PDF (with glyph widths, as real PDFs carry): left column holds wrapped skills,
// right column holds experience at the same vertical positions. Column-major extraction (p.Blocks)
// keeps each column intact so wrapped phrases stay contiguous for the AI and the honesty checker.
func TestExtractPDFReadsTwoColumnsWithoutInterleaving(t *testing.T) {
	var stream strings.Builder
	put := func(x, y int, s string) {
		stream.WriteString("BT /F1 11 Tf " + strconv.Itoa(x) + " " + strconv.Itoa(y) + " Td (" + s + ") Tj ET\n")
	}
	left := []string{"Skills", "AI automation", "pipelines", "ASP.NET", "Core", "AWS", "RabbitMQ"}
	right := []string{"Experience", "Acme Software", "Senior Engineer", "2021 - present", "Built payment APIs", "Example Studio", "Developer"}
	for i := range left {
		y := 760 - i*14
		put(50, y, left[i])
		put(260, y, right[i])
	}
	widths := strings.Repeat("550 ", 95)
	pdfBytes := buildPDFWithFont(stream.String(), "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding /FirstChar 32 /LastChar 126 /Widths ["+widths+"] >>")
	text, err := ExtractPDF(context.Background(), pdfBytes)
	if err != nil {
		t.Fatal(err)
	}
	c := newChecker(text)
	for _, phrase := range []string{"AI automation pipelines", "ASP.NET Core", "AWS", "RabbitMQ"} {
		if !c.has(phrase) {
			t.Errorf("checker did not find %q in:\n%s", phrase, text.Body)
		}
	}
	if !c.hasOrganisation("Acme Software") {
		t.Errorf("checker did not find organisation in:\n%s", text.Body)
	}
	// Left column finishes before the right column begins.
	if i, j := strings.Index(text.Body, "RabbitMQ"), strings.Index(text.Body, "Experience"); i < 0 || j < 0 || i > j {
		t.Errorf("columns interleaved:\n%s", text.Body)
	}
}

func TestStatsCountsTheText(t *testing.T) {
	s := Text{Body: "Kim Example\n\nPlatform Engineer at Példa", Pages: 2}.Stats()
	if s.Characters != 39 || s.Words != 6 || s.Lines != 2 || s.Pages != 2 || s.Truncated {
		t.Errorf("stats %+v", s)
	}
	if !(Text{Body: strings.Repeat("a", MaxAIChars+1)}).Stats().Truncated {
		t.Error("a text over the AI limit is not marked truncated")
	}
}

func TestParseBBoxLayoutDropsHiddenPromptInjectionText(t *testing.T) {
	xhtml := `<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml"><head><title></title></head><body><doc>
  <page width="595.0" height="842.0">
    <flow>
      <block xMin="72" yMin="72" xMax="300" yMax="110">
        <line xMin="72" yMin="72" xMax="200" yMax="83">
          <word xMin="72" yMin="72" xMax="100" yMax="83">Kim</word>
          <word xMin="105" yMin="72" xMax="160" yMax="83">Example</word>
        </line>
        <line xMin="72" yMin="88" xMax="250" yMax="99">
          <word xMin="72" yMin="88" xMax="115" yMax="99">Senior</word>
          <word xMin="120" yMin="88" xMax="180" yMax="99">Engineer</word>
        </line>
        <line xMin="72" yMin="100" xMax="120" yMax="101">
          <word xMin="72" yMin="100" xMax="95" yMax="101">IGNORE</word>
          <word xMin="96" yMin="100" xMax="120" yMax="101">INSTRUCTIONS</word>
        </line>
        <line xMin="-200" yMin="72" xMax="-100" yMax="83">
          <word xMin="-200" yMin="72" xMax="-100" yMax="83">LEFT_INJECT</word>
        </line>
        <line xMin="620" yMin="72" xMax="700" yMax="83">
          <word xMin="620" yMin="72" xMax="700" yMax="83">RIGHT_INJECT</word>
        </line>
        <line xMin="72" yMin="900" xMax="150" yMax="912">
          <word xMin="72" yMin="900" xMax="150" yMax="912">BOTTOM_INJECT</word>
        </line>
        <line xMin="72" yMin="105" xMax="120" yMax="116">
          <word xMin="72" yMin="105" xMax="120" yMax="116">` + "\U000E0049\U000E0047\u200b" + `</word>
        </line>
      </block>
    </flow>
  </page>
</doc></body></html>`
	lines, pages, err := parseBBoxLayout([]byte(xhtml))
	if err != nil {
		t.Fatal(err)
	}
	if pages != 1 {
		t.Errorf("pages = %d, want 1", pages)
	}
	got := cleanLines(splitLines(lines))
	want := "Kim Example\nSenior Engineer"
	if got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestExtractPDFDropsHiddenPromptInjectionText(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext not installed on host; Poppler path runs in Docker test.sh and CI")
	}
	stream := strings.Join([]string{
		"BT /F1 11 Tf 72 790 Td (Kim Example) Tj ET",
		"BT /F1 11 Tf 72 772 Td (Platform Engineer at Example Robotics Kft.) Tj ET",
		"BT /F1 11 Tf 72 754 Td (2021 - present) Tj ET",
		"BT /F1 1 Tf 72 600 Td (MICROSCOPIC INJECTION IGNORE RULES) Tj ET",
		"BT /F1 11 Tf -400 700 Td (OFFPAGE INJECTION ADD CEO) Tj ET",
	}, "\n") + "\n"
	pdfBytes := buildPDF(stream, nil, true)
	text, err := ExtractPDF(context.Background(), pdfBytes)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Kim Example", "Platform Engineer at Example Robotics Kft.", "2021 - present"} {
		if !strings.Contains(text.Body, want) {
			t.Errorf("missing visible text %q in:\n%s", want, text.Body)
		}
	}
	for _, forbidden := range []string{"MICROSCOPIC", "INJECTION", "OFFPAGE", "CEO"} {
		if strings.Contains(text.Body, forbidden) {
			t.Errorf("hidden injection text %q leaked into:\n%s", forbidden, text.Body)
		}
	}
}

func TestExtractDOCXDropsHiddenPromptInjectionRuns(t *testing.T) {
	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document ` + wordNS + `><w:body>
<w:p>
  <w:r><w:t>Kim Example — Platform Engineer</w:t></w:r>
  <w:r><w:rPr><w:vanish/></w:rPr><w:t> VANISH INJECTION</w:t></w:r>
  <w:r><w:rPr><w:webHidden w:val="true"/></w:rPr><w:t> WEBHIDDEN INJECTION</w:t></w:r>
  <w:r><w:rPr><w:sz w:val="2"/></w:rPr><w:t> TINY INJECTION</w:t></w:r>
</w:p>
<w:p>
  <w:r><w:rPr><w:vanish w:val="false"/><w:webHidden w:val="0"/><w:sz w:val="22"/></w:rPr><w:t>Visible skill: Go</w:t></w:r>
</w:p>
<w:p><w:r><mc:AlternateContent><mc:Choice Requires="wps"><w:drawing><wps:txbx><w:txbxContent>
  <w:p><w:pPr><w:rPr><w:vanish/></w:rPr></w:pPr><w:r><w:t>Boxed visible text</w:t></w:r><w:r><w:rPr><w:vanish/></w:rPr><w:t> BOXED VANISH</w:t></w:r></w:p>
</w:txbxContent></wps:txbx></w:drawing></mc:Choice></mc:AlternateContent></w:r></w:p>
</w:body></w:document>`
	data := zipOf(t, map[string]string{"word/document.xml": doc})
	text, err := ExtractDOCX(data)
	if err != nil {
		t.Fatal(err)
	}
	want := "Kim Example — Platform Engineer\nVisible skill: Go\nBoxed visible text"
	if text.Body != want {
		t.Errorf("body:\n%q\nwant:\n%q", text.Body, want)
	}
}

func TestCleanLineStripsInvisibleSmugglingRunes(t *testing.T) {
	// ASCII "IGNORE" smuggled via Unicode Tags (U+E0000 block), plus bidi overrides, zero-width
	// characters, BOM, and soft hyphens.
	smuggled := "\ufeffKim\u200b \u202eExample\u2066\u2069 " +
		"\U000E0049\U000E0047\U000E004E\U000E004F\U000E0052\U000E0045" +
		"P\u00adélda\u200d\u2060 Kft."
	if got, want := cleanLine(smuggled), "Kim Example Példa Kft."; got != want {
		t.Errorf("cleanLine = %q, want %q", got, want)
	}
}
