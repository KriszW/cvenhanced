// Package migrations holds the tailoring module's SQL migrations (schema `tailoring`, version table
// goose_tailoring), applied on startup by the owner role. Expand-only: see the README.
package migrations

import "embed"

// FS holds the migration files.
//
//go:embed *.sql
var FS embed.FS
