# gopg

Utility packages for my default Go + Postgres setup. The Postgres sibling of [golite](https://github.com/timwmillard/golite).

Clone a project and run it: no Docker, and no Postgres to install. In development the server runs a real Postgres itself, with the data in the project folder. It works the same on Linux, macOS and Windows.

> [!WARNING]
> gopg is beta and built for my own personal projects. The API is unstable, so vendor or fork it rather than depending on it as a regular module.

| Package | |
|---|---|
| `devdb` | Runs Postgres for local development, with its data in `.pgdata`. Binaries are downloaded on first use and shared between projects |
| `dbtest` | A disposable Postgres for tests, with a migrated database for each test |
| `migrate` | Applies [tern](https://github.com/jackc/tern) migrations from an `embed.FS` at startup; `ApplyTable` keeps a library's migrations in a version table of its own, numbered apart from the app's |
| `server` | HTTP server with graceful shutdown, config from `.env` / env vars / flags, `GET /health`, River job queue and RiverUI, `OpenDB`, JSON error handlers for oapi-codegen |
| `stripehook` | Stripe webhooks into Postgres without stripe-go: verifies signatures, records each event once in `stripe.event` and the latest copy of its object in `stripe.object`, both as `jsonb` (created by `Migrate`, versioned in `stripe_migrations`; older events don't overwrite newer; `cmd/stripeschema` writes the schema for sqlc), and runs the app's handlers for the event's type (`On`, decoding the object into the app's own stripe-go type) in a River job inserted in the delivery's transaction. `Hook.Listen` runs `stripe listen` for local development and picks up its signing secret, using a pinned, checksum-verified Stripe CLI it downloads into the user cache directory on first use (falling back to `stripe` on the PATH), so nothing needs installing; `go tool stripe` (`go get -tool github.com/timwmillard/gopg/stripehook/cmd/stripe`) runs the same binary, e.g. `go tool stripe login` |
| `conv` | int64 ↔ string IDs |
| `colorlog` | Colored `slog.Handler`, plus `cmd/colorlog` to pretty-print JSON logs |
| `tailwind` | Command running a pinned, checksum-verified Tailwind CSS standalone CLI, downloaded into `./bin` on first use, so `go generate` builds the CSS without Node: `go get -tool github.com/timwmillard/gopg/tailwind`, then `go tool tailwind -i app/styles.css -o app/static/styles.css`. Pass `-version vX.Y.Z` first to use another release; its checksums are recorded in `tailwind.sum` on first download, so commit that |

## Try it

Needs Go 1.26.

```sh
cd samples/todo
go run ./cmd/todoserver
curl -X POST localhost:7880/v1/tasks -d '{"title":"Buy milk"}'
curl localhost:7880/v1/tasks
```

[`samples/todo`](samples/todo) is an OpenAPI spec (oapi-codegen strict server) over sqlc queries. Creating a task enqueues a River job in the same transaction. It's a separate module, so the codegen tools stay out of gopg's `go.mod`.

The other samples:

- [`samples/server`](samples/server): River worker, RiverUI and hand-written JSON handlers, with no codegen. It's in gopg's own module: `go run ./samples/server`. Dev database on port 5441.
- [`samples/frontend`](samples/frontend): a server-rendered frontend in `app/`: templ components, htmx swapping in the fragments the handlers return, and Tailwind CSS built by `tailwind`, over sqlc queries. `go generate` runs sqlc, templ and Tailwind. Its dev database is on port 5440, so it can run alongside todo.

## Start a new project

```sh
go install github.com/timwmillard/gopg/cmd/gopg@latest
gopg new                    # pick a sample from a menu
gopg new todo myapp         # into ./myapp, module myapp
gopg new -module github.com/me/myapp frontend myapp
```

The sample is downloaded from GitHub at the version `gopg` was installed at (or `-ref`); `-from` copies it from a local checkout instead.

## The dev database

- **Build tag:** `devdb` is built in by default, so `go run` and `go build` just work. Build with `-tags prod` to leave it out; the binary then needs `DATABASE_URL`.
- **Your own Postgres:** set `DATABASE_URL`, e.g. in `.env`, and the dev database isn't started.
- **Hot reload:** run `go run ./cmd/devdb` in another terminal. The server finds it and leaves it running.
- **Connect:** `psql postgres://postgres:postgres@localhost:5439/todo`
- **Start afresh:** stop it and delete `.pgdata`.
- **Several projects at once:** give each its own `devdb.Options.Port`. To change the port or data directory on just your machine, set `DEVDB_PORT` or `DEVDB_DATA_DIR`, e.g. in `.env`.
- **Extensions:** the downloaded Postgres has the standard ones. For pgvector, PostGIS and so on, set `DEVDB_PGDIR` to a Postgres installation that has them.
- **Root:** Postgres won't run as root, as in some containers. Use `DATABASE_URL`, or `TEST_DATABASE_URL` for tests.

## Migrations

Files are `migrations/NNNN_name.sql`, numbered from 1 with no gaps. The server applies them when it starts, and sqlc reads the same files as its schema.

```sql
create table task (...);

---- create above / drop below ----

drop table task;
```

The server only migrates up. To go down, use the [tern command](https://github.com/jackc/tern). A build that's older than the database's version won't start, so migrate down before rolling back.

## Tests

```go
func TestMain(m *testing.M) { os.Exit(dbtest.Run(m)) }

func TestTasks(t *testing.T) {
	pool := dbtest.New(t, migrations.FS)
	// ...
}
```

## Before deploying

Set `RIVERUI_USERNAME` and `RIVERUI_PASSWORD`. Without them RiverUI is open to anyone who can reach the server.
