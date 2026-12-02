// Command gencatalogue writes the error catalogue to the JSON file named by its argument
// (service/api/error-catalogue.json). Run through `go generate ./...`.
package main

import (
	"fmt"
	"os"

	"github.com/KriszW/cvenhanced/service/backend/internal/platform/apierrors"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gencatalogue <output.json>")
		os.Exit(2)
	}
	data, err := apierrors.JSON()
	if err == nil {
		err = os.WriteFile(os.Args[1], data, 0o644) //nolint:gosec // a committed, non-secret file
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gencatalogue:", err)
		os.Exit(1)
	}
}
