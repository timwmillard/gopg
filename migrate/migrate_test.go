package migrate_test

import (
	"os"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/timwmillard/gopg/dbtest"
	"github.com/timwmillard/gopg/migrate"
)

func TestMain(m *testing.M) { os.Exit(dbtest.Run(m)) }

func files(sql ...string) fstest.MapFS {
	names := []string{"0001_one.sql", "0002_two.sql", "0003_three.sql"}
	fsys := fstest.MapFS{}
	for i, s := range sql {
		fsys[names[i]] = &fstest.MapFile{Data: []byte(s)}
	}
	return fsys
}

func TestApply(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t, nil)

	one := "create table one (id int);\n---- create above / drop below ----\ndrop table one;"
	for _, fsys := range []fstest.MapFS{
		files(one),
		files(one), // nothing to do
		files(one, "create table two (id int);"),
	} {
		if err := migrate.Apply(ctx, pool, fsys); err != nil {
			t.Fatal(err)
		}
	}

	var version, tables int
	if err := pool.QueryRow(ctx, `select (select version from schema_version),
		(select count(*) from pg_tables where tablename in ('one', 'two'))`).Scan(&version, &tables); err != nil {
		t.Fatal(err)
	}
	if version != 2 || tables != 2 {
		t.Errorf("version = %d, tables = %d, want 2, 2", version, tables)
	}

	// A build without migration 2 refuses to run.
	if err := migrate.Apply(ctx, pool, files(one)); err == nil {
		t.Error("Apply with a database ahead of the files succeeded")
	}
}

func TestApply_FailureRollsBack(t *testing.T) {
	ctx := t.Context()
	pool := dbtest.New(t, nil)

	err := migrate.Apply(ctx, pool, files("create table one (id int); select nope;"))
	if err == nil || !strings.Contains(err.Error(), "0001_one.sql") {
		t.Fatalf("err = %v, want one naming the file", err)
	}
	if err := migrate.Apply(ctx, pool, files("create table one (id int);")); err != nil {
		t.Errorf("after fixing the file: %v", err)
	}
}

func TestApply_Concurrent(t *testing.T) {
	pool := dbtest.New(t, nil)
	fsys := files("create table one (id int);", "create table two (id int);")

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := migrate.Apply(t.Context(), pool, fsys); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}
