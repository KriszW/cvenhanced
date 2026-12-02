package apierrors

import (
	"bytes"
	"encoding/json"
)

//go:generate go run ./gencatalogue ../../../../api/error-catalogue.json

type catalogueFile struct {
	Comment string      `json:"$comment"`
	Ranges  []rangeJSON `json:"ranges"`
	Errors  []entryJSON `json:"errors"`
}

type rangeJSON struct {
	From int    `json:"from"`
	To   int    `json:"to"`
	Area string `json:"area"`
	Note string `json:"note"`
}

type entryJSON struct {
	StatusCode int    `json:"status_code"`
	StatusName string `json:"status_name"`
	HTTPStatus int    `json:"http_status"`
	Area       string `json:"area"`
	Message    string `json:"message"`
}

// JSON is the catalogue as service/api/error-catalogue.json holds it.
func JSON() ([]byte, error) {
	file := catalogueFile{
		Comment: "Generated from service/backend/internal/platform/apierrors by `go generate ./...`; do not edit.",
		Ranges:  make([]rangeJSON, 0, len(Ranges)),
	}
	for _, r := range Ranges {
		file.Ranges = append(file.Ranges, rangeJSON(r))
	}
	for _, e := range All() {
		area := ""
		if r, ok := RangeOf(e.Code); ok {
			area = r.Area
		}
		file.Errors = append(file.Errors, entryJSON{
			StatusCode: e.Code, StatusName: e.Name, HTTPStatus: e.HTTP, Area: area, Message: e.Message,
		})
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(file); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
