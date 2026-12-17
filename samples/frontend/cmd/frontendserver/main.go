// Command frontendserver serves the frontend sample: server-rendered templ
// pages that use htmx to add, toggle and delete tasks, styled with
// Tailwind, over sqlc queries on Postgres.
//
//	go generate ./...              # after editing queries/, app/*.templ or Tailwind classes
//	go run ./cmd/frontendserver    # runs its own Postgres, data in .pgdata
//	open http://localhost:7880/
//
// With DATABASE_URL set it uses that instead. Build with -tags prod to
// leave the embedded Postgres out of the binary; DATABASE_URL is then required.
package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/timwmillard/gopg/server"

	"github.com/timwmillard/gopg/samples/frontend/app"
	"github.com/timwmillard/gopg/samples/frontend/migrations"
)

func main() {
	if err := run(); err != nil {
		slog.Error("Fatal", "err", err)
		os.Exit(1)
	}
}

func run() (err error) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	cfg := server.Config{Port: 7880}
	if err := cfg.Parse(); err != nil {
		return err
	}

	if cfg.DatabaseURL == "" {
		url, stop, err2 := startDevDB(ctx)
		if err2 != nil {
			return err2
		}
		defer func() { err = errors.Join(err, stop()) }() // after db.Close
		cfg.DatabaseURL = url
	}

	db, err := server.OpenDB(ctx, cfg.DatabaseURL, migrations.FS)
	if err != nil {
		return err
	}
	defer db.Close()
	cfg.DB = db

	srv, err := server.New(ctx, cfg)
	if err != nil {
		return err
	}
	app.Register(srv.Mux, db)

	return srv.Run(ctx) // blocks until SIGINT/SIGTERM
}
