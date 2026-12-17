# frontend

An example gopg app with a server-rendered frontend: [templ](https://templ.guide) components, [htmx](https://htmx.org) swapping in the fragments the handlers return, and [Tailwind CSS](https://tailwindcss.com) built by gopg's `tailwind` command, over [sqlc](https://sqlc.dev) queries on Postgres.

Needs Go 1.26. That's all: in local development the server runs its own Postgres, and `go generate` downloads Tailwind's standalone CLI, so there's no Node either.

## Run locally

```sh
go run ./cmd/frontendserver
open http://localhost:7880/
```

On the first run it downloads Postgres and starts it, with the data in `.pgdata`.

- **Connect:** `psql postgres://postgres:postgres@localhost:5440/frontend`
- **Hot reload:** run `go run ./cmd/devdb` in another terminal so the database isn't restarted with the server.
- **Start afresh:** stop the server and delete `.pgdata`.
- **Your own Postgres:** set `DATABASE_URL`, in the environment or in `.env`, and the dev database isn't started.
- **Settings:** copy `.env.example` to `.env` for the ports, log format and database settings you can change.

## Build for production

```sh
go build -tags prod -o frontendserver ./cmd/frontendserver
DATABASE_URL=postgres://user:pass@host:5432/frontend ./frontendserver
```

## Changing the code

- **Pages:** edit `app/*.templ` and run `go generate`. It compiles them to `*_templ.go` and rebuilds `app/static/styles.css` with the Tailwind classes they use.
- **Queries:** edit `queries/*.sql` and run `go generate`; the Go code goes in `model/`.
- **Schema:** add `migrations/NNNN_name.sql`, numbered on from the last with no gaps.
- **Tailwind version:** `go tool tailwind -version vX.Y.Z ...` in `gen.go` uses another release; commit the `tailwind.sum` it writes.

Cross-site POSTs and DELETEs are refused with `http.CrossOriginProtection`, so the forms need no CSRF tokens.
