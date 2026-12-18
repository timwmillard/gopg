# server

The smallest gopg app: one `main` package wiring up the `server` package. Config from `.env`, environment variables and flags, a colored logger, Postgres with migrations, a [River](https://riverqueue.com) job queue with RiverUI, and a two-route JSON API. Posting a name enqueues a job, and the worker stores the greeting.

It has no codegen (plain `pgx` queries, hand-written handlers), so it's the one to read first. The `todo` and `frontend` samples add sqlc, OpenAPI and templ.

Needs Go 1.26. That's all: in local development the server runs its own Postgres.

## Run locally

Run it from this directory, so it finds `.env` and keeps its data in `.pgdata` here:

```sh
cd samples/server
go run . -log-level debug
```

On the first run it downloads Postgres and starts it. Then:

```sh
curl -X POST localhost:7880/api/greetings -d '{"name":"Tim"}'
curl localhost:7880/api/greetings
open http://localhost:7880/riverui/
```

- **Connect:** `psql postgres://postgres:postgres@localhost:5441/server`
- **Start afresh:** stop the server and delete `.pgdata`.
- **Your own Postgres:** set `DATABASE_URL`, in the environment or in `.env`, and the dev database isn't started.
- **Settings:** copy `.env.example` to `.env` for the ports, log format, RiverUI login and database settings you can change.

## Build for production

```sh
go build -tags prod -o greetserver .
DATABASE_URL=postgres://user:pass@host:5432/server \
RIVERUI_USERNAME=admin RIVERUI_PASSWORD=... \
./greetserver -log json
```

The `prod` tag leaves the embedded Postgres out of the binary, so `DATABASE_URL` is required. Migrations in `migrations/` are applied when it starts.

## Configuration

Read from, in increasing precedence: a `.env` file, environment variables, then flags.

| Flag | Env | Default | |
|---|---|---|---|
| `-port` | `PORT` | `7880` | HTTP listen port |
| `-log` | `LOG` | `color` | `color`, `text` or `json` |
| `-log-level` | `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| | `DATABASE_URL` | dev database | Required with `-tags prod` |
| | `RIVERUI_USERNAME`, `RIVERUI_PASSWORD` | none | Basic auth for `/riverui/` |

## Where things are

- `main.go`: config, database, River and routes.
- `handler.go`: `GET` and `POST /api/greetings`.
- `worker.go`: the `greet` job.
- `migrations/`: `NNNN_name.sql`, numbered on from the last with no gaps.
- `db_dev.go` / `db_prod.go`: the dev database, left out by `-tags prod`.
