// Package migrations holds the candidate module's SQL migrations (schema `candidate`, version table
// goose_candidate), applied on startup by the owner role. Expand-only: see the README.
package migrations

import "embed"

// FS holds the migration files.
//
//go:embed *.sql
var FS embed.FS
