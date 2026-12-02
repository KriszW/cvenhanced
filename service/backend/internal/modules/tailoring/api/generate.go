// Package api holds the tailoring module's types and strict server interface, generated from the
// operations tagged `tailoring` in service/api/openapi.yaml. Never edit api.gen.go: change the spec
// and run `go generate ./...`. The CV document is the platform's own type (cvdoc.Document) through
// the spec's x-go-type.
package api

//go:generate go tool oapi-codegen -config oapi-codegen.yaml ../../../../../api/openapi.yaml
