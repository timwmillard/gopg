package api

import (
	"github.com/timwmillard/gopg/conv"

	"github.com/timwmillard/gopg/samples/todo/model"
)

func toAPITask(t model.Task) Task {
	return Task{
		ID:          conv.FormatID(t.ID),
		Title:       t.Title,
		Notes:       t.Notes,
		Done:        t.Done,
		CreatedAt:   t.CreatedAt,
		CompletedAt: t.CompletedAt,
	}
}
