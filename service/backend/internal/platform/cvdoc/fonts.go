package cvdoc

import (
	"embed"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
)

// The fonts of the rendered CV: open-licence families (SIL OFL 1.1, the licence next to each
// family's files), Latin and Latin Extended subsets (English, Hungarian, German and most European
// languages; other scripts fall back to the reader's fonts). They are embedded in the HTML as
// data: URIs, because the web preview (a sandboxed srcdoc frame under the app's CSP) and the PDF
// renderer (Chromium limited to the request's own files) may load nothing else.
//
//go:embed fonts/*/*.woff2 fonts/*/OFL.txt
var fontFiles embed.FS

type fontFamily struct {
	Name string // CSS family name
	Dir  string // folder below fonts/
	// Fallback is the CSS generic family after it.
	Fallback string
}

var (
	familySans  = fontFamily{Name: "Source Sans 3", Dir: "source-sans-3", Fallback: "sans-serif"}
	familySerif = fontFamily{Name: "Source Serif 4", Dir: "source-serif-4", Fallback: "serif"}
)

// templateFonts says which family each template sets its text in.
var templateFonts = map[TemplateID]fontFamily{
	TemplateATSClassic:      familySerif,
	TemplateModernTwoColumn: familySans,
	TemplateCompact:         familySans,
}

// The subsets and their Unicode ranges (as the font files were cut).
var fontSubsets = []struct{ name, unicodeRange string }{
	{"latin", "U+0000-00FF,U+0131,U+0152-0153,U+02BB-02BC,U+02C6,U+02DA,U+02DC,U+0304,U+0308,U+0329,U+2000-206F,U+20AC,U+2122,U+2191,U+2193,U+2212,U+2215,U+FEFF,U+FFFD"},
	{"latin-ext", "U+0100-02BA,U+02BD-02C5,U+02C7-02CC,U+02CE-02D7,U+02DD-02FF,U+0304,U+0308,U+0329,U+1D00-1DBF,U+1E00-1E9F,U+1EF2-1EFF,U+2020,U+20A0-20AB,U+20AD-20C4,U+2113,U+2C60-2C7F,U+A720-A7FF"},
}

// The styles each family carries.
var fontStyles = []struct {
	file   string
	weight int
	style  string
}{
	{"400-normal", 400, "normal"},
	{"400-italic", 400, "italic"},
	{"600-normal", 600, "normal"},
	{"700-normal", 700, "normal"},
}

var (
	fontCSSOnce  sync.Once
	fontCSSCache map[string]string
)

// fontFaceCSS returns the @font-face rules of a family with its files inlined.
func fontFaceCSS(f fontFamily) string {
	fontCSSOnce.Do(func() {
		fontCSSCache = map[string]string{}
		for _, fam := range []fontFamily{familySans, familySerif} {
			var b strings.Builder
			for _, sub := range fontSubsets {
				for _, st := range fontStyles {
					data, err := fontFiles.ReadFile(fmt.Sprintf("fonts/%s/%s-%s.woff2", fam.Dir, sub.name, st.file))
					if err != nil {
						panic(fmt.Sprintf("cvdoc: font file missing: %v", err)) // embedded: caught by the tests
					}
					fmt.Fprintf(&b, "@font-face{font-family:'%s';font-style:%s;font-weight:%d;font-display:block;"+
						"src:url(data:font/woff2;base64,%s) format('woff2');unicode-range:%s}\n",
						fam.Name, st.style, st.weight, base64.StdEncoding.EncodeToString(data), sub.unicodeRange)
				}
			}
			fontCSSCache[fam.Dir] = b.String()
		}
	})
	return fontCSSCache[f.Dir]
}

// fontStack is the CSS font-family value of a family.
func fontStack(f fontFamily) string { return fmt.Sprintf("'%s', %s", f.Name, f.Fallback) }
