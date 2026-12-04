# ProWiki backlog

Tickets are small, vertical slices. `Depends` lists tickets that must be done
first. Milestones match section 13 of the [spec](spec.md).

## M1 Foundation

| ID | Ticket | Done when | Depends |
|---|---|---|---|
| F-01 | Repo layout and tooling | `cmd/prowiki`, `internal/...`, `web/`, Makefile, golangci-lint, `go test` and `npm test` run locally | |
| F-02 | Config and server skeleton | Config from env, `net/http` server, structured logging (`slog`), `/healthz`, `/readyz`, graceful shutdown | F-01 |
| F-03 | Database and migrations | `pgx` pool, `goose` migrations embedded and run at startup, `sqlc` set up, works against local Postgres and Supabase | F-02 |
| F-04 | Container and CI | Multi-stage Dockerfile to distroless static image under 50 MB, docker-compose with Postgres, GitHub Actions for lint, test, build, image | F-03 |
| F-05 | React shell embedded | Vite + React + TS + Tailwind + shadcn/ui app embedded with `go:embed`, app layout with sidebar and top bar, dev proxy | F-02 |
| F-06 | Audit log and service layer pattern | `audit_log` table (monthly partitions), service helper that writes change + audit entry in one transaction | F-03 |
| F-07 | OIDC login | Generic OIDC with PKCE, Entra and Keycloak presets, multiple providers, JIT user creation, Postgres sessions, logout, CSRF | F-03, F-05 |
| F-08 | Group sync and mapping | Groups claim mapping, IdP-to-ProWiki group mapping UI, bootstrap admin from env | F-07 |
| F-09 | API tokens | Create/revoke personal tokens (hashed, scoped), bearer auth on API | F-07 |
| F-10 | OpenAPI and client generation | OpenAPI spec for `/api/v1`, generated TS client used by the frontend | F-05 |
| F-11 | Spaces and space roles | Create space with key and type, members (users/groups) with viewer/editor/admin, space settings UI | F-06, F-08 |
| F-12 | Permission engine | `authz` package, effective access in SQL, permission test matrix in CI | F-11 |

## M2 Product development core

| ID | Ticket | Done when | Depends |
|---|---|---|---|
| P-01 | Page tree | Create, move, reorder pages in a space; tree navigation in sidebar | F-12 |
| P-02 | Rich text editor | TipTap editor with headings, lists, tables, code, callouts, checklists, images, Mermaid; JSON storage | P-01 |
| P-03 | Page versions | Every save is a version; history, diff and restore; edit conflict detection | P-02 |
| P-04 | Page restrictions | View/edit restrictions with inheritance; enforced in tree, search and embeds | P-01, F-12 |
| P-05 | Comments, mentions, watchers | Page and inline comments, @mentions, watch/unwatch | P-02 |
| P-06 | Attachments | Upload to Postgres (optional S3), images in editor, file list per page/item | P-02 |
| P-07 | Templates and page properties | Global and space templates; properties (owner, review date, status, classification) | P-02 |
| P-08 | Item types and custom fields | Item type config per space, field definitions, JSONB validation, shipped templates | F-12 |
| P-09 | Workflows | Statuses, categories, transitions with conditions and post-actions; workflow editor | P-08 |
| P-10 | Items CRUD and detail view | Create/edit items, keys, hierarchy, links, comments, history | P-08, P-09 |
| P-11 | Query language | Parser and SQL translation with permission filtering, used by list and API | P-10 |
| P-12 | List view | Table with filter, sort, inline and bulk edit, saved views | P-11 |
| P-13 | Kanban board | Columns by status, drag to transition, swimlanes, WIP limits, quick filters | P-11 |
| P-14 | Search | Full-text over pages, items, comments; permission filtered; quick-search dialog | P-04, P-10 |
| P-15 | Notifications | In-app inbox, email via SMTP, user settings, digest | P-05, P-10 |
| P-16 | Job queue | Postgres job queue (own, `SKIP LOCKED`) running in the binary; used by webhooks, notifications, recurrences | F-03 |
| P-17 | Automation rules | Trigger/condition/action engine on item events and schedules | P-10, P-16 |
| P-18 | GitLab integration | Connection per space, webhook endpoint with secret, delivery log and replay, key parsing, default rules, GitLab panel on item | P-17 |
| P-19 | Generic webhooks | Inbound with JSON mapping; outbound signed events with retries | P-17 |
| P-20 | Discovery | Idea type and workflow, scoring models (RICE, ICE, custom), compliance screening checklist, promote to epic, portfolio views | P-10, P-12 |
| P-21 | Embeds in pages | Embed item, item query list and board in a page | P-11, P-02 |

