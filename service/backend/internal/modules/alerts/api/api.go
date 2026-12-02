// Package api holds the server types generated from the `alerts` tag of the API contract. Never
// edit api.gen.go; change service/api/openapi.yaml and run go generate ./...
package api

//go:generate go tool oapi-codegen -config oapi-codegen.yaml ../../../../../api/openapi.yaml
