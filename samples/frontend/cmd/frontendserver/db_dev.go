//go:build !prod

package main

import (
	"context"

	"github.com/timwmillard/gopg/devdb"
)

// startDevDB runs Postgres with its data in ./.pgdata, or uses the one
// cmd/devdb is running.
func startDevDB(ctx context.Context) (url string, stop func() error, err error) {
	return devdb.Start(ctx, devdb.Options{Database: "frontend", Port: 5440})
}
