// Package devdb runs a real Postgres for local development, with its data in
// the project folder. There's nothing to install: the Postgres binaries are
// downloaded on first use into a cache shared between projects.
//
// Import it only from files built with a "dev" tag, so it stays out of
// production binaries:
//
//	url, stop, err := devdb.Start(ctx, devdb.Options{Database: "myapp"})
//
// If this project's dev database is already running, Start uses it and
// leaves it running. Otherwise Start runs it until stop is called or the
// process exits. The data stays either way.
//
// Each developer can override the port and data directory the code sets,
// e.g. when another project already uses the port, with these environment
// variables:
//
//	DEVDB_PORT      overrides Options.Port
//	DEVDB_DATA_DIR  overrides Options.DataDir
//
// To run Postgres programs of your own, e.g. a build with extra extensions,
// set DEVDB_PGDIR to the directory holding bin/postgres.
package devdb

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	postgres "github.com/fergusstrange/embedded-postgres/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Only this machine can connect, so the credentials needn't be secret.
const user, password = "postgres", "postgres"

// Options configures the dev database.
type Options struct {
	// Database is created along with the data directory. Defaults to "app".
	Database string

	// DataDir holds the data. Defaults to ".pgdata" in the working
	// directory. Delete it, with Postgres stopped, to start afresh.
	// DEVDB_DATA_DIR overrides it.
	DataDir string

	// Port is the port on 127.0.0.1. Defaults to 5439. Give each project
	// its own, to run several at once. DEVDB_PORT overrides it.
	Port int

	// Version defaults to Postgres 17. Use the same major version as
	// production. A data directory only opens with the major version that
	// created it: Start reports an error if they differ.
	Version postgres.PostgresVersion
}

// Start makes sure the dev database is running and returns its URL. ctx only
// bounds startup: cancelling it later doesn't stop Postgres, so the app can
// finish its requests and jobs first. Call stop after closing the app's
// connections.
func Start(ctx context.Context, opts Options) (dbURL string, stop func() error, err error) {
	if opts, err = fromEnv(opts); err != nil {
		return "", nil, err
	}
	if opts.Database == "" {
		opts.Database = "app"
	}
	if opts.DataDir == "" {
		opts.DataDir = ".pgdata"
	}
	if opts.Port == 0 {
		opts.Port = 5439
	}
	if opts.Version == "" {
		opts.Version = postgres.V17
	}
	if opts.DataDir, err = filepath.Abs(opts.DataDir); err != nil {
		return "", nil, fmt.Errorf("devdb: %w", err)
	}
	dbURL = connURL(opts.Port, opts.Database)

	checkCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	running, err := isRunning(checkCtx, opts)
	if err != nil {
		return "", nil, fmt.Errorf("devdb: %w", err)
	}
	if running {
		slog.InfoContext(ctx, "Using running dev database", "url", dbURL)
		return dbURL, func() error { return nil }, nil
	}

	version, pgDir, err := binaries(opts.Version)
	if err != nil {
		return "", nil, err
	}
	if err := checkDataDir(opts.DataDir, version); err != nil {
		return "", nil, err
	}
	cfg := postgres.DefaultConfig().
		Port(uint32(opts.Port)).
		Username(user).Password(password).
		Database(opts.Database).
		Storage(postgres.Storage{DataDir: opts.DataDir}).
		Version(version)
	if pgDir != "" {
		cfg = cfg.Provider(postgres.LocalProvider(pgDir))
	}

	slog.InfoContext(ctx, "Starting dev database (the first run downloads Postgres)", "url", dbURL, "data", opts.DataDir)
	stop, err = start(ctx, postgres.NewDatabase(cfg))
	if err != nil {
		return "", nil, fmt.Errorf("devdb: %w", err)
	}
	return dbURL, stop, nil
}

// fromEnv applies the DEVDB_* overrides to opts.
func fromEnv(opts Options) (Options, error) {
	if v := os.Getenv("DEVDB_PORT"); v != "" {
		port, err := strconv.Atoi(v)
		if err != nil || port < 1 || port > 65535 {
			return opts, fmt.Errorf("devdb: DEVDB_PORT=%q is not a port", v)
		}
		opts.Port = port
	}
	opts.DataDir = cmp.Or(os.Getenv("DEVDB_DATA_DIR"), opts.DataDir)
	return opts, nil
}

