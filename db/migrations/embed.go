// Package migrations embeds the single Goose SQL migration chain in this
// directory. The schema layout from spec §3.1 keeps the migration files in
// db/migrations; internal/platform/postgres/migrate runs them.
//
// go:embed patterns cannot address files outside the package directory, so the
// embedded filesystem is exposed here instead of duplicating the SQL under
// internal/. The runner passes this FS to goose, which means production builds
// carry the migration chain without reading from disk.
package migrations

import "embed"

// FS is the embedded migration chain rooted at db/migrations.
//
//go:embed *.sql
var FS embed.FS
