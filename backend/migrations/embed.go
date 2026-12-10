// Package migrations exposes the migration files embedded in the server.
package migrations

import "embed"

// Files holds the migration directory, which starts empty of SQL files.
//
//go:embed *
var Files embed.FS