// start starts pg. Its StartContext stops Postgres when its context is
// cancelled, even long after startup, so it's given one that only follows
// ctx until Postgres is ready.
func start(ctx context.Context, pg *postgres.EmbeddedPostgres) (stop func() error, err error) {
	life, cancel := context.WithCancel(context.WithoutCancel(ctx))
	detach := context.AfterFunc(ctx, cancel)
	err = pg.StartContext(life)
	if !detach() { // ctx was cancelled during startup
		err = errors.Join(ctx.Err(), pg.Close())
	}
	if err != nil {
		cancel()
		return nil, err
	}
	return func() error {
		defer cancel()
		return pg.Close()
	}, nil
}

// isRunning reports whether a Postgres serving opts.DataDir is already
// listening on opts.Port. It's an error if something else is.
func isRunning(ctx context.Context, opts Options) (bool, error) {
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(opts.Port))
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return false, nil
	}
	c.Close()

	inUse := func(err error) error {
		return fmt.Errorf("port %d is in use by something other than this project's dev database; stop it or set DEVDB_PORT to another port: %w", opts.Port, err)
	}
	conn, err := pgx.Connect(ctx, connURL(opts.Port, "postgres"))
	if pgErr := (*pgconn.PgError)(nil); errors.As(err, &pgErr) && pgErr.Code == "57P03" {
		// Starting up or shutting down, e.g. when the server was restarted
		// quickly. Look again shortly.
		select {
		case <-time.After(100 * time.Millisecond):
			return isRunning(ctx, opts)
		case <-ctx.Done():
		}
	}
	if err != nil {
		return false, inUse(err)
	}
	defer conn.Close(context.WithoutCancel(ctx))

	var dir string
	if err := conn.QueryRow(ctx, "show data_directory").Scan(&dir); err != nil {
		return false, inUse(err)
	}
	theirs, err := os.Stat(dir)
	if err != nil {
		return false, inUse(err)
	}
	ours, err := os.Stat(opts.DataDir)
	if err != nil {
		return false, inUse(err)
	}
	if !os.SameFile(theirs, ours) {
		return false, inUse(fmt.Errorf("it serves %s", dir))
	}
	return true, nil
}

func connURL(port int, database string) string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     net.JoinHostPort("127.0.0.1", strconv.Itoa(port)),
		Path:     "/" + database,
		RawQuery: "sslmode=disable",
	}
	return u.String()
}

var versionPattern = regexp.MustCompile(`\(PostgreSQL\) (\d+\.\d+)`)

// WithBinaries sets cfg to run the given version, or the Postgres in
// DEVDB_PGDIR if that's set.
func WithBinaries(cfg postgres.Config, version postgres.PostgresVersion) (postgres.Config, error) {
	version, dir, err := binaries(version)
	if err != nil {
		return cfg, err
	}
	cfg = cfg.Version(version)
	if dir != "" {
		cfg = cfg.Provider(postgres.LocalProvider(dir))
	}
	return cfg, nil
}

// binaries returns the version to run: the given one, or that of the
// Postgres in DEVDB_PGDIR if that's set, along with the directory.
func binaries(version postgres.PostgresVersion) (postgres.PostgresVersion, string, error) {
	dir := os.Getenv("DEVDB_PGDIR")
	if dir == "" {
		return version, "", nil
	}
	out, err := exec.Command(filepath.Join(dir, "bin", "postgres"), "--version").Output()
	if err != nil {
		return "", "", fmt.Errorf("devdb: DEVDB_PGDIR: %w", err)
	}
	m := versionPattern.FindSubmatch(out)
	if m == nil {
		return "", "", fmt.Errorf("devdb: DEVDB_PGDIR: unexpected version %q", out)
	}
	return postgres.PostgresVersion(m[1]), dir, nil
}

// checkDataDir reports an error if dir holds data from another major
// version of Postgres, which wouldn't start on it. A missing dir is fine:
// Postgres creates it.
func checkDataDir(dir string, version postgres.PostgresVersion) error {
	b, err := os.ReadFile(filepath.Join(dir, "PG_VERSION"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("devdb: %w", err)
	}
	have := strings.TrimSpace(string(b))
	want, _, _ := strings.Cut(string(version), ".")
	if have == want {
		return nil
	}
	using := "Options.Version"
	if os.Getenv("DEVDB_PGDIR") != "" {
		using = "DEVDB_PGDIR"
	}
	return fmt.Errorf("devdb: %s holds data from Postgres %s, but %s is Postgres %s; "+
		"use Postgres %s, or delete %s (with Postgres stopped) to start afresh, losing its data",
		dir, have, using, want, have, dir)
}
