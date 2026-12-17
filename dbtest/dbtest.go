// Package dbtest gives each test a Postgres database of its own.
//
//	func TestMain(m *testing.M) { os.Exit(dbtest.Run(m)) }
//
//	func TestTasks(t *testing.T) {
//		t.Parallel()
//		pool := dbtest.New(t, migrations.FS)
//		...
//	}
//
// Run starts one disposable Postgres for the package's tests. Set
// TEST_DATABASE_URL to use a server that's already running instead; its
// user must be allowed to create databases.
package dbtest

import (
	"context"
	"crypto/rand"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"

	postgres "github.com/fergusstrange/embedded-postgres/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/timwmillard/gopg/devdb"
	"github.com/timwmillard/gopg/migrate"
)

// serverURL is set by Run.
var serverURL string

// Run starts Postgres, runs the tests, stops Postgres and returns the exit
// code for os.Exit.
func Run(m *testing.M) (code int) {
	if serverURL = os.Getenv("TEST_DATABASE_URL"); serverURL != "" {
		return m.Run()
	}

	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "dbtest:", err)
		return 1
	}
	// Losing the data in a crash doesn't matter, so don't wait for the disk.
	cfg, err := devdb.WithBinaries(postgres.DefaultConfig().Port(0).StartParameters(map[string]string{
		"fsync":              "off",
		"synchronous_commit": "off",
		"full_page_writes":   "off",
	}), postgres.V17)
	if err != nil {
		return fail(err)
	}
	pg := postgres.NewDatabase(cfg)
	if err := pg.Start(); err != nil {
		return fail(err)
	}
	defer func() {
		if err := pg.Close(); err != nil && code == 0 {
			code = fail(err)
		}
	}()
	serverURL = pg.ConnectionURL()
	return m.Run()
}

// New creates a database, applies the migrations in fsys (nil for none) and
// returns a pool for it. Both are removed when the test ends.
func New(t testing.TB, fsys fs.FS) *pgxpool.Pool {
	t.Helper()
	if serverURL == "" {
		t.Fatal("dbtest: call dbtest.Run from TestMain")
	}
	ctx := context.Background()
	name := "test_" + strings.ToLower(rand.Text())
	exec := func(sql string) error {
		conn, err := pgx.Connect(ctx, serverURL)
		if err != nil {
			return err
		}
		defer conn.Close(ctx)
		_, err = conn.Exec(ctx, sql)
		return err
	}

	if err := exec("create database " + name); err != nil {
		t.Fatalf("dbtest: create database: %v", err)
	}
	t.Cleanup(func() {
		if err := exec("drop database " + name + " with (force)"); err != nil {
			t.Errorf("dbtest: drop database: %v", err)
		}
	})

	cfg, err := pgxpool.ParseConfig(serverURL)
	if err != nil {
		t.Fatalf("dbtest: %v", err)
	}
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("dbtest: %v", err)
	}
	t.Cleanup(pool.Close) // runs before the drop
	if fsys != nil {
		if err := migrate.Apply(ctx, pool, fsys); err != nil {
			t.Fatalf("dbtest: %v", err)
		}
	}
	return pool
}
