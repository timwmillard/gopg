package stripehook

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/timwmillard/gopg/dbtest"
	"github.com/timwmillard/gopg/migrate"
)

// columns describes the columns and indexes of db's stripe_ tables, except
// the migrations table, one string each.
func columns(t *testing.T, db *pgxpool.Pool) []string {
	t.Helper()
	versionTable := strings.TrimPrefix(MigrationsTable, "public.")
	rows, _ := db.Query(t.Context(), `
		select table_name || '.' || column_name || ' ' || data_type || ' ' || is_nullable || ' ' || coalesce(column_default, '')
		from information_schema.columns
		where table_schema = 'public' and table_name like 'stripe\_%' and table_name != $1
		union all
		select indexdef from pg_indexes
		where schemaname = 'public' and tablename like 'stripe\_%' and tablename != $1
		order by 1`, versionTable)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMigrate(t *testing.T) {
	ctx := t.Context()
	// The app's own 0001 doesn't stop stripehook's 0001 running, or the
	// reverse.
	db := dbtest.New(t, fstest.MapFS{"0001_app.sql": {Data: []byte(`create table app (id bigint primary key)`)}})

	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}

	var tables int
	if err := db.QueryRow(ctx, `select count(*) from pg_tables
		where schemaname = 'public' and tablename in ('stripe_event', 'stripe_object')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 2 {
		t.Fatalf("stripe tables = %d, want 2 (stripe_event, stripe_object)", tables)
	}

	var appVersion, stripeVersion int
	if err := db.QueryRow(ctx, `select version from `+migrate.VersionTable).Scan(&appVersion); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `select version from `+MigrationsTable).Scan(&stripeVersion); err != nil {
		t.Fatal(err)
	}
	if appVersion != 1 {
		t.Errorf("app version = %d, want 1", appVersion)
	}
	files, err := fs.Glob(Migrations, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	if stripeVersion != len(files) {
		t.Errorf("stripe version = %d, want %d", stripeVersion, len(files))
	}
}

// Schema, what sqlc sees, makes the same tables as Migrate.
func TestSchemaMatchesMigrate(t *testing.T) {
	migrated := dbtest.New(t, nil)
	if err := Migrate(t.Context(), migrated); err != nil {
		t.Fatal(err)
	}
	fromSchema := dbtest.New(t, nil)
	if _, err := fromSchema.Exec(t.Context(), Schema); err != nil {
		t.Fatal(err)
	}
	got, want := columns(t, fromSchema), columns(t, migrated)
	if len(want) == 0 {
		t.Fatal("no stripe_ columns after Migrate")
	}
	if !slices.Equal(got, want) {
		t.Errorf("Schema makes\n%s\nMigrate makes\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if strings.Contains(Schema, "drop table") {
		t.Error("Schema has a migration's down SQL")
	}
}
