# ProWiki

Process wiki and work tracker for product development, with a strong focus on
risk, compliance (GRC) and management systems.

- [Specification](docs/spec.md)
- [Architecture decisions](docs/adr/README.md)
- [Backlog](docs/backlog.md)

## Run locally

Requirements: Go 1.26, Node 22, PostgreSQL 15+ (or Docker).

```sh
make dev-db   # Postgres in Docker on localhost:5432 (user/pass/db: prowiki)
make run      # builds the frontend and the binary, starts on :8080
```

Frontend development with hot reload: run `make run` in one terminal and
`cd web && npm run dev` in another, then open http://localhost:5173.

Run everything in containers with `docker compose up --build`.

## Configuration

All configuration is through environment variables.

| Variable | Default | Description |
|---|---|---|
| `PROWIKI_DATABASE_URL` | (required) | PostgreSQL connection string. On Supabase, use the direct or session pooler connection (port 5432), not the transaction pooler. |
| `PROWIKI_DATABASE_SCHEMA` | `prowiki` | Schema for ProWiki tables. Created if missing. |
| `PROWIKI_HTTP_ADDR` | `:8080` | Listen address. |
| `PROWIKI_BASE_URL` | `http://localhost:8080` | Public URL, used for login redirects and links. |
| `PROWIKI_MIGRATE_ON_START` | `true` | Apply database migrations at startup. |
| `PROWIKI_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `PROWIKI_LOG_FORMAT` | `json` | `json` or `text`. |
| `PROWIKI_SHUTDOWN_TIMEOUT` | `15s` | Grace period for in-flight requests on shutdown. |
| `PROWIKI_DEV_MODE` | `false` | Development helpers. Never enable in production. |

Health endpoints: `/healthz` (process is up) and `/readyz` (database reachable).

## Tests

```sh
make test   # Go tests (integration tests use the local Postgres) and frontend tests
make lint
```

Go integration tests run when `PROWIKI_TEST_DATABASE_URL` is set; each test
gets its own temporary schema.

## Layout

| Path | Contents |
|---|---|
| `cmd/prowiki` | Main entry point |
| `internal/config` | Environment configuration |
| `internal/db` | Connection pool, embedded migrations, transactions |
| `internal/audit` | Append-only audit log |
| `internal/server` | HTTP routes and middleware |
| `internal/web` | Embedded frontend (built into `internal/web/dist`) |
| `web` | React + TypeScript frontend (Vite, Tailwind, TanStack) |