## M3 GRC and AI

| ID | Ticket | Done when | Depends |
|---|---|---|---|
| G-01 | Risk matrix config | Configurable matrix size, labels, colors, appetite thresholds | P-08 |
| G-02 | Risk register | Risk type with inherent/residual scoring, treatment, owner, review date; register view and heat maps; org-wide rollup | G-01, P-12 |
| G-03 | Risk acceptance approval | Approval step by role, recorded in audit log | G-02 |
| G-04 | Frameworks import | YAML/CSV import of frameworks and requirements; ship ISO 27001, ISO 27701, GDPR, NIS2 structures (ids and short titles only) | F-12 |
| G-05 | Control catalog | Controls with owner, status, effectiveness, evidence; mapping to requirements and risks | G-04, G-02 |
| G-06 | SoA and coverage reports | Statement of Applicability, coverage and gaps per framework, export | G-05 |
| G-07 | Recurrences engine | Recurring templates with RRULE and lead time, scheduler creating items, history per occurrence | P-16, P-10 |
| G-08 | Annual wheel and calendar | Circular wheel by month with category rings, calendar view, page review dates included | G-07 |
| G-09 | Control tests | Control test frequency generates recurring test items with evidence | G-05, G-07 |
| G-10 | Timeline view | Bars by start/due, grouping, drag to reschedule, dependencies, milestones | P-11 |
| G-11 | Management system templates | ISMS and PIMS space templates: pages, item types (ROPA, DPIA, DSR, breach with 72h deadline, nonconformity, vendor, asset), recurring templates | G-02, G-05, G-07 |
| G-12 | Page approval | Optional approval before publishing a page version (document control) | P-03 |
| G-13 | Tool registry | Go tool registry over the service layer, with read/write classification | P-11 |
| G-14 | MCP server | Streamable HTTP `/mcp`, token auth, tools and resources from registry, admin switch for write tools | G-13, F-09 |
| G-15 | AI provider and Bedrock | `ai.Provider` interface, Bedrock Converse with tool use and streaming, admin config, per-space opt-out | G-13 |
| G-16 | In-app assistant | Chat panel, proposals for write actions with confirm, AI run log, audit source `ai` | G-15 |
| G-17 | Exports | Space export (JSON + attachments), registers to CSV/XLSX | P-10 |

## Later

- Rest of P-09, P-12 and P-13 after the first items PR: transition post-actions (come with automation P-17), saved and shareable views, inline and bulk edit in the list, drag between swimlanes to reassign.
- Item and item-type restrictions (spec 6, "Item visibility") and field-level restrictions.

- Mermaid diagrams and image embeds in the page editor (rest of P-02; images depend on P-06 attachments).

- Generate frontend TypeScript types from `openapi.yaml` (F-10 follow-up; the spec and a route test exist, types are hand-written for now).

- OAuth 2.1 for MCP clients, SCIM provisioning, Graph-based group sync.
- Jira and Confluence importers.
- Outbound GitLab sync (create issues from stories, two-way status).
- GitHub and Azure DevOps integrations.
- Real-time collaborative editing.
- More AI providers (Azure OpenAI, Anthropic API, OpenAI-compatible).
