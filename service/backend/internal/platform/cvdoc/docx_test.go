package cvdoc

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type docxPackage map[string][]byte

func openDOCX(t *testing.T, data []byte) docxPackage {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	pkg := docxPackage{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		pkg[f.Name] = b
	}
	return pkg
}

// wellFormed parses an XML part completely.
func wellFormed(t *testing.T, name string, data []byte) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		_, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatalf("%s is not well-formed XML: %v", name, err)
		}
	}
}

type relationships struct {
	Items []struct {
		ID         string `xml:"Id,attr"`
		Type       string `xml:"Type,attr"`
		Target     string `xml:"Target,attr"`
		TargetMode string `xml:"TargetMode,attr"`
	} `xml:"Relationship"`
}

type contentTypes struct {
	Defaults []struct {
		Extension string `xml:"Extension,attr"`
	} `xml:"Default"`
	Overrides []struct {
		PartName string `xml:"PartName,attr"`
	} `xml:"Override"`
}

// checkPackage checks what Word and LibreOffice need to open the file: every part well-formed and
// typed, every internal relationship pointing at a part, every r:id of the document defined.
func checkPackage(t *testing.T, pkg docxPackage) {
	t.Helper()
	for _, required := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml", "word/_rels/document.xml.rels",
		"word/styles.xml", "word/numbering.xml", "word/settings.xml", "docProps/core.xml", "docProps/app.xml"} {
		if _, ok := pkg[required]; !ok {
			t.Fatalf("part %s is missing", required)
		}
	}
	var types contentTypes
	if err := xml.Unmarshal(pkg["[Content_Types].xml"], &types); err != nil {
		t.Fatal(err)
	}
	for name, data := range pkg {
		ext := path.Ext(name)
		if ext == ".xml" || ext == ".rels" {
			wellFormed(t, name, data)
		}
		typed := slices.ContainsFunc(types.Overrides, func(o struct {
			PartName string `xml:"PartName,attr"`
		}) bool {
			return o.PartName == "/"+name
		}) || slices.ContainsFunc(types.Defaults, func(d struct {
			Extension string `xml:"Extension,attr"`
		}) bool {
			return "."+d.Extension == ext
		})
		if !typed {
			t.Errorf("part %s has no content type", name)
		}
	}
	for relsName, base := range map[string]string{"_rels/.rels": "", "word/_rels/document.xml.rels": "word/"} {
		var rels relationships
		if err := xml.Unmarshal(pkg[relsName], &rels); err != nil {
			t.Fatal(err)
		}
		for _, r := range rels.Items {
			if r.TargetMode == "External" {
				if !strings.HasPrefix(r.Target, "http") && !strings.HasPrefix(r.Target, "mailto:") {
					t.Errorf("external target %q", r.Target)
				}
				continue
			}
			if _, ok := pkg[base+r.Target]; !ok {
				t.Errorf("%s: %s points at a missing part %s", relsName, r.ID, base+r.Target)
			}
		}
	}
	var rels relationships
	_ = xml.Unmarshal(pkg["word/_rels/document.xml.rels"], &rels)
	for _, m := range regexp.MustCompile(`r:(?:id|embed)="([^"]+)"`).FindAllStringSubmatch(string(pkg["word/document.xml"]), -1) {
		if !slices.ContainsFunc(rels.Items, func(r struct {
			ID         string `xml:"Id,attr"`
			Type       string `xml:"Type,attr"`
			Target     string `xml:"Target,attr"`
			TargetMode string `xml:"TargetMode,attr"`
		}) bool {
			return r.ID == m[1]
		}) {
			t.Errorf("document.xml uses an undefined relationship %s", m[1])
		}
	}
}

// paragraphs returns (style, text) of every paragraph of document.xml.
func paragraphs(t *testing.T, doc []byte) [][2]string {
	t.Helper()
	var out [][2]string
	dec := xml.NewDecoder(bytes.NewReader(doc))
	var style string
	var text strings.Builder
	inPara, inRun := false, false
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "p":
				inPara, style = true, ""
				text.Reset()
			case "pStyle":
				for _, a := range el.Attr {
					if a.Name.Local == "val" {
						style = a.Value
					}
				}
			case "r":
				inRun = true
			case "tab":
				if inPara && inRun {
					text.WriteString("\t")
				}
			}
		case xml.CharData:
			if inPara {
				text.Write(el)
			}
		case xml.EndElement:
			if el.Name.Local == "r" {
				inRun = false
			}
			if el.Name.Local == "p" {
				out = append(out, [2]string{style, text.String()})
				inPara = false
			}
		}
	}
}

