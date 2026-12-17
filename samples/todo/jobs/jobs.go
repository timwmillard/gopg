// Package jobs holds the app's River jobs.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/timwmillard/gopg/samples/todo/model"
)

// Workers returns every worker in the app.
func Workers(db *pgxpool.Pool) *river.Workers {
	workers := river.NewWorkers()
	river.AddWorker(workers, &TaskCreatedWorker{q: model.New(db)})
	return workers
}

// TaskCreatedArgs is the job for work that follows creating a task, such as
// sending a notification.
type TaskCreatedArgs struct {
	TaskID int64 `json:"task_id"`
}

func (TaskCreatedArgs) Kind() string { return "task_created" }

type TaskCreatedWorker struct {
	river.WorkerDefaults[TaskCreatedArgs]
	q *model.Queries
}

// Work only logs the task. The job is inserted in the task's transaction, so
// it never runs before the task is visible here.
func (w *TaskCreatedWorker) Work(ctx context.Context, job *river.Job[TaskCreatedArgs]) error {
	task, err := w.q.GetTask(ctx, job.Args.TaskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // deleted since
	}
	if err != nil {
		return fmt.Errorf("get task: %w", err)
	}
	slog.InfoContext(ctx, "Task created", "task_id", task.ID, "title", task.Title)
	return nil
}
