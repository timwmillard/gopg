// Command server is an example app wiring up the gopg packages: config
// from .env / env vars / flags, a colored logger, Postgres with migrations
// (its own, in development), a River job queue with RiverUI, and a small
// JSON API.
//
//	go run . -log-level debug   # from samples/server; runs its own Postgres, data in .pgdata
//	curl -X POST localhost:7880/api/greetings -d '{"name":"Tim"}'
//	curl localhost:7880/api/greetings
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

	"github.com/riverqueue/river"

	"github.com/timwmillard/gopg/samples/server/migrations"
	"github.com/timwmillard/gopg/server"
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

	// Defaults go in the struct; .env, env vars and flags override them.
	cfg := server.Config{Port: 7880, RiverUI: true}
	if err := cfg.Parse(); err != nil {
		return err
	}
	log := cfg.Logger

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

	workers := river.NewWorkers()
	river.AddWorker(workers, &GreetWorker{DB: db, Logger: log})
	cfg.DB, cfg.Workers = db, workers

	srv, err := server.New(ctx, cfg)
	if err != nil {
		return err
	}

	h := &handlers{db: db, river: srv.River}
	srv.Mux.HandleFunc("GET /api/greetings", h.listGreetings)
	srv.Mux.HandleFunc("POST /api/greetings", h.createGreeting)

	return srv.Run(ctx) // blocks until SIGINT/SIGTERM
}
