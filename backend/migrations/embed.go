package migrations

import "embed"

// FS embeds all Goose SQL migration files.
//
//go:embed *.sql
var FS embed.FS
