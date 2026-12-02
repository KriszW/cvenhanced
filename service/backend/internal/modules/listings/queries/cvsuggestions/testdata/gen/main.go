// Command gen writes the CV import's test fixtures (D-27: made-up CVs only; the people, the
// employers and the addresses are fictional) into testdata/, and a copy of the PDF CV for the
// browser tests. Run by `go generate ./...` in the slice's folder (cvsuggestions.go); the output is
// deterministic, so the generated-code check fails when a fixture was changed by hand.
//
//	cv.pdf            two pages, English (the browser tests upload this one too)
//	cv.docx           Hungarian
//	cv.txt            German, UTF-8 with a byte order mark
//	image-only.pdf    a page with only a picture, like a scan: no text
//	broken.pdf        a PDF header followed by garbage
//	bomb.docx         word/document.xml inflates to 64 MB from a few kilobytes
//	many-entries.docx a DOCX with 1,200 extra zip entries
//	picture.png       a tiny PNG: not a CV type
package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The copy for the browser tests (service/frontend/e2e/tests/fixtures), relative to the slice.
const e2eCopy = "../../../../../../frontend/e2e/tests/fixtures/cv.pdf"

func main() {
	pdf := cvPDF()
	files := map[string][]byte{
		"testdata/cv.pdf":            pdf,
		"testdata/cv.docx":           cvDOCX(),
		"testdata/cv.txt":            []byte(germanCV),
		"testdata/image-only.pdf":    imageOnlyPDF(),
		"testdata/broken.pdf":        []byte("%PDF-1.7\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R\n\x00\x13\x37 this is not a PDF any more\n"),
		"testdata/bomb.docx":         bombDOCX(),
		"testdata/many-entries.docx": manyEntriesDOCX(),
		"testdata/picture.png":       png,
		e2eCopy:                      pdf,
	}
	for name, data := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(name, data, 0o644); err != nil { //nolint:gosec // test fixtures, readable by all
			log.Fatal(err)
		}
	}
}

// ---- PDF -----------------------------------------------------------------------------------

var englishPages = [][]string{{
	"Mira Tollanek",
	"Senior Backend Engineer",
	"mira.tollanek@example.com - Budapest, Hungary",
	"",
	"Summary",
	"Backend engineer with eight years of experience building Go services on Kubernetes.",
	"",
	"Experience",
	"Senior Backend Engineer - Bluefinch Logistics Kft. (2021 - today)",
	"Go microservices with PostgreSQL and Kafka, gRPC APIs, deployed with Docker and Kubernetes.",
	"Backend Engineer - Quarrystone Analytics GmbH (2018 - 2021)",
	"Go and Python services on AWS, infrastructure with Terraform, PostgreSQL and Redis.",
}, {
	"Software Engineer - Harrowgate Labs (2016 - 2018)",
	"Java and Spring Boot backends, a React and TypeScript admin front end.",
	"",
	"Skills",
	"Go, PostgreSQL, Kubernetes, Docker, Kafka, gRPC, Terraform, AWS, Python, Redis, React, TypeScript",
	"",
	"Languages",
	"English (fluent), Hungarian (native)",
}}

// cvPDF is a two-page text PDF in the standard Helvetica font.
func cvPDF() []byte {
	// 1 catalog, 2 pages, 3 font, then a page and its content stream per page.
	next := 4
	var kids, pageObjs []string
	for _, lines := range englishPages {
		var content strings.Builder
		content.WriteString("BT\n/F1 11 Tf\n14 TL\n50 790 Td\n")
		for _, line := range lines {
			fmt.Fprintf(&content, "(%s) Tj T*\n", pdfEscape(line))
		}
		content.WriteString("ET\n")
		kids = append(kids, fmt.Sprintf("%d 0 R", next))
		pageObjs = append(pageObjs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", next+1),
			stream("", content.String()))
		next += 2
	}
	return writePDF(append([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
	}, pageObjs...))
}

// imageOnlyPDF is one page that draws a 2x2 grey picture and has no text at all.
func imageOnlyPDF() []byte {
	return writePDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /XObject << /Im1 4 0 R >> >> /Contents 5 0 R >>",
		stream("/Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceGray /BitsPerComponent 8", "\x20\x80\x80\x20"),
		stream("", "q 400 0 0 500 100 200 cm /Im1 Do Q\n"),
	})
}

func stream(dict, data string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data)
}

func pdfEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(s)
}

