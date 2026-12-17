package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/timwmillard/gopg/migrate"
)

// OpenDB connects a pool to the database at url and applies the migrations
// in fsys (see package migrate). fsys may be nil to skip migrations.
//
// Pool settings can go in the url, e.g. ?pool_max_conns=20; see
// pgxpool.ParseConfig.
func OpenDB(ctx context.Context, url string, fsys fs.FS) (*pgxpool.Pool, error) {
	if url == "" {
		// pgx would fall back to PG* variables and localhost.
		return nil, errors.New("open database: DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("open database: %w", err)
	}
	if fsys != nil {
		if err := migrate.Apply(ctx, pool, fsys); err != nil {
			pool.Close()
			return nil, err
		}
	}
	return pool, nil
}
