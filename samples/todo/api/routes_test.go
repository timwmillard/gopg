package api_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/timwmillard/gopg/dbtest"
	"github.com/timwmillard/gopg/server"

	"github.com/timwmillard/gopg/samples/todo/api"
	"github.com/timwmillard/gopg/samples/todo/jobs"
	"github.com/timwmillard/gopg/samples/todo/migrations"
)

func TestMain(m *testing.M) { os.Exit(dbtest.Run(m)) }

func TestAPI(t *testing.T) {
	db := dbtest.New(t, migrations.FS)
	srv, err := server.New(t.Context(), server.Config{DB: db, Workers: jobs.Workers(db)})
	if err != nil {
		t.Fatal(err)
	}
	api.Register(srv.Mux, db, srv.River)

	do := func(method, path, body string, wantStatus int, dest any) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		srv.Mux.ServeHTTP(rec, req)
		if rec.Code != wantStatus {
			t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body, wantStatus)
		}
		if dest != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), dest); err != nil {
				t.Fatal(err)
			}
		}
	}
	jobCount := func() (n int) {
		t.Helper()
		if err := db.QueryRow(context.Background(), "select count(*) from river_job where kind = 'task_created'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	var task api.Task
	do("POST", "/v1/tasks", `{"title":" Buy milk ","notes":"2 litres"}`, 201, &task)
	if task.ID != "1" || task.Title != "Buy milk" || task.Notes == nil || *task.Notes != "2 litres" || task.Done {
		t.Errorf("created %+v", task)
	}
	if n := jobCount(); n != 1 {
		t.Errorf("%d jobs after creating a task, want 1", n)
	}
	do("POST", "/v1/tasks", `{"title":"  "}`, 400, nil)

	do("PATCH", "/v1/tasks/1", `{"done":true}`, 200, &task)
	if !task.Done || task.CompletedAt == nil || task.Title != "Buy milk" || task.Notes == nil {
		t.Errorf("after done: %+v", task)
	}
	completed := *task.CompletedAt
	do("PATCH", "/v1/tasks/1", `{"title":"Buy oat milk","done":true}`, 200, &task)
	if !task.CompletedAt.Equal(completed) {
		t.Error("completed_at changed on a task already done")
	}
	task = api.Task{}
	do("PATCH", "/v1/tasks/1", `{"notes":"","done":false}`, 200, &task)
	if task.Done || task.CompletedAt != nil || task.Notes != nil || task.Title != "Buy oat milk" {
		t.Errorf("after undone: %+v", task)
	}

	do("POST", "/v1/tasks", `{"title":"Second"}`, 201, nil)
	do("PATCH", "/v1/tasks/2", `{"done":true}`, 200, nil)
	for query, want := range map[string]int{"": 2, "?done=true": 1, "?done=false": 1} {
		var tasks []api.Task
		do("GET", "/v1/tasks"+query, "", 200, &tasks)
		if len(tasks) != want {
			t.Errorf("list %q: %d tasks, want %d", query, len(tasks), want)
		}
	}

	do("DELETE", "/v1/tasks/1", "", 204, nil)
	do("DELETE", "/v1/tasks/1", "", 404, nil)
	do("GET", "/v1/tasks/1", "", 404, nil)
	do("GET", "/v1/tasks/abc", "", 404, nil)

	// If the job can't be inserted, the task isn't either.
	if _, err := db.Exec(t.Context(), "alter table river_job rename to river_job_gone"); err != nil {
		t.Fatal(err)
	}
	do("POST", "/v1/tasks", `{"title":"Lost"}`, 500, nil)
	var n int
	if err := db.QueryRow(t.Context(), "select count(*) from task where title = 'Lost'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("task was kept without its job")
	}
}
