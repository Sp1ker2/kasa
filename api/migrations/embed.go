// Package migrations carries the schema inside the binary.
package migrations

import "embed"

//go:embed *.sql
var Files embed.FS
