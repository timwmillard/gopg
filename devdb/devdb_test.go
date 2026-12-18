package devdb

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	postgres "github.com/fergusstrange/embedded-postgres/v2"
	"github.com/jackc/pgx/v5"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func query(t *testing.T, url, sql string, dest ...any) {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	if len(dest) == 0 {
		_, err = conn.Exec(context.Background(), sql)
	} else {
		err = conn.QueryRow(context.Background(), sql).Scan(dest...)
	}
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func TestStart(t *testing.T) {
	opts := Options{Database: "myapp", DataDir: filepath.Join(t.TempDir(), ".pgdata"), Port: freePort(t)}

	ctx, cancel := context.WithCancel(t.Context())
	url, stop, err := Start(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop() })
	query(t, url, "create table kept as select 42 as n")

	// Cancelling the startup context (Ctrl+C) leaves Postgres running, so
	// the app can shut down gracefully.
	cancel()
	time.Sleep(500 * time.Millisecond)
	var n int
	query(t, url, "select n from kept", &n)

	// A second Start uses the running database, and its stop leaves it
	// running.
	_, stop2, err := Start(t.Context(), opts)
	if err != nil {
		t.Fatalf("second Start: %v", err)
	}
	if err := stop2(); err != nil {
		t.Fatal(err)
	}
	query(t, url, "select n from kept", &n)

	// Another project on the same port gets an error, not this data.
	other := opts
	other.DataDir = t.TempDir()
	if _, _, err := Start(t.Context(), other); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Errorf("other project on the port: err = %v, want in use", err)
	}

	// The data survives a restart.
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	url, stop3, err := Start(t.Context(), opts)
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	defer stop3()
	n = 0
	query(t, url, "select n from kept", &n)
	if n != 42 {
		t.Errorf("n = %d after restart, want 42", n)
	}
}

func TestStart_PortInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	_, _, err = Start(t.Context(), Options{DataDir: t.TempDir(), Port: l.Addr().(*net.TCPAddr).Port})
	if err == nil || !strings.Contains(err.Error(), "in use") {
		t.Errorf("err = %v, want in use", err)
	}
}

func TestFromEnv(t *testing.T) {
	code := Options{Database: "myapp", DataDir: "code", Port: 5440}

	t.Setenv("DEVDB_PORT", "")
	t.Setenv("DEVDB_DATA_DIR", "")
	if got, err := fromEnv(code); err != nil || got != code {
		t.Errorf("unset: got %+v, %v; want %+v", got, err, code)
	}

	t.Setenv("DEVDB_PORT", "5450")
	t.Setenv("DEVDB_DATA_DIR", "mine")
	want := Options{Database: "myapp", DataDir: "mine", Port: 5450}
	if got, err := fromEnv(code); err != nil || got != want {
		t.Errorf("set: got %+v, %v; want %+v", got, err, want)
	}

	for _, bad := range []string{"x", "0", "70000"} {
		t.Setenv("DEVDB_PORT", bad)
		if _, err := fromEnv(code); err == nil || !strings.Contains(err.Error(), "DEVDB_PORT") {
			t.Errorf("DEVDB_PORT=%q: err = %v, want DEVDB_PORT error", bad, err)
		}
	}
}

func TestCheckDataDir(t *testing.T) {
	t.Setenv("DEVDB_PGDIR", "")
	dir := t.TempDir()

	// A new data directory, or one not yet initialised, is fine.
	if err := checkDataDir(filepath.Join(dir, "missing"), postgres.V17); err != nil {
		t.Errorf("missing dir: %v", err)
	}
	if err := checkDataDir(dir, postgres.V17); err != nil {
		t.Errorf("empty dir: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, "PG_VERSION"), []byte("17\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkDataDir(dir, postgres.V17); err != nil {
		t.Errorf("same version: %v", err)
	}
	err := checkDataDir(dir, postgres.V16)
	if err == nil || !strings.Contains(err.Error(), "Postgres 17") || !strings.Contains(err.Error(), "Options.Version is Postgres 16") {
		t.Errorf("other version: err = %v, want a mismatch naming both", err)
	}
}

func TestStart_VersionMismatch(t *testing.T) {
	t.Setenv("DEVDB_PGDIR", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "PG_VERSION"), []byte("16\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := Start(t.Context(), Options{DataDir: dir, Port: freePort(t)})
	if err == nil || !strings.Contains(err.Error(), "Postgres 16") {
		t.Errorf("err = %v, want version mismatch", err)
	}
}
