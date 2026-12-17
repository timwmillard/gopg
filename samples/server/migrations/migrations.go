// Package migrations embeds the app's tern migrations into the binary.
package migrations

import "embed"

// FS holds the NNNN_name.sql migrations.
//
//go:embed *.sql
var FS embed.FS
