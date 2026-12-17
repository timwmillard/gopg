package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/timwmillard/gopg/dbtest"
)

func TestMain(m *testing.M) { os.Exit(dbtest.Run(m)) }

type pingArgs struct{}

func (pingArgs) Kind() string { return "ping" }

type pingWorker struct {
	river.WorkerDefaults[pingArgs]
	done chan struct{}
}

func (w *pingWorker) Work(ctx context.Context, job *river.Job[pingArgs]) error {
	close(w.done)
	return nil
}

func TestRun_StopsOnContextCancel(t *testing.T) {
	srv, err := New(t.Context(), Config{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- srv.Run(ctx) }()

	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after context cancel")
	}
}

func TestRun_WorksRiverJobs(t *testing.T) {
	db := dbtest.New(t, nil)

	worker := &pingWorker{done: make(chan struct{})}
	workers := river.NewWorkers()
	river.AddWorker(workers, worker)

	srv, err := New(t.Context(), Config{
		Addr:            "127.0.0.1:0",
		DB:              db,
		Workers:         workers,
		RiverUI:         true,
		RiverUIUsername: "admin",
		RiverUIPassword: "secret",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	if _, err := srv.River.Insert(t.Context(), pingArgs{}, nil); err != nil {
		t.Fatalf("insert job: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- srv.Run(ctx) }()

	select {
	case <-worker.done:
	case <-time.After(10 * time.Second):
		t.Fatal("job was not worked")
	}

	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/riverui/", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated /riverui/ = %d, want %d", rec.Code, http.StatusUnauthorized)
	}

	cancel()
	if err := <-errc; err != nil {
		t.Fatalf("Run: %v", err)
	}
}

// stuckWorker ignores the graceful stop, until its job is cancelled.
type stuckWorker struct {
	river.WorkerDefaults[pingArgs]
	started chan struct{}
}

func (w *stuckWorker) Work(ctx context.Context, job *river.Job[pingArgs]) error {
	close(w.started)
	<-ctx.Done()
	return ctx.Err()
}

func TestRun_CancelsStuckJobs(t *testing.T) {
	db := dbtest.New(t, nil)
	worker := &stuckWorker{started: make(chan struct{})}
	workers := river.NewWorkers()
	river.AddWorker(workers, worker)

	srv, err := New(t.Context(), Config{Addr: "127.0.0.1:0", DB: db, Workers: workers, ShutdownTimeout: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.River.Insert(t.Context(), pingArgs{}, nil); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	errc := make(chan error, 1)
	go func() { errc <- srv.Run(ctx) }()
	<-worker.started
	cancel()

	if err := <-errc; err == nil || !strings.Contains(err.Error(), "stop river") {
		t.Errorf("Run = %v, want a stop river error", err)
	}
	closed := make(chan struct{})
	go func() { db.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("pool.Close blocked: a job still holds a connection")
	}
}

// Several instances starting together must not race River's migrations.
func TestNew_Concurrent(t *testing.T) {
	db := dbtest.New(t, nil)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			workers := river.NewWorkers()
			river.AddWorker(workers, &pingWorker{})
			if _, err := New(t.Context(), Config{DB: db, Workers: workers}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestHealth(t *testing.T) {
	db := dbtest.New(t, nil)

	srv, err := New(t.Context(), Config{DB: db})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	get := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
		return rec
	}

	if rec := get(); rec.Code != http.StatusOK {
		t.Errorf("healthy /health = %d, want %d", rec.Code, http.StatusOK)
	}

	db.Close()
	if rec := get(); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("closed db /health = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}

func TestHealth_Disabled(t *testing.T) {
	db := dbtest.New(t, nil)

	srv, err := New(t.Context(), Config{DB: db, DisableHealth: true})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// The app can register its own without a duplicate-pattern panic.
	srv.Mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})

	rec := httptest.NewRecorder()
	srv.Mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusTeapot {
		t.Errorf("/health = %d, want app's handler", rec.Code)
	}
}

func TestLocalURL(t *testing.T) {
	tests := []struct {
		addr string
		want string
	}{
		{":8080", "http://localhost:8080/"},
		{"0.0.0.0:8080", "http://localhost:8080/"},
		{"[::]:8080", "http://localhost:8080/"},
		{"127.0.0.1:8080", "http://127.0.0.1:8080/"},
		{"[::1]:8080", "http://[::1]:8080/"},
		{"example.com:8080", "http://example.com:8080/"},
		{"localhost:8080", "http://localhost:8080/"},
		{"bad", "http://bad"},
	}
	for _, tt := range tests {
		if got := localURL(tt.addr); got != tt.want {
			t.Errorf("localURL(%q) = %q, want %q", tt.addr, got, tt.want)
		}
	}
}
