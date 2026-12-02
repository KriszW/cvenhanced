package domain

import (
	"strings"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/cvdoc"
)

// ExportFilename is the download name of a tailored CV or its cover letter:
// "<name> - <company> - <listing title>[ - <suffix>].<ext>", every part cleaned of characters
// file systems and headers refuse (cvdoc.CleanFilenamePart) and shortened; empty parts are left
// out, and with none at all it is "CV.<ext>".
func ExportFilename(name, company, title, suffix, ext string) string {
	var parts []string
	for _, p := range []struct {
		text string
		max  int
	}{{name, 60}, {company, 60}, {title, 80}, {suffix, 40}} {
		if clean := cvdoc.CleanFilenamePart(p.text, p.max); clean != "" {
			parts = append(parts, clean)
		}
	}
	if len(parts) == 0 {
		return "CV." + ext
	}
	return strings.Join(parts, " - ") + "." + ext
}
