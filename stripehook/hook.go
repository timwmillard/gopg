// Package stripehook receives Stripe webhooks into Postgres. Each delivery's
// signature is checked, the event is recorded in stripe_event (once, however
// often Stripe redelivers it), and the object it carries is kept in
// stripe_object, so the app has the latest copy of each Stripe object
// without asking Stripe. What to do about an event is up to the app: it
// registers handlers by event type, and they run in a River job inserted in
// the same transaction as the event, so Stripe is only told the delivery
// arrived once the work is sure to happen, and River retries it until it
// succeeds.
//
//	if err := stripehook.Migrate(ctx, db); err != nil { // creates stripe_event and stripe_object
//		return err
//	}
//	workers := river.NewWorkers()
//	hook := stripehook.New(stripehook.Config{DB: db, Secret: os.Getenv("STRIPE_WEBHOOK_SECRET"), Workers: workers})
//	stripehook.On(hook, "account.updated", func(ctx context.Context, tx pgx.Tx, ev stripehook.Event, acct *stripe.Account) error {
//		_, err := tx.Exec(ctx, `update firm set charges_enabled = $1 where stripe_account_id = $2`, acct.ChargesEnabled, acct.ID)
//		return err
//	})
//	cfg.DB, cfg.Workers = db, workers
//	srv, err := server.New(ctx, cfg)
//	srv.Mux.Handle("POST /webhooks/stripe", hook.Handler(srv.River))
//
// The package doesn't import stripe-go, so it never ties the app to a
// stripe-go version: On decodes each object into whatever type the app
// gives it, usually its own stripe-go's. Apps that don't need Go can
// instead put Postgres triggers on stripe_object or stripe_event, which fire
// in the delivery's transaction (and can pg_notify a listener).
//
// The event and object are kept as jsonb, so they can be queried, e.g.
// data->>'charges_enabled'. jsonb doesn't keep the delivery's key order or
// whitespace, so neither does the payload Process gives handlers.
//
// Events of a type with no handler are recorded, but no job is inserted.
// Only snapshot events are supported, not Stripe's v2 thin events.
package stripehook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
)

// MaxBodyBytes caps how much of a delivery is read.
const MaxBodyBytes = 1 << 20

// ErrNotFound is returned by Process for an event that isn't in
// stripe_event.
var ErrNotFound = errors.New("stripehook: event not found")

// Event is a Stripe event as delivered. Raw is the whole payload, e.g. to
// decode into stripe-go's stripe.Event.
type Event struct {
	ID         string    `json:"id"`
	Type       string    `json:"type"`
	Account    string    `json:"account,omitempty"`
	Livemode   bool      `json:"livemode"`
	APIVersion string    `json:"api_version,omitempty"`
	Created    int64     `json:"created"`
	Data       EventData `json:"data"`

	Raw json.RawMessage `json:"-"`
}

// EventData is the event's data: the object it's about, and for *.updated
// events the previous values of the fields that changed.
type EventData struct {
	Object             json.RawMessage `json:"object"`
	PreviousAttributes json.RawMessage `json:"previous_attributes,omitempty"`
}

// HandlerFunc handles an event. tx is a transaction on Config.DB, committed
// with the event marked processed if every handler for its type returns
// nil, so make the app's writes on tx to have them commit or roll back with
// that.
//
// A handler may run more than once for an event (a retry after another
// handler failed, or after a write elsewhere that tx doesn't cover), so make
// writes outside tx idempotent. Return river.JobCancel to give up on an
// event, or river.JobSnooze to try it later.
type HandlerFunc func(ctx context.Context, tx pgx.Tx, ev Event) error

// Config configures a Hook.
type Config struct {
	// DB holds stripe_event and stripe_object (see Migrate), and River's
	// tables.
	DB *pgxpool.Pool

	// Secret is the endpoint's signing secret (whsec_...). If it's empty,
	// deliveries are refused until SetSecret sets one.
	Secret string

	// Tolerance is how old a delivery's signature may be. Defaults to
	// DefaultTolerance.
	Tolerance time.Duration

	// Logger defaults to slog.Default().
	Logger *slog.Logger

	// Workers gets the worker that runs handlers. Set it to the registry
	// given to server.New (so New comes first). It may be nil only if
	// there are no handlers, e.g. when triggers do the work: On and
	// OnEvent panic without it.
	Workers *river.Workers
}

