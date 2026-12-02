// Command copyspec copies the API contract into the apispec package so it can be embedded
// (go:embed cannot reach outside the Go module). Run through `go generate ./...`.
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: copyspec <from> <to>")
		os.Exit(2)
	}
	data, err := os.ReadFile(os.Args[1]) //nolint:gosec // the path comes from the go:generate line
	if err == nil {
		err = os.WriteFile(os.Args[2], data, 0o644) //nolint:gosec // a committed, non-secret file
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "copyspec:", err)
		os.Exit(1)
	}
}