// writePDF numbers objs from 1 and writes them with a correct cross-reference table.
func writePDF(objs []string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

// ---- DOCX ----------------------------------------------------------------------------------

var hungarianCV = []string{
	"Kardos Ilona Bianka",
	"Szoftverfejlesztő",
	"ilona.kardos@example.com, Győr",
	"Tapasztalat",
	"", // the paragraph in runs, below
	"2017-2020: Backend fejlesztőként dolgoztam a Tölgyes Szoftverház Kft.-nél: Go, Redis, RabbitMQ.",
	"2015-2017: Rendszermérnök, Bükkös Hálózat Bt.: Linux szerverek, Ansible, Bash.",
	"Készségek",
	"Go, PostgreSQL, Docker, Linux, Redis, Ansible",
}

// A paragraph split into runs, with a tab and a line break, as word processors write them.
const runsParagraph = `<w:p><w:r><w:t xml:space="preserve">2020 óta: Senior </w:t></w:r><w:r><w:rPr><w:b/></w:rPr>` +
	`<w:t>backend fejlesztő</w:t></w:r><w:r><w:tab/><w:t xml:space="preserve">Fenyvesi Adatműhely Zrt.</w:t></w:r>` +
	`<w:r><w:br/><w:t>Go és PostgreSQL alapú szolgáltatások, Docker, Linux.</w:t></w:r></w:p>`

const docxNS = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`

func cvDOCX() []byte {
	var body strings.Builder
	for _, line := range hungarianCV {
		if line == "" {
			body.WriteString(runsParagraph)
			continue
		}
		fmt.Fprintf(&body, `<w:p><w:r><w:t>%s</w:t></w:r></w:p>`, xmlEscape(line))
	}
	return zipFiles(docxParts(documentXML(body.String())), nil)
}

func documentXML(body string) string {
	return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<w:document ` + docxNS + `><w:body>` + body + `</w:body></w:document>`
}

func docxParts(document string) [][2]string {
	return [][2]string{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
			`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", document},
	}
}

// bombDOCX inflates to 64 MB: far over the reader's cap for word/document.xml.
func bombDOCX() []byte {
	return zipFiles(docxParts(""), func(w *zip.Writer) {
		f, err := w.CreateHeader(header("word/document.xml"))
		if err != nil {
			log.Fatal(err)
		}
		_, _ = io.WriteString(f, `<?xml version="1.0" encoding="UTF-8"?><w:document `+docxNS+`><w:body><w:p><w:r><w:t>`)
		chunk := strings.Repeat("A", 1<<20)
		for range 64 {
			_, _ = io.WriteString(f, chunk)
		}
		_, _ = io.WriteString(f, `</w:t></w:r></w:p></w:body></w:document>`)
	})
}

// manyEntriesDOCX is a readable DOCX with 1,200 extra entries: over the reader's entry cap.
func manyEntriesDOCX() []byte {
	doc := documentXML(`<w:p><w:r><w:t>Backend Engineer</w:t></w:r></w:p>`)
	return zipFiles(docxParts(doc), func(w *zip.Writer) {
		for i := range 1200 {
			if _, err := w.CreateHeader(header(fmt.Sprintf("x/%04d", i))); err != nil {
				log.Fatal(err)
			}
		}
	})
}

func zipFiles(parts [][2]string, more func(*zip.Writer)) []byte {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, p := range parts {
		if p[1] == "" {
			continue
		}
		f, err := w.CreateHeader(header(p[0]))
		if err != nil {
			log.Fatal(err)
		}
		_, _ = io.WriteString(f, p[1])
	}
	if more != nil {
		more(w)
	}
	if err := w.Close(); err != nil {
		log.Fatal(err)
	}
	return b.Bytes()
}

// header has a fixed time, so the output does not change from run to run.
func header(name string) *zip.FileHeader {
	return &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// ---- text and picture ----------------------------------------------------------------------

const germanCV = "\ufeffJonas Feldbrügge\n" +
	"Softwareentwickler\n" +
	"jonas.feldbruegge@example.com · Wien\n\n" +
	"Berufserfahrung\n" +
	"Seit 2022: Senior Backend-Entwickler (m/w/d), Lindenhain Software GmbH – Java, Kotlin, Spring Boot, PostgreSQL.\n" +
	"2019–2022: Softwareentwickler, Ahornweg Digital AG – Java, Angular, MySQL.\n" +
	"2017–2019: Webentwickler, Kleinstadt Medien KG – PHP, JavaScript.\n\n" +
	"Kenntnisse\n" +
	"Java, Kotlin, Spring Boot, PostgreSQL, Docker, Angular\n"

// png is a valid 1x1 PNG.
var png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89" +
	"\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")