// Hook receives Stripe webhooks. Register handlers with On and OnEvent
// before it receives any.
type Hook struct {
	db        *pgxpool.Pool
	log       *slog.Logger
	tolerance time.Duration
	secret    atomic.Pointer[string]
	handlers  map[string][]HandlerFunc
	working   bool // a worker is registered to run handlers
}

// New returns a Hook. Serve Handler at the endpoint registered with Stripe.
func New(cfg Config) *Hook {
	h := &Hook{
		db:        cfg.DB,
		log:       cfg.Logger,
		tolerance: cfg.Tolerance,
		handlers:  map[string][]HandlerFunc{},
		working:   cfg.Workers != nil,
	}
	if h.log == nil {
		h.log = slog.Default()
	}
	if h.tolerance == 0 {
		h.tolerance = DefaultTolerance
	}
	h.secret.Store(&cfg.Secret)
	if cfg.Workers != nil {
		river.AddWorker(cfg.Workers, &eventWorker{h: h})
	}
	return h
}

// SetSecret changes the signing secret on a running Hook. Listen uses it
// to pass on the secret the Stripe CLI makes up each time it starts.
func (h *Hook) SetSecret(secret string) {
	h.secret.Store(&secret)
	h.log.Info("stripehook: signing secret updated")
}

// OnEvent adds a handler for events of eventType, e.g. "account.updated".
// An event's handlers run in the order they were added, in one transaction.
// It panics if Config.Workers was nil, as nothing would run the handler.
func (h *Hook) OnEvent(eventType string, fn HandlerFunc) {
	if !h.working {
		panic("stripehook: handler added but Config.Workers is nil")
	}
	h.handlers[eventType] = append(h.handlers[eventType], fn)
}

// On adds a handler for events of eventType that's given the event's object
// decoded into a T, usually a stripe-go type such as *stripe.Account. An
// object that won't decode cancels the job, as retrying can't help.
func On[T any](h *Hook, eventType string, fn func(ctx context.Context, tx pgx.Tx, ev Event, obj T) error) {
	h.OnEvent(eventType, func(ctx context.Context, tx pgx.Tx, ev Event) error {
		var obj T
		if err := json.Unmarshal(ev.Data.Object, &obj); err != nil {
			return river.JobCancel(fmt.Errorf("decode %s object: %w", ev.Type, err))
		}
		return fn(ctx, tx, ev, obj)
	})
}

