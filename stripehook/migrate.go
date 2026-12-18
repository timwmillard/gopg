package stripehook

import (
	"context"
	"embed"
	"io/fs"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/timwmillard/gopg/migrate"
)

// MigrationsTable is the tern version table for stripehook's migrations,
// apart from the app's schema_version.
const MigrationsTable = "public.stripe_migrations"

//go:embed migrations/*.sql
var migrationsDir embed.FS

// Migrations holds stripehook's tern migrations, NNNN_name.sql as for
// package migrate.
var Migrations, _ = fs.Sub(migrationsDir, "migrations")

// Migrate creates or updates the stripe.event and stripe.object tables,
// recording the version in MigrationsTable. Call it at startup, after
// server.OpenDB and before New's Hook receives anything, as server.New does
// for River's tables.
func Migrate(ctx context.Context, db *pgxpool.Pool) error {
	return migrate.ApplyTable(ctx, db, Migrations, MigrationsTable)
}

// Schema is the up half of every migration, in order: the tables as
// Migrate leaves them. It's for sqlc, which can't read migrations from the
// module cache: write it to a file only sqlc reads, e.g. with
//
//	//go:generate go run github.com/timwmillard/gopg/stripehook/cmd/stripeschema sqlc/stripehook.sql
//
// and list that file under schema in sqlc.yaml. Don't execute it: Migrate
// does that, and keeps track.
var Schema = schema()

// downMarker separates a tern migration's up and down SQL.
const downMarker = "---- create above / drop below ----"

func schema() string {
	// Glob sorts by name, which is version order for NNNN_ names.
	names, err := fs.Glob(Migrations, "*.sql")
	if err != nil {
		panic(err)
	}
	var b strings.Builder
	for _, name := range names {
		data, err := fs.ReadFile(Migrations, name)
		if err != nil {
			panic(err)
		}
		up, _, _ := strings.Cut(string(data), downMarker)
		b.WriteString("-- " + name + "\n")
		b.WriteString(strings.TrimRight(up, "\n") + "\n\n")
	}
	return b.String()
}
