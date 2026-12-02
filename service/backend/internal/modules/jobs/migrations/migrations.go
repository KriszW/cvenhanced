// Package migrations holds the jobs module's SQL migrations (schema `jobs`, version table
// goose_jobs), applied on startup by the owner role. Expand-only: see the README.
package migrations

import "embed"

// FS holds the migration files.
//
//go:embed *.sql
var FS embed.FS
