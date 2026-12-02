// Package api holds the candidate module's types and strict server interface, generated from the
// operations tagged `candidate` in service/api/openapi.yaml. Never edit api.gen.go: change the spec
// and run `go generate ./...`. The CV document and the application profile are the platform's own
// types (cvdoc.Document, contracts.ApplicationProfile) through the spec's x-go-type.
package api

//go:generate go tool oapi-codegen -config oapi-codegen.yaml ../../../../../api/openapi.yaml
