// Package migrations embeds the PostgreSQL schema changes, applied in file name order.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
