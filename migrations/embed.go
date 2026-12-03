// Package migrations bundles the SQL files into the compiled binary.

package migrations

import "embed"

// FS holds every *.up.sql file in this folder, read at compile time.
//
//go:embed *.up.sql
var FS embed.FS
