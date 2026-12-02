// Package apispec embeds the API contract (a copy of service/api/openapi.yaml, refreshed by
// `go generate ./...`; a test fails when the two differ), validates /api requests against it with
// kin-openapi, and tells the route guard what each operation requires (x-permission).
package apispec

import (
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
)

//go:generate go run ./copyspec ../../../../api/openapi.yaml openapi.yaml

//go:embed openapi.yaml
var specYAML []byte

// PathPrefix is where the contract applies; everything else (/healthz, /readyz, /metrics) is
// outside it.
const PathPrefix = "/api/"

// PermissionExtension is the operation field that states what the operation requires.
const PermissionExtension = "x-permission"

// Bytes returns the embedded contract.
func Bytes() []byte { return specYAML }

// Operation is one operation of the contract.
type Operation struct {
	Method     string
	Path       string
	ID         string
	Tag        string
	Permission string
	Operation  *openapi3.Operation
}

var (
	loadOnce sync.Once
	doc      *openapi3.T
	ops      []Operation
	loadErr  error
)

func init() {
	// Ids are UUIDv7 strings; kin-openapi checks the uuid format only when it is defined.
	openapi3.DefineStringFormatValidator("uuid", openapi3.NewRegexpFormatValidator(openapi3.FormatOfStringForUUIDOfRFC9562))
}

// Load parses and checks the embedded contract once.
func Load() (*openapi3.T, error) {
	loadOnce.Do(func() {
		loader := openapi3.NewLoader()
		d, err := loader.LoadFromData(specYAML)
		if err != nil {
			loadErr = fmt.Errorf("parse the API contract: %w", err)
			return
		}
		if err := d.Validate(context.Background()); err != nil {
			loadErr = fmt.Errorf("the API contract is not valid: %w", err)
			return
		}
		doc = d
		ops = collect(d)
	})
	return doc, loadErr
}

// Operations returns every operation of the contract, ordered by path and method.
func Operations() ([]Operation, error) {
	if _, err := Load(); err != nil {
		return nil, err
	}
	return append([]Operation(nil), ops...), nil
}

// Find returns the operation for a method and a path template ("/api/v1/tokens/{id}", which is
// also chi's route pattern).
func Find(method, path string) (Operation, bool) {
	if _, err := Load(); err != nil {
		return Operation{}, false
	}
	for _, op := range ops {
		if op.Method == method && op.Path == path {
			return op, true
		}
	}
	return Operation{}, false
}

func collect(d *openapi3.T) []Operation {
	var out []Operation
	for path, item := range d.Paths.Map() {
		for method, op := range item.Operations() {
			o := Operation{Method: strings.ToUpper(method), Path: path, ID: op.OperationID, Operation: op}
			if len(op.Tags) > 0 {
				o.Tag = op.Tags[0]
			}
			if v, ok := op.Extensions[PermissionExtension].(string); ok {
				o.Permission = v
			}
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return methodOrder(out[i].Method) < methodOrder(out[j].Method)
	})
	return out
}

func methodOrder(m string) int {
	for i, x := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		if m == x {
			return i
		}
	}
	return 99
}
