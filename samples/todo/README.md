# todo

An example gopg app: a todo API built from an OpenAPI spec ([oapi-codegen](https://github.com/oapi-codegen/oapi-codegen) strict server) over [sqlc](https://sqlc.dev) queries on Postgres, with a [River](https://riverqueue.com) job queue. Creating a task enqueues a job in the same transaction.

Needs Go 1.26. That's all: in local development the server runs its own Postgres.

## Run locally

```sh
go run ./cmd/todoserver
```

On the first run it downloads Postgres and starts it, with the data in `.pgdata`. Then:

```sh
curl -X POST localhost:7880/v1/tasks -d '{"title":"Buy milk"}'
curl localhost:7880/v1/tasks
curl -X PATCH localhost:7880/v1/tasks/1 -d '{"done":true}'
open http://localhost:7880/riverui/
```

`go build ./cmd/todoserver` gives you the same thing as a binary.

- **Connect:** `psql postgres://postgres:postgres@localhost:5439/todo`
- **Hot reload:** run `go run ./cmd/devdb` in another terminal so the database isn't restarted with the server. The server finds it and leaves it running.
- **Start afresh:** stop the server and delete `.pgdata`.
- **Your own Postgres:** set `DATABASE_URL`, in the environment or in `.env`, and the dev database isn't started.
- **Settings:** copy `.env.example` to `.env` for the ports, log format, RiverUI login and database settings you can change.

## Build for production

```sh
go build -tags prod -o todoserver ./cmd/todoserver
```

The `prod` tag leaves the dev database (`devdb` and the embedded Postgres) out of the binary. It then needs a real database:

```sh
DATABASE_URL=postgres://user:pass@host:5432/todo \
RIVERUI_USERNAME=admin RIVERUI_PASSWORD=... \
./todoserver
```

Without `DATABASE_URL` it exits with an error instead of starting a local Postgres. Migrations in `migrations/` are applied when it starts.

Set `RIVERUI_USERNAME` and `RIVERUI_PASSWORD`. Without them RiverUI is open to anyone who can reach the server.

## Configuration

Read from, in increasing precedence: a `.env` file, environment variables, then flags.

| Flag | Env | Default | |
|---|---|---|---|
| `-port` | `PORT` | `7880` | HTTP listen port |
| `-log` | `LOG` | `color` | `color`, `text` or `json` |
| `-log-level` | `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| | `DATABASE_URL` | dev database | Required with `-tags prod` |
| | `RIVERUI_USERNAME`, `RIVERUI_PASSWORD` | none | Basic auth for `/riverui/` |

In production use `-log json`.

## Changing the code

- **API:** edit `api/spec.yaml`, run `go generate`, then implement the new methods in `api/`.
- **Queries:** edit `queries/*.sql` and run `go generate`; the Go code goes in `model/`.
- **Schema:** add `migrations/NNNN_name.sql`, numbered on from the last with no gaps. sqlc reads the same files as its schema.
- **Jobs:** workers are in `jobs/`.

The codegen tools are `go tool` dependencies of this module, so there's nothing to install.

## Tests

```sh
go test ./...
```

Tests get a disposable Postgres from `dbtest`, with a migrated database for each test. To use your own Postgres instead, set `TEST_DATABASE_URL`.
