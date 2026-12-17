//go:build !prod

package main

import (
	"context"

	"github.com/timwmillard/gopg/devdb"
)

// startDevDB runs Postgres with its data in ./.pgdata.
func startDevDB(ctx context.Context) (url string, stop func() error, err error) {
	return devdb.Start(ctx, devdb.Options{Database: "server", Port: 5441})
}
