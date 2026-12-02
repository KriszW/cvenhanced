// Package migrations holds the identity module's SQL migrations (schema `identity`, version table
// goose_identity), applied on startup by the owner role. Expand-only: see the README.
package migrations

import "embed"

// FS holds the migration files.
//
//go:embed *.sql
var FS embed.FS
