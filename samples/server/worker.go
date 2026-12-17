package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
)

// GreetArgs is a River job that stores a greeting for Name.
type GreetArgs struct {
	Name string `json:"name"`
}

func (GreetArgs) Kind() string { return "greet" }

type GreetWorker struct {
	river.WorkerDefaults[GreetArgs]

	DB     *pgxpool.Pool
	Logger *slog.Logger
}

func (w *GreetWorker) Work(ctx context.Context, job *river.Job[GreetArgs]) error {
	msg := fmt.Sprintf("Hello, %s!", job.Args.Name)
	if _, err := w.DB.Exec(ctx,
		`insert into greetings (name, message) values ($1, $2)`,
		job.Args.Name, msg,
	); err != nil {
		return fmt.Errorf("insert greeting: %w", err)
	}
	w.Logger.Info("Greeted", "name", job.Args.Name, "job_id", job.ID)
	return nil
}
