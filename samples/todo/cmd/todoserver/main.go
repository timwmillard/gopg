// Command todoserver serves the todo API: an OpenAPI spec (api/spec.yaml,
// served by oapi-codegen's strict server) over sqlc queries on Postgres,
// with a River job queue.
//
//	go run ./cmd/todoserver   # runs its own Postgres, data in .pgdata
//	curl -X POST localhost:7880/v1/tasks -d '{"title":"Buy milk"}'
//	curl localhost:7880/v1/tasks
//	curl -X PATCH localhost:7880/v1/tasks/1 -d '{"done":true}'
//	open http://localhost:7880/riverui/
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

	"github.com/timwmillard/gopg/samples/todo/api"
	"github.com/timwmillard/gopg/samples/todo/jobs"
	"github.com/timwmillard/gopg/samples/todo/migrations"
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

	cfg := server.Config{Port: 7880, RiverUI: true}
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
	cfg.DB, cfg.Workers = db, jobs.Workers(db)

	srv, err := server.New(ctx, cfg)
	if err != nil {
		return err
	}
	api.Register(srv.Mux, db, srv.River)

	return srv.Run(ctx) // blocks until SIGINT/SIGTERM
}
