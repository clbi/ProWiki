# ProWiki

**One place for the work and the rules around it.** ProWiki brings together your product wiki, your
issue tracker and your risk and compliance work, which are usually spread across Confluence, Jira and
a pile of spreadsheets. It ships as a single Go binary with a Postgres database. You run it yourself,
your data stays yours, and sign-in works with Entra ID, Keycloak or built-in accounts.

![ProWiki home: my open work, upcoming compliance activities and spaces](docs/images/guide/home.png)

## Why teams choose ProWiki

- **Docs and delivery in one tool.** Write specs, policies and runbooks next to the stories that
  implement them. Embed live item lists and boards in pages, so a page never goes stale.
- **Plan from idea to release.** Score ideas with RICE, ICE or your own model, screen them for
  privacy and security impact, then promote the best to epics. Work them through kanban boards,
  backlogs and a timeline with dependencies.
- **Risk and compliance built in, not bolted on.** Keep a risk register with heat maps and appetite,
  map your controls to ISO 27001, ISO 27701, GDPR or NIS2, and get a Statement of Applicability
  that updates itself.
- **Management systems in minutes.** Start an ISMS or a PIMS from a template that already contains
  policies, registers, workflows and an annual wheel of recurring activities.
- **Never miss a review.** The annual wheel collects recurring activities, control tests, page reviews
  and risk reviews, and creates the tasks for you ahead of time.
- **Developers stay in GitLab.** Webhooks and automation rules move stories when branches, merge
  requests and pipelines change. Generic webhooks connect anything else.
- **AI that works for you, on your terms.** Connect your own model (AWS Bedrock, the Claude API,
  Azure OpenAI, OpenAI or a self-hosted OpenAI-compatible server) to an in-app assistant, or let GitHub Copilot and Claude query ProWiki over MCP. Every change is proposed,
  logged and attributed.
- **Fine-grained access.** Roles per space, plus restrictions on single pages, items, item types and
  even individual fields.

| | |
|---|---|
| ![Wiki page with a Mermaid diagram, callout and live item list](docs/images/guide/page.png) | ![Kanban board](docs/images/guide/board.png) |
| ![Risk register with inherent and residual heat maps](docs/images/guide/risks.png) | ![Annual wheel of recurring compliance work](docs/images/guide/wheel.png) |

## Features

| Area | What you get |
|---|---|
| Wiki | Page tree, rich text editor with live co-editing (shared cursors), tables, checklists, callouts, images and Mermaid diagrams, page templates, versions with diff and restore, inline comments, @mentions, watchers, page properties (owner, status, classification, review date), approval workflow, page restrictions |
| Work tracking | Item types with custom fields, configurable workflows, list with a query language, kanban board with swimlanes and WIP limits, saved views, bulk edit, links and hierarchy, attachments, history |
| Discovery | Idea type with RICE, ICE, value/effort or weighted scoring, ranked list, matrix and funnel, screening questions that create DPIA tasks, promote to epic |
| Planning | Timeline across spaces with drag to reschedule, milestones and dependency lines |
| Risk | One risk matrix for the organisation, inherent and residual scoring, treatment, acceptance with approval above appetite, register and heat maps |
| Compliance | Framework library (ISO 27001, ISO 27701, GDPR, NIS2) or your own import, controls with owners, tests and evidence, Statement of Applicability, coverage |
| Management systems | ISMS and PIMS templates, annual wheel, recurring work with lead time, control tests scheduled automatically |
| Integrations | Issue sync to GitLab, GitHub and Azure DevOps, import from Jira and Confluence (Cloud and Data Center), GitLab webhooks, generic inbound and outbound webhooks, automation rules, Excel and CSV exports, full space export |
| AI | In-app assistant on AWS Bedrock, the Claude API, Azure OpenAI, OpenAI or an OpenAI-compatible server, with proposals you confirm, MCP server with OAuth sign-in for Copilot, Claude and other clients, per-space opt-out, run log |
| Platform | Single binary with the frontend embedded, Postgres (Supabase works), OIDC with Entra ID and Keycloak, SCIM provisioning, local accounts, API tokens, OpenAPI spec, audit log, scheduled encrypted backups with a restore command |

