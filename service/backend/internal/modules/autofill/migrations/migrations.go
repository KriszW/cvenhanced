// Package migrations holds the autofill module's SQL migrations (schema `autofill`, version table
// goose_autofill), applied on startup by the owner role. Expand-only: see the README.
package migrations

import "embed"

// FS holds the migration files.
//
//go:embed *.sql
var FS embed.FS
