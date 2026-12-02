// Package api holds the system endpoints' types and strict server interface, generated from the
// operations tagged `system` in service/api/openapi.yaml. Never edit api.gen.go: change the spec
// and run `go generate ./...`.
package api

//go:generate go tool oapi-codegen -config oapi-codegen.yaml ../../../../api/openapi.yaml
