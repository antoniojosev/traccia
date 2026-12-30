// Package migrations embeds the SQL schema so the binary can apply it at
// boot — see postgres.Migrate.
package migrations

import "embed"

//go:embed *.sql
var Files embed.FS