// Handler returns the webhook endpoint. client inserts the jobs that run
// the handlers; it may be nil only if there are none.
//
// It responds 200 once the event is recorded (or was already), 400 to a
// delivery that isn't signed with the secret, 503 while there's no secret,
// and 500 if recording fails, so Stripe redelivers.
func (h *Hook) Handler(client *river.Client[pgx.Tx]) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		secret := *h.secret.Load()
		if secret == "" {
			h.log.Error("stripehook: delivery refused, no signing secret")
			http.Error(w, "webhook not configured", http.StatusServiceUnavailable)
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
		if err != nil {
			http.Error(w, "can't read body", http.StatusBadRequest)
			return
		}
		if err := Verify(body, r.Header.Get("Stripe-Signature"), secret, h.tolerance); err != nil {
			h.log.Warn("stripehook: bad signature", "err", err)
			http.Error(w, "invalid signature", http.StatusBadRequest)
			return
		}

		ev, err := parseEvent(body)
		if err != nil {
			h.log.Warn("stripehook: bad event", "err", err)
			http.Error(w, "invalid event", http.StatusBadRequest)
			return
		}

		if err := h.record(r.Context(), client, ev); err != nil {
			h.log.Error("stripehook: record event", "event", ev.ID, "type", ev.Type, "err", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

func parseEvent(payload []byte) (Event, error) {
	var ev Event
	if err := json.Unmarshal(payload, &ev); err != nil {
		return Event{}, err
	}
	if ev.ID == "" || ev.Type == "" {
		return Event{}, errors.New("no id or type")
	}
	ev.Raw = payload
	return ev, nil
}

// record saves ev and, if it has handlers, inserts the job to run them, in
// one transaction. A redelivery of a recorded event changes nothing.
func (h *Hook) record(ctx context.Context, client *river.Client[pgx.Tx], ev Event) error {
	tx, err := h.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, `insert into stripe_event
		(id, type, account, livemode, api_version, created, payload)
		values ($1, $2, $3, $4, $5, $6, $7)
		on conflict (id) do nothing`,
		ev.ID, ev.Type, nullString(ev.Account), ev.Livemode, nullString(ev.APIVersion), time.Unix(ev.Created, 0), string(ev.Raw))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		h.log.Info("stripehook: duplicate delivery", "event", ev.ID, "type", ev.Type)
		return nil
	}

	if err := upsertObject(ctx, tx, ev); err != nil {
		return err
	}

	if len(h.handlers[ev.Type]) > 0 {
		if client == nil {
			return errors.New("stripehook: event has handlers but Handler has no River client")
		}
		if _, err := client.InsertTx(ctx, tx, EventArgs{EventID: ev.ID}, nil); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// upsertObject saves ev's object in stripe_object, unless an event created
// later has already saved a newer copy: Stripe doesn't deliver events in
// order.
func upsertObject(ctx context.Context, tx pgx.Tx, ev Event) error {
	var obj struct {
		ID     string `json:"id"`
		Object string `json:"object"`
	}
	if len(ev.Data.Object) == 0 || json.Unmarshal(ev.Data.Object, &obj) != nil || obj.ID == "" || obj.Object == "" {
		return nil // nothing identifiable to keep
	}
	_, err := tx.Exec(ctx, `insert into stripe_object
		(id, type, account, data, event_id, event_created)
		values ($1, $2, $3, $4, $5, $6)
		on conflict (id) do update set
			type = excluded.type,
			account = excluded.account,
			data = excluded.data,
			event_id = excluded.event_id,
			event_created = excluded.event_created,
			updated_at = now()
		where excluded.event_created >= stripe_object.event_created`,
		obj.ID, obj.Object, nullString(ev.Account), string(ev.Data.Object), ev.ID, time.Unix(ev.Created, 0))
	return err
}

// EventArgs is the job Handler inserts to run an event's handlers.
type EventArgs struct {
	EventID string `json:"event_id"`
}

func (EventArgs) Kind() string { return "stripehook_event" }

type eventWorker struct {
	river.WorkerDefaults[EventArgs]
	h *Hook
}

func (w *eventWorker) Work(ctx context.Context, job *river.Job[EventArgs]) error {
	err := w.h.Process(ctx, job.Args.EventID)
	if errors.Is(err, ErrNotFound) {
		return river.JobCancel(err)
	}
	return err
}

// Process runs the handlers for recorded event id now, as its job does,
// and marks it processed. An event already processed is left alone. Use it
// where there's no River worker, such as a test or a script replaying
// events after adding a handler (events with no handler when they arrived
// have no job, and stay unprocessed).
func (h *Hook) Process(ctx context.Context, id string) error {
	tx, err := h.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// The row lock makes concurrent Process calls for the event take turns,
	// so the handlers don't run twice.
	var payload []byte
	var processed *time.Time
	err = tx.QueryRow(ctx, `select payload, processed_at from stripe_event where id = $1 for update`, id).Scan(&payload, &processed)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err != nil {
		return err
	}
	if processed != nil {
		return nil
	}

	ev, err := parseEvent(payload)
	if err != nil {
		return river.JobCancel(fmt.Errorf("stripehook: event %s: %w", id, err))
	}
	for _, fn := range h.handlers[ev.Type] {
		if err := fn(ctx, tx, ev); err != nil {
			return fmt.Errorf("stripehook: %s %s: %w", ev.Type, ev.ID, err)
		}
	}

	if _, err := tx.Exec(ctx, `update stripe_event set processed_at = now() where id = $1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// nullString is nil for "", so it's stored as null.
func nullString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
