# ProWiki

Process wiki and work tracker for product development, with a strong focus on
risk, compliance (GRC) and management systems.

- [Deployment guide](docs/deployment.md)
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

All configuration is through environment variables. For a production setup,
follow the [deployment guide](docs/deployment.md).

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
| `PROWIKI_DEV_MODE` | `false` | Development helpers, including a password-less sign-in form. Never enable in production. |
| `PROWIKI_BOOTSTRAP_ADMIN_EMAIL` | | This user always gets the admin role at sign-in. Use it to set up a new install. With local accounts, ProWiki creates this user and logs a one-time link to set the password. |
| `PROWIKI_LOCAL_ACCOUNTS` | on when no OIDC provider is set | Email and password sign-in with accounts managed under Administration > Users. |
| `PROWIKI_DEFAULT_ROLE` | `member` | Global role for users created at first sign-in (`member` or `guest`). |
| `PROWIKI_SESSION_TTL` | `8h` | Session lifetime since last activity. |
| `PROWIKI_MEMBERS_CAN_CREATE_SPACES` | `true` | Let users with the member role create spaces (admins always can). |
| `PROWIKI_SMTP_HOST` | (empty) | SMTP server for notification email. Empty turns email off; the in-app inbox still works. |
| `PROWIKI_SMTP_PORT` | `587` (`465` with `tls`) | SMTP port. |
| `PROWIKI_SMTP_TLS` | `starttls` | `starttls`, `tls` (implicit TLS) or `none`. |
| `PROWIKI_SMTP_USERNAME`, `PROWIKI_SMTP_PASSWORD` | (empty) | SMTP login, if the server needs one. |
| `PROWIKI_SMTP_FROM` | (required with a host) | Sender address, e.g. `ProWiki <prowiki@example.com>`. |
| `PROWIKI_DIGEST_HOUR` | `7` | Hour of day (server time zone) when daily digests are sent. |
| `PROWIKI_WEBHOOK_ALLOW_PRIVATE` | `false` | Let outbound webhooks call private and loopback addresses. Off so space admins cannot reach internal services. |
| `PROWIKI_ATTACHMENT_MAX_MB` | `25` | Largest file users can attach to pages and items. |
| `PROWIKI_S3_BUCKET` | | Store attachment content in this S3-compatible bucket instead of Postgres. Files uploaded before stay where they are. |
| `PROWIKI_S3_ENDPOINT` | `https://s3.<region>.amazonaws.com` | Endpoint of the S3-compatible store, e.g. MinIO or Cloudflare R2. |
| `PROWIKI_S3_REGION` | `us-east-1` | Region used for request signing. |
| `PROWIKI_S3_ACCESS_KEY_ID`, `PROWIKI_S3_SECRET_ACCESS_KEY` | (required with a bucket) | Credentials with put, get and delete rights on the bucket. |
| `PROWIKI_S3_PATH_STYLE` | `false` | Use `endpoint/bucket/key` URLs (needed by MinIO and most self-hosted stores). |
| `PROWIKI_S3_PREFIX` | | Prefix for object keys, e.g. `prowiki/`. |
| `PROWIKI_OIDC_PROVIDERS` | | Comma-separated provider ids, e.g. `entra,keycloak`. Each id is configured with the variables below. |

### Identity providers

For each id in `PROWIKI_OIDC_PROVIDERS`, set `PROWIKI_OIDC_<ID>_...`:

| Suffix | Description |
|---|---|
| `TYPE` | `entra`, `keycloak` or `generic`. Defaults to the id. |
| `ISSUER` | Issuer URL. For Keycloak: `https://<host>/realms/<realm>`. |
| `TENANT_ID` | Entra only: sets the issuer to `https://login.microsoftonline.com/<tenant>/v2.0`. |
| `CLIENT_ID`, `CLIENT_SECRET` | Client registered at the IdP. |
| `GROUPS_CLAIM` | Claim holding groups, default `groups`. Dotted paths work, e.g. `realm_access.roles`. |
| `NAME` | Button label on the sign-in page. |
| `SCOPES` | Override requested scopes (default `openid profile email`). |

Register the redirect URI `<PROWIKI_BASE_URL>/auth/callback/<id>` at the IdP.

- **Entra ID:** add a "groups" claim to the ID token (Token configuration > Add groups claim). Group
  values are object ids; map them to ProWiki groups under `/api/v1/admin/group-mappings`. If a user is
  in more than 200 groups Entra leaves the claim out; assign groups to the application instead.
- **Keycloak:** add a "Group Membership" mapper (claim `groups`) to the client, or use
  `realm_access.roles` to map realm roles.

The REST API is described in [internal/server/openapi.yaml](internal/server/openapi.yaml), also served at
`/api/v1/openapi.yaml`. A test checks that every documented operation is served.

The frontend's API types in `web/src/lib/api.gen.ts` are generated from the spec's component schemas by
`internal/apitypes`. After changing a schema, run `npm run gen:types` in `web/`; a Go test fails when the file is out
of date. Response schemas list every property the server writes; mark ones Go omits when empty (`omitempty`) with
`x-optional: true`. Request schemas (`...Input`, `New...`) use `required` as usual.

Health endpoints: `/healthz` (process is up) and `/readyz` (database reachable).

## GitLab integration

1. In a space, open **Settings → GitLab** and connect a GitLab project path
   (for example `acme/webshop`). ProWiki shows a webhook URL and a secret
   token once; copy both.
2. In GitLab, open **Settings → Webhooks** for the project or group, paste
   the URL and the secret token, and enable push, merge request and
   pipeline events.
3. Name branches, MR titles or commit messages with item keys such as
   `SHOP-12`. ProWiki links them to the item, and the default automation
   rules move it to the first in-progress status when a branch or MR is
   opened and to the first done status when the MR merges.

Rules can be changed under **Settings → Automation**. Deliveries and their
results are listed on the GitLab tab and can be replayed. `PROWIKI_BASE_URL`
must be the public URL so the webhook URL is right.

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
| `internal/auth` | OIDC and password sign-in, sessions, API tokens, request authentication |
| `internal/identity` | Users, groups, IdP group mappings |
| `internal/authz` | Permission engine (space roles, SQL filters) |
| `internal/spaces` | Spaces and members |
| `internal/pages` | Wiki pages, versions, restrictions |
| `internal/server` | HTTP routes and middleware |
| `internal/web` | Embedded frontend (built into `internal/web/dist`) |
| `web` | React + TypeScript frontend (Vite, Tailwind, TanStack) |
