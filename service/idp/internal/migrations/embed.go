// Package migrations embeds the SQL migrations for the idp PostgreSQL schema.
package migrations

import "embed"

// FS holds SQL files executed in order under idp.goose_db_version.
//
//go:embed *.sql
var FS embed.FS