## User guide

Step-by-step guides with screenshots are in [docs/guide](docs/guide/README.md).

## Documentation

- [User guide](docs/guide/README.md)
- [Deployment guide](docs/deployment.md)
- [Backups and restore](docs/backup.md)
- [Connecting AI assistants (MCP)](docs/mcp.md)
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

Configuration is through environment variables. Superadmins can also change
the role of new users, session length, attachment limit, email (SMTP), digest
hour, AI API keys, password sign-in, identity providers (Entra ID, Keycloak) and
attachment storage (Postgres, a server folder, S3 or SharePoint/OneDrive) in the app under Administration > System settings; a
variable that is set always wins and shows as locked there. For a production
setup, follow the [deployment guide](docs/deployment.md).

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
| `PROWIKI_BOOTSTRAP_ADMIN_EMAIL` | | This user always gets the superadmin role at sign-in. Use it to set up a new install. With local accounts, ProWiki creates this user and logs a one-time link to set the password. |
| `PROWIKI_LOCAL_ACCOUNTS` | on when no OIDC provider is set | Email and password sign-in with accounts managed under Administration > Users. |
| `PROWIKI_DEFAULT_ROLE` | `member` | Global role for users created at first sign-in (`member` or `guest`). |
| `PROWIKI_SESSION_TTL` | `8h` | Session lifetime since last activity. |
| `PROWIKI_MEMBERS_CAN_CREATE_SPACES` | `true` | Let users with the member role create spaces (admins always can). |
| `PROWIKI_DISABLED_SPACE_TYPES` | | Comma-separated space types (for example `support,crm`) that only superadmins may create. Existing spaces keep working. |
| `PROWIKI_SMTP_HOST` | (empty) | SMTP server for notification email. Empty turns email off; the in-app inbox still works. |
| `PROWIKI_SMTP_PORT` | `587` (`465` with `tls`) | SMTP port. |
| `PROWIKI_SMTP_TLS` | `starttls` | `starttls`, `tls` (implicit TLS) or `none`. |
| `PROWIKI_SMTP_USERNAME`, `PROWIKI_SMTP_PASSWORD` | (empty) | SMTP login, if the server needs one. |
| `PROWIKI_SMTP_FROM` | (required with a host) | Sender address, e.g. `ProWiki <prowiki@example.com>`. |
| `PROWIKI_APP_NAME` | `ProWiki` | Name shown in the top left corner, on the sign-in page and in the browser tab. Also settable under System settings. |
| `PROWIKI_LOGO_FILE` | (default logo) | Path to a PNG, JPEG, GIF, WebP or SVG logo of at most 512 KB. Also settable under System settings. |
| `PROWIKI_DIGEST_HOUR` | `7` | Hour of day (server time zone) when daily digests are sent. |
| `PROWIKI_SECURITY_ALERT_THRESHOLD` | `20` | Suspicious events (attacks, odd uploads, failed sign-ins) from one address that alert superadmins; `0` turns alerts off. Also settable in the security view. |
| `PROWIKI_SECURITY_ALERT_WINDOW_MINUTES` | `10` | The time window for the alert threshold. |
| `PROWIKI_SECURITY_AUTO_BLOCK` | `false` | Block an address automatically when it raises an alert. Signed-in superadmins are never blocked. |
| `PROWIKI_SECURITY_BLOCK_MINUTES` | `60` | How long automatic blocks last. |
| `PROWIKI_SECRET_KEY` | | Passphrase that encrypts stored access tokens, such as for issue sync, and passwords and API keys saved under System settings. Required to connect GitLab, GitHub or Azure DevOps projects. Keep it stable: changing it makes stored tokens unreadable. |
| `PROWIKI_WEBHOOK_ALLOW_PRIVATE` | `false` | Let outbound webhooks call private and loopback addresses. Off so space admins cannot reach internal services. |
| `PROWIKI_ATTACHMENT_MAX_MB` | `25` | Largest file users can attach to pages and items. |
| `PROWIKI_ATTACHMENT_STORAGE` | `s3` with a bucket, else `db` | Where new attachments go: `db`, `local`, `s3` or `sharepoint`. Files uploaded before stay where they are; move them with `prowiki storage migrate`. |
| `PROWIKI_STORAGE_DIR` | | Folder on the server for the `local` storage, shared by every replica. |
| `PROWIKI_SHAREPOINT_SITE_URL` | | SharePoint site for the `sharepoint` storage, e.g. `https://contoso.sharepoint.com/sites/ProWiki`. |
| `PROWIKI_SHAREPOINT_LIBRARY`, `PROWIKI_SHAREPOINT_FOLDER` | default library, `ProWiki` | Document library and folder for the files. |
| `PROWIKI_SHAREPOINT_DRIVE_ID` | | A drive id instead of site and library, such as a user's OneDrive. |
| `PROWIKI_SHAREPOINT_TENANT_ID`, `PROWIKI_SHAREPOINT_CLIENT_ID`, `PROWIKI_SHAREPOINT_CLIENT_SECRET` | | Entra app registration with `Sites.Selected` or `Sites.ReadWrite.All`. Or set `PROWIKI_SHAREPOINT_PROVIDER` to an Entra identity provider's id to use its credentials. |
| `PROWIKI_BACKUP_TARGET` | | Turns on encrypted backups to `local`, `s3` or `sharepoint` (that storage's settings). With `PROWIKI_BACKUP_PASSPHRASE` (16+ characters), `PROWIKI_BACKUP_SCHEDULE` (`daily` or a weekday), `PROWIKI_BACKUP_HOUR` (UTC, `2`) and `PROWIKI_BACKUP_KEEP` (`14`). Usually set in the app instead; see [Backups](docs/backup.md). |
| `PROWIKI_S3_BUCKET` | | S3-compatible bucket for the `s3` storage. Files uploaded before stay where they are. |
| `PROWIKI_S3_ENDPOINT` | `https://s3.<region>.amazonaws.com` | Endpoint of the S3-compatible store, e.g. MinIO or Cloudflare R2. |
| `PROWIKI_S3_REGION` | `us-east-1` | Region used for request signing. |
| `PROWIKI_S3_ACCESS_KEY_ID`, `PROWIKI_S3_SECRET_ACCESS_KEY` | (required with a bucket) | Credentials with put, get and delete rights on the bucket. |
| `PROWIKI_S3_PATH_STYLE` | `false` | Use `endpoint/bucket/key` URLs (needed by MinIO and most self-hosted stores). |
| `PROWIKI_S3_PREFIX` | | Prefix for object keys, e.g. `prowiki/`. |
| `PROWIKI_ANTHROPIC_API_KEY` | (falls back to `ANTHROPIC_API_KEY`) | Key for the assistant when the provider is the Claude API. |
| `PROWIKI_OPENAI_API_KEY` | (falls back to `OPENAI_API_KEY`) | Key for OpenAI, or for an OpenAI-compatible server that needs one. |
| `PROWIKI_AZURE_OPENAI_API_KEY` | (falls back to `AZURE_OPENAI_API_KEY`) | Key for an Azure OpenAI resource. |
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
| `GRAPH_SYNC` | Entra only: `true` syncs mapped group members from Microsoft Graph hourly and on group overage. Needs the `GroupMember.Read.All` application permission. |
| `TRUST_EMAIL` | `true` treats the email in a token without an `email_verified` claim as verified. Defaults to `true` for Entra (which leaves the claim out but only issues addresses its admins manage) and `false` otherwise. For Entra, the optional `xms_edov` claim decides when the token carries it, and guest accounts without it never count as verified, so add `xms_edov` to the app's token configuration if guests must link to existing users. Leave it off when users can change their own email at the provider, as in Keycloak by default. |
| `NAME` | Button label on the sign-in page. |
| `SCOPES` | Override requested scopes (default `openid profile email`). |

Register the redirect URI `<PROWIKI_BASE_URL>/auth/callback/<id>` at the IdP.

A first sign-in through a provider connects to an existing user with the same email (for example one made by SCIM, an invite or a local account) only when the email is verified and that user does not already sign in through another provider. A first sign-in with an unverified email is refused, and only a verified email matches `PROWIKI_BOOTSTRAP_ADMIN_EMAIL`. This stops someone who can choose their email at one provider from taking over another user's account.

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
