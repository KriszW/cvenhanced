package cvdoc

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

// The sample CV (D-24: fictional; every name, address and link is made up and every domain is
// example.com). The editor starts from it while the owner has saved nothing, and tests use it.
//
//go:embed sample.en.json
var sampleJSON []byte

// Sample returns a fresh copy of the sample CV, normalised and valid.
func Sample() Document {
	var d Document
	if err := json.Unmarshal(sampleJSON, &d); err != nil {
		panic(fmt.Sprintf("cvdoc: the embedded sample is broken: %v", err)) // caught by the tests
	}
	d.Normalise()
	return d
}