func TestDOCXStructure(t *testing.T) {
	for _, tpl := range Templates {
		for _, lang := range []string{"en", "hu"} {
			d := Sample()
			d.Layout.Language = lang
			data, used, err := WriteDOCX(d, RenderOptions{Template: tpl})
			if err != nil {
				t.Fatal(err)
			}
			if used != tpl {
				t.Errorf("template %s", used)
			}
			pkg := openDOCX(t, data)
			checkPackage(t, pkg)

			paras := paragraphs(t, pkg["word/document.xml"])
			if paras[0] != [2]string{"Title", "Jordan Sample"} || paras[1] != [2]string{"Subtitle", "Senior Backend Engineer"} {
				t.Errorf("%s %s: header %v", tpl, lang, paras[:2])
			}
			// The section headings are Heading 1 paragraphs in the layout's order, as in the HTML.
			v := buildView(d, RenderOptions{Template: tpl})
			var headings []string
			for _, p := range paras {
				if p[0] == "Heading1" {
					headings = append(headings, p[1])
				}
			}
			var want []string
			for _, s := range v.Sections {
				want = append(want, s.Heading)
			}
			if !slices.Equal(headings, want) {
				t.Errorf("%s %s: headings %v, want %v", tpl, lang, headings, want)
			}
			if lang == "hu" && !slices.Contains(headings, "Szakmai tapasztalat") {
				t.Errorf("hu headings %v", headings)
			}
			// Highlights are real bullet list paragraphs.
			bullets := 0
			for _, p := range paras {
				if p[0] == "ListBullet" {
					bullets++
				}
			}
			if bullets < 8 || !strings.Contains(string(pkg["word/document.xml"]), `<w:numId w:val="1"/>`) {
				t.Errorf("%s: %d bullets", tpl, bullets)
			}
			styles := string(pkg["word/styles.xml"])
			if !strings.Contains(styles, `w:styleId="Heading1"`) || !strings.Contains(styles, strings.TrimPrefix(PaletteFor(AccentTeal).Accent, "#")) {
				t.Errorf("%s: heading style or accent missing", tpl)
			}
			if !strings.Contains(string(pkg["word/document.xml"]), `<w:pgSz w:w="11906" w:h="16838"/>`) {
				t.Errorf("%s: not A4", tpl)
			}
		}
	}
}

func TestDOCXDatesAndText(t *testing.T) {
	d := Sample()
	d.Layout.Language = "hu"
	d.Work[0].Highlights[0] = "Kódolt <b> & \"idézet\"\x01"
	data, _, err := WriteDOCX(d, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pkg := openDOCX(t, data)
	checkPackage(t, pkg)
	doc := string(pkg["word/document.xml"])
	if !strings.Contains(doc, "2021. márc. – jelenleg") {
		t.Error("dates are not in the CV's language")
	}
	paras := paragraphs(t, pkg["word/document.xml"])
	if !slices.Contains(paras, [2]string{"ListBullet", "Kódolt <b> & \"idézet\""}) {
		t.Error("text is not kept exactly (control characters dropped)")
	}
	if !slices.Contains(paras, [2]string{"Heading2", "Senior Backend Engineer, Example Payments Ltd.\t2021. márc. – jelenleg"}) {
		t.Errorf("entry heading: %v", paras[5:8])
	}
}

func TestDOCXPhotoAndLetter(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 50))
	img.Set(1, 1, color.RGBA{R: 1, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	id := uuid.Must(uuid.NewV7())
	d := Sample()
	d.Basics.PhotoID, d.Layout.PhotoVisible, d.Layout.PageSize = &id, true, PageLetter
	data, _, err := WriteDOCX(d, RenderOptions{Photo: &Photo{ContentType: "image/jpeg", Data: buf.Bytes()}})
	if err != nil {
		t.Fatal(err)
	}
	pkg := openDOCX(t, data)
	checkPackage(t, pkg)
	if !bytes.Equal(pkg["word/media/photo.jpeg"], buf.Bytes()) {
		t.Error("the photo is not in the package")
	}
	doc := string(pkg["word/document.xml"])
	// 28 mm wide, 35 mm high (40×50 pixels).
	if !strings.Contains(doc, `<wp:extent cx="1008000" cy="1260000"/>`) || !strings.Contains(doc, `descr="Photo of Jordan Sample"`) {
		t.Error("the photo's size or description is wrong")
	}
	if !strings.Contains(doc, `<w:pgSz w:w="12240" w:h="15840"/>`) {
		t.Error("not Letter")
	}
	// The same document gives the same bytes.
	again, _, _ := WriteDOCX(d, RenderOptions{Photo: &Photo{ContentType: "image/jpeg", Data: buf.Bytes()}})
	if !bytes.Equal(data, again) {
		t.Error("the DOCX is not deterministic")
	}
}
