// Package migrations embeds the SQL migrations so every binary carries its schema.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
