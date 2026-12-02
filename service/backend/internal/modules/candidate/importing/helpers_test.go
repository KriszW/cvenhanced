package importing

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/config"
	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
	"github.com/google/uuid"
)

// newID gives fresh ids in tests.
func newID() uuid.UUID { return uuid.Must(uuid.NewV7()) }

// samplePDF builds a small PDF with one page of Helvetica text lines (WinAnsi, so "\351" is é) and
// a link annotation per address: a fictional CV made in the test.
func samplePDF(t *testing.T, lines []string, links ...string) []byte {
	t.Helper()
	var content strings.Builder
	content.WriteString("BT /F1 11 Tf 72 790 Td 14 TL\n")
	for _, l := range lines {
		r := strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`)
		content.WriteString("(" + r.Replace(l) + ") Tj T*\n")
	}
	content.WriteString("ET\n")
	return buildPDF(content.String(), links, true)
}

// buildPDF writes a one-page PDF with the content stream and link annotations; withFont false
// leaves the page without fonts (a page of graphics only).
func buildPDF(content string, links []string, withFont bool) []byte {
	fontObj := "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"
	if !withFont {
		fontObj = ""
	}
	return buildPDFCustom(content, links, fontObj)
}

func buildPDFWithFont(content, fontObj string) []byte {
	return buildPDFCustom(content, nil, fontObj)
}

func buildPDFCustom(content string, links []string, fontObj string) []byte {
	var objects []string
	annots := ""
	if len(links) > 0 {
		var refs []string
		for i := range links {
			refs = append(refs, fmt.Sprintf("%d 0 R", 6+i))
		}
		annots = " /Annots [" + strings.Join(refs, " ") + "]"
	}
	resources := "<< >>"
	if fontObj != "" {
		resources = "<< /Font << /F1 4 0 R >> >>"
	} else {
		fontObj = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"
	}
	objects = append(objects,
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources "+resources+" /Contents 5 0 R"+annots+" >>",
		fontObj,
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content),
	)
	for i, l := range links {
		objects = append(objects, fmt.Sprintf("<< /Type /Annot /Subtype /Link /Rect [72 %d 300 %d] /A << /Type /Action /S /URI /URI (%s) >> >>",
			700-i*20, 712-i*20, l))
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return b.Bytes()
}

// sampleDOCX is the committed fictional sample CV written by the CV renderer.
func sampleDOCX(t *testing.T) []byte {
	t.Helper()
	r, err := cvdoc.NewRenderer(cvdoc.Settings{Config: config.Render{GotenbergURL: "http://127.0.0.1:1", Timeout: time.Second}})
	if err != nil {
		t.Fatal(err)
	}
	file, err := r.DOCX(context.Background(), cvdoc.Sample(), cvdoc.RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return file.Data
}

// zipOf builds a ZIP package of the given parts.
func zipOf(t *testing.T, parts map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range parts {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

const wordNS = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" ` +
	`xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006" ` +
	`xmlns:wps="http://schemas.microsoft.com/office/word/2010/wordprocessingShape"`

// rawFromDocument turns a document into the AI answer that would copy it exactly.
func rawFromDocument(d cvdoc.Document) rawDraft {
	raw := rawDraft{Language: d.Layout.Language}
	b := d.Basics
	raw.Basics = rawBasics{Name: b.Name, Headline: b.Headline, Email: b.Email, Phone: b.Phone, Website: b.Website, Summary: b.Summary,
		Location: rawLocation{Address: b.Location.Address, PostalCode: b.Location.PostalCode, City: b.Location.City,
			Region: b.Location.Region, CountryCode: b.Location.CountryCode}}
	for _, p := range b.Profiles {
		raw.Basics.Profiles = append(raw.Basics.Profiles, rawProfile{Network: p.Network, Username: p.Username, URL: p.URL})
	}
	for _, w := range d.Work {
		raw.Work = append(raw.Work, rawWork{Company: w.Company, Position: w.Position, Location: w.Location, EmploymentType: w.EmploymentType,
			StartDate: w.StartDate, EndDate: w.EndDate, Summary: w.Summary, Highlights: w.Highlights, URL: w.URL})
	}
	for _, e := range d.Education {
		raw.Education = append(raw.Education, rawEducation{Institution: e.Institution, Area: e.Area, StudyType: e.StudyType,
			StartDate: e.StartDate, EndDate: e.EndDate, Score: e.Score, Courses: e.Courses, Highlights: e.Highlights})
	}
	for _, s := range d.Skills {
		raw.Skills = append(raw.Skills, rawSkill{Name: s.Name, Level: s.Level, Category: s.Category, Keywords: s.Keywords})
	}
	for _, p := range d.Projects {
		raw.Projects = append(raw.Projects, rawProject{Name: p.Name, Description: p.Description, Highlights: p.Highlights,
			Keywords: p.Keywords, URL: p.URL, StartDate: p.StartDate, EndDate: p.EndDate})
	}
	for _, c := range d.Certifications {
		raw.Certifications = append(raw.Certifications, rawCertification{Name: c.Name, Issuer: c.Issuer, Date: c.Date, URL: c.URL})
	}
	for _, l := range d.Languages {
		raw.Languages = append(raw.Languages, rawLanguage{Language: l.Language, Fluency: string(l.Fluency)})
	}
	for _, a := range d.Awards {
		raw.Awards = append(raw.Awards, rawAward{Title: a.Title, Awarder: a.Awarder, Date: a.Date, Summary: a.Summary})
	}
	for _, p := range d.Publications {
		raw.Publications = append(raw.Publications, rawPublication{Name: p.Name, Publisher: p.Publisher, ReleaseDate: p.ReleaseDate,
			URL: p.URL, Summary: p.Summary})
	}
	for _, v := range d.Volunteer {
		raw.Volunteer = append(raw.Volunteer, rawVolunteer{Organization: v.Organization, Position: v.Position, StartDate: v.StartDate,
			EndDate: v.EndDate, Summary: v.Summary, Highlights: v.Highlights})
	}
	for _, in := range d.Interests {
		raw.Interests = append(raw.Interests, rawInterest{Name: in.Name, Keywords: in.Keywords})
	}
	return raw
}
