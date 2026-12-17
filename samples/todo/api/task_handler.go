package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/timwmillard/gopg/conv"

	"github.com/timwmillard/gopg/samples/todo/jobs"
	"github.com/timwmillard/gopg/samples/todo/model"
)

// TaskHandler implements StrictServerInterface. The generated code decodes
// requests and encodes responses; this only maps between the API types and
// sqlc's model types.
type TaskHandler struct {
	db    *pgxpool.Pool
	q     *model.Queries
	river *river.Client[pgx.Tx]
}

func NewTaskHandler(db *pgxpool.Pool, rc *river.Client[pgx.Tx]) *TaskHandler {
	return &TaskHandler{db: db, q: model.New(db), river: rc}
}

func (h *TaskHandler) ListTasks(ctx context.Context, request ListTasksRequestObject) (ListTasksResponseObject, error) {
	tasks, err := h.q.ListTasks(ctx, request.Params.Done)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	resp := make(ListTasks200JSONResponse, len(tasks))
	for i, t := range tasks {
		resp[i] = toAPITask(t)
	}
	return resp, nil
}

// CreateTask stores the task and enqueues its job in one transaction, so
// there's never one without the other.
func (h *TaskHandler) CreateTask(ctx context.Context, request CreateTaskRequestObject) (CreateTaskResponseObject, error) {
	title := strings.TrimSpace(request.Body.Title)
	if title == "" {
		return CreateTask400JSONResponse{BadRequestJSONResponse{Error: "title is required"}}, nil
	}

	var task model.Task
	err := pgx.BeginFunc(ctx, h.db, func(tx pgx.Tx) error {
		var err error
		task, err = h.q.WithTx(tx).CreateTask(ctx, model.CreateTaskParams{
			Title: title,
			Notes: request.Body.Notes,
		})
		if err != nil {
			return err
		}
		_, err = h.river.InsertTx(ctx, tx, jobs.TaskCreatedArgs{TaskID: task.ID}, nil)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("create task: %w", err)
	}

	return CreateTask201JSONResponse(toAPITask(task)), nil
}

func (h *TaskHandler) GetTask(ctx context.Context, request GetTaskRequestObject) (GetTaskResponseObject, error) {
	id, err := conv.ParseID(request.ID)
	if err != nil {
		return GetTask404JSONResponse{notFound}, nil
	}

	task, err := h.q.GetTask(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return GetTask404JSONResponse{notFound}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get task: %w", err)
	}

	return GetTask200JSONResponse(toAPITask(task)), nil
}

func (h *TaskHandler) UpdateTask(ctx context.Context, request UpdateTaskRequestObject) (UpdateTaskResponseObject, error) {
	id, err := conv.ParseID(request.ID)
	if err != nil {
		return UpdateTask404JSONResponse{notFound}, nil
	}

	// One statement, so concurrent PATCHes of different fields don't
	// overwrite each other.
	params := model.UpdateTaskParams{ID: id, Notes: request.Body.Notes, Done: request.Body.Done}
	if request.Body.Title != nil {
		title := strings.TrimSpace(*request.Body.Title)
		if title == "" {
			return UpdateTask400JSONResponse{BadRequestJSONResponse{Error: "title can't be empty"}}, nil
		}
		params.Title = &title
	}

	task, err := h.q.UpdateTask(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		return UpdateTask404JSONResponse{notFound}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("update task: %w", err)
	}

	return UpdateTask200JSONResponse(toAPITask(task)), nil
}

func (h *TaskHandler) DeleteTask(ctx context.Context, request DeleteTaskRequestObject) (DeleteTaskResponseObject, error) {
	id, err := conv.ParseID(request.ID)
	if err != nil {
		return DeleteTask404JSONResponse{notFound}, nil
	}

	n, err := h.q.DeleteTask(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("delete task: %w", err)
	}
	if n == 0 {
		return DeleteTask404JSONResponse{notFound}, nil
	}

	return DeleteTask204Response{}, nil
}

var notFound = NotFoundJSONResponse{Error: "task not found"}
