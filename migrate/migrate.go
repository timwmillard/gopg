// Package migrate applies tern migrations embedded in the binary.
//
// Files are named NNNN_name.sql, numbered from 1 with no gaps. Each runs in
// a transaction with the update of tern's version table, and tern holds an
// advisory lock throughout, so several instances can start at once. The
// files work unchanged with the tern command, e.g. tern new or tern status.
//
// tern refuses to run if the database is at a later version than the files
// it's given. So after rolling back to a build without the latest
// migration, Apply fails until the database is migrated down.
package migrate

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	ternmigrate "github.com/jackc/tern/v2/migrate"
)

// VersionTable is the tern command's default, so both agree on the version.
const VersionTable = "public.schema_version"

// Apply migrates the database up to the latest migration in fsys.
func Apply(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) error {
	return ApplyTable(ctx, pool, fsys, VersionTable)
}

// ApplyTable is Apply, recording the version in versionTable instead of
// VersionTable. It's for a library that ships its own tables, such as
// stripehook: with a version table of its own, its migrations are numbered
// independently of the app's, as River's are in river_migration.
func ApplyTable(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, versionTable string) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	defer conn.Release()

	m, err := ternmigrate.NewMigrator(ctx, conn.Conn(), versionTable)
	if err != nil {
		return fmt.Errorf("migrate: create migrator: %w", err)
	}
	if err := m.LoadMigrations(fsys); err != nil {
		return fmt.Errorf("migrate: load migrations: %w", err)
	}
	m.OnStart = func(seq int32, name, direction, _ string) {
		slog.InfoContext(ctx, "Migrating", "name", name, "direction", direction)
	}
	if err := m.Migrate(ctx); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}
