// Package migrations embeds the SQL migration files into the binary.
package migrations

import "embed"

// FS holds the numbered *.sql migrations, applied in lexical order.
//
//go:embed *.sql
var FS embed.FS
