package importing

import (
	"archive/zip"
	"bytes"

	"github.com/KriszW/cvenhanced/service/backend/internal/modules/candidate/domain"
)

// Detect reads a file's type from its content, never from its name: a PDF has the %PDF- header in
// its first kilobyte, a DOCX is a ZIP package with word/document.xml, a JSON document starts with an
// object. Anything else is ErrUnsupported (a DOCX without its main part, an image, an old .doc).
func Detect(data []byte) (domain.ImportFormat, error) {
	head := data[:min(len(data), 1024)]
	switch {
	case bytes.Contains(head, []byte("%PDF-")):
		return domain.FormatPDF, nil
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return "", ErrUnsupported
		}
		for _, f := range zr.File {
			if f.Name == docxMain {
				return domain.FormatDOCX, nil
			}
		}
		return "", ErrUnsupported
	}
	trimmed := bytes.TrimLeft(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), " \t\r\n")
	if bytes.HasPrefix(trimmed, []byte("{")) {
		return domain.FormatJSONResume, nil
	}
	return "", ErrUnsupported
}
