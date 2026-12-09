# ProWiki specification

Status: draft v0.1 (2026-12-04)

## 1. Purpose

ProWiki replaces Jira and Confluence for product development, with a clear
focus on risk, compliance and other management processes. Product managers
work with ideas, epics and high-level stories in ProWiki. Developers keep
working in GitLab, and GitLab events move work forward in ProWiki
automatically.

ProWiki is one product where documentation (pages) and work (items) live
side by side, share the same permission model, and link to each other.

## 2. Goals and non-goals

### Goals

- Wiki with page tree, rich text, versions, templates and page-level
  permissions, comparable to Confluence.
- Work tracking with configurable item types and workflows, kanban boards,
  lists and timelines, comparable to Jira for product management work.
- Discovery: capture and evaluate ideas before they become delivery work.
- GRC: risk register, control catalog, framework mapping, management system
  support (ISMS, PIMS) that is extensible to other standards.
- Annual wheel: recurring work (reviews, audits, tests) generated on a
  schedule and shown on a yearly wheel and calendar.
- Integrations: inbound webhooks from GitLab (and generic webhooks) that move
  items through workflows.
- AI: bring your own model (AWS Bedrock first) to act in the system, and an
  MCP server so assistants such as GitHub Copilot can query and update
  ProWiki.
- Operations: one small container with one Go binary; PostgreSQL as the only
  dependency, compatible with managed Postgres such as Supabase.
- Authentication with Microsoft Entra ID and Keycloak (OIDC).

### Non-goals (for now)

- Multiple organizations (tenants) in one installation. One install serves one
  organization.
- Languages other than English in the UI.
- Replacing GitLab for code, merge requests or CI.
- Native mobile apps (the web UI must work well on tablets and phones).

## 3. Users and roles

| Persona | Main use |
|---|---|
| Product manager | Ideas, roadmap, epics, stories, timelines, specs in pages |
| Developer | Works in GitLab; reads specs, sees linked stories; rarely edits in ProWiki |
| Risk / compliance owner | Risk register, controls, evidence, annual wheel, audits |
| Process owner | Process pages, policies, recurring tasks |
| Manager / auditor | Read access, reports, Statement of Applicability, review status |
| Administrator | Users, groups, identity providers, integrations, AI settings |

## 4. Core concepts

### 4.1 Organization, users and groups

- Single organization per installation, with global settings.
- Users are created on first OIDC login (just-in-time) or invited.
- Groups are local, or synchronized from IdP group/role claims (Entra groups,
  Keycloak roles/groups) through configurable claim mappings.
- Global roles: `admin`, `member`, `guest` (guests only see what is shared
  with them explicitly).

### 4.2 Spaces

A space is the container for pages and items, equivalent to a Jira project
plus a Confluence space. Each space has:

- A key (e.g. `PAY`) used in item keys (`PAY-123`).
- A type that decides defaults: `product`, `management-system`, `team`,
  `general`. The type only sets up templates and default item types; any space
  can use any feature.
- Members with space roles: `viewer`, `editor`, `admin`.
- A page tree, item types, workflows, boards and views.

### 4.3 Pages

- Hierarchical page tree per space; pages can be moved and reordered.
- Rich text editor (block-based) with headings, tables, code, callouts,
  checklists, images, attachments, diagrams (Mermaid), and embeds of items,
  item lists (queries), charts of queried items (bar, donut, table, number,
  created vs resolved), risk matrices and boards.
- Every save creates a version; diff and restore between versions.
- Comments (inline and page-level), mentions, watchers.
- Templates per space and global (e.g. policy, procedure, spec, ADR,
  meeting notes, management review).
- Page properties (metadata such as owner, review date, classification,
  status) usable in queries and the annual wheel ("review this policy every
  12 months").
- Labels: free-form lowercase tags, shared with items (autocomplete from
  labels in use). Labels are metadata: changing them does not create a version.
- Optional approval: a page can require approval to publish a new version
  (document control for ISO management systems).
- Page-level restrictions, see section 6.

### 4.4 Items

Everything that moves through a workflow is an item: ideas, epics, stories,
tasks, bugs, risks, control tests, incidents, nonconformities, audit findings,
recurring tasks. One model gives one engine for boards, timelines,
notifications, permissions, webhooks and AI.

Each item has:

- Key, title, description (same rich text as pages), type, status, assignee,
  reporter, priority, labels, due date, start date, estimate.
- Custom fields defined per item type (text, number, select, multi-select,
  user, date, URL, rating, formula).
- Links to other items with typed relations (`parent of`, `blocks`,
  `relates to`, `mitigates`, `implements`, `evidence for`, `duplicates`).
- Links to pages and to external objects (GitLab issues, MRs, branches,
  pipelines).
- Comments, attachments, watchers, full change history.

Hierarchy: `initiative > epic > story > task` is the default for product
spaces, configurable per space.

### 4.5 Workflows

- A workflow is a set of statuses (each in a category: `todo`,
  `in_progress`, `done`) and allowed transitions.
- Transitions can have conditions (role, required fields), validators and
  post-actions (set field, assign, notify, call webhook).
- Each item type in a space maps to one workflow. Workflows can be shared
  between spaces.
- Automation rules: "when X happens, if condition, do Y". Triggers include
  item events, schedules and inbound webhooks (section 7).

### 4.6 Views

- **Board (kanban):** columns by status (or any select field), swimlanes by
  assignee, epic or field, drag and drop to transition, WIP limits, quick
  filters.
- **List:** sortable, filterable table with inline editing and bulk edit.
- **Timeline:** items with start/due dates as bars, grouped by epic, space or
  field; drag to reschedule; dependencies drawn from `blocks` links;
  milestones.
- **Calendar and annual wheel:** see section 5.4.
- Saved views and filters, shareable by link, embeddable in pages.
- A simple query language (e.g. `type = story AND status != done AND
  label = gdpr`) shared by the UI, API, MCP and AI.

## 5. Product development and GRC features

### 5.1 Discovery (early-phase ideas)

- Ideas live in ideas spaces (space type `ideas`); membership decides who
  takes part. Approved ideas are promoted into a product space.
- Idea item type with a discovery workflow: `new > evaluating > validated >
  approved > promoted` (or `rejected` / `parked`).
- Configurable scoring models: RICE, ICE, value vs effort, or custom weighted
  criteria. Scores are calculated fields and can be used to rank.
- Evidence: link customer feedback, research pages and experiments to the
  idea.
- Risk and compliance screening: checklist on the idea (personal data?
  security impact? regulatory scope?) that can create linked risks or a DPIA
  task automatically.
- Promote an approved idea to an epic in a product space (keeps links and history).
- Idea portfolio views: matrix (value vs effort), ranked list, funnel.

### 5.2 Risk register

- Risk item type with: description, category, risk owner, affected assets or
  processes, threat and vulnerability, likelihood, impact, inherent score,
  treatment decision (`mitigate`, `accept`, `transfer`, `avoid`), linked
  controls, residual likelihood/impact/score, review date.
- Configurable risk matrix (e.g. 4x4 or 5x5) with labels and colors, and
  configurable appetite thresholds.
- Heat map views (inherent vs residual), trend over time, risks per asset.
- Risk acceptance requires approval by a role and is recorded in the audit
  log.
- Risks can live in any space (product risks next to the product, enterprise
  risks in the ISMS space) and roll up into one organization register.

### 5.3 Control catalog and frameworks

- **Frameworks** hold requirements (e.g. ISO/IEC 27001 Annex A, ISO/IEC
  27701, GDPR articles, NIS2, SOC 2, internal policies). Frameworks are
  imported as data files (YAML/CSV). ProWiki ships framework structures with
  identifiers and short titles only; licensed standard text is not bundled
  and can be added by the customer.
- **Controls** are the organization's own controls, with owner, description,
  implementation status, effectiveness, test frequency and evidence.
- Many-to-many mapping between controls and requirements across frameworks
  ("one control satisfies ISO 27001 A.5.15 and NIS2 Art. 21(2)(i)").
- Controls link to risks (`mitigates`) and to pages (policies, procedures).
- Control tests are recurring items generated by the annual wheel; results
  and evidence attach to the test item.
- Reports: Statement of Applicability, coverage per framework, gaps, overdue
  tests.

### 5.4 Annual wheel (årshjul) and recurring work

- Recurring templates: an item template plus a schedule (iCalendar RRULE,
  e.g. "every year in March", "quarterly on the first Monday"), lead time
  (create N days before due) and owner.
- A scheduler creates items ahead of time and links them to their template,
  so history per occurrence is kept.
- Page reviews (from page properties) and control tests feed the same engine.
- Views: circular annual wheel by month with categories as rings, calendar,
  and timeline.
- Typical content: management review, internal audit, risk assessment cycle,
  access reviews, policy reviews, DPIA reviews, BCP tests, training.

### 5.5 Management systems (ISMS, PIMS and others)

A management system is a space of type `management-system`, created from a
template. Templates are data and can be added for any standard (ISO 9001,
ISO 14001, ISO 22301, ISO 42001). Shipped templates:

- **ISMS (ISO/IEC 27001):** scope, context, policies, roles, risk method,
  Statement of Applicability, internal audit, management review,
  nonconformities and corrective actions, objectives and metrics.
- **PIMS (ISO/IEC 27701 and GDPR):** record of processing activities (ROPA)
  as a structured register, legal basis, data categories, recipients,
  retention, transfers; DPIA workflow; data subject request workflow;
  personal data breach workflow with 72-hour deadline tracking; processor
  and vendor register.

Structured registers (ROPA, assets, vendors) are item types with custom
fields, so they get list views, history, permissions and links for free.

**Reporting:** an item type can be reportable, such as security incidents
(ISMS) and personal data breaches (PIMS). Every member, not guests, can
report one in a simple form without access to the space, and follows the
status of their own reports. The type's notify group (or the space admins)
is told at once and watches the item.

## 6. Permissions

Modeled after Confluence, with one model for pages and items.

- **Global:** admins can do everything; members can create spaces (setting);
  guests only see what is shared with them.
- **Space:** users and groups get a space role (`viewer`, `editor`, `admin`).
  Space admins manage members, workflows, item types and templates.
- **Denied groups:** space admins can deny groups access to a space. A deny
  wins over every grant, direct or through another group, everywhere the
  space is reached (pages, items, search, activity, notifications, exports,
  AI and MCP). Global admins and superadmins are not affected, and a space
  admin cannot deny a group they belong to.
- **Page restrictions:** a page can restrict view and/or edit to specific
  users and groups. Restrictions are inherited by child pages and can only
  narrow access, never widen it beyond the space.
- **Item visibility:** items follow the space; an item type or a single item
  can be restricted (e.g. incidents or HR-related risks visible to a group
  only).
- **Field-level:** sensitive custom fields can be limited to a group.
- **Enforcement:** checks happen in the service layer, so the UI, REST API,
  MCP, AI and search all apply the same rules. Search results and
  embedded queries never leak restricted content.
- **API tokens** act as the user who created them, optionally with reduced
  scope (read-only, specific spaces).

## 7. Integrations

### 7.1 GitLab

- Per-space GitLab connection: GitLab URL, project or group, webhook secret,
  optional access token for outbound calls.
- Inbound webhook endpoint per connection, verifying `X-Gitlab-Token`.
- Item references are detected in branch names, MR titles/descriptions and
  commit messages (`PAY-123`).
- Default rules (editable):
  - Branch or MR opened that references an item: link it, move to
    `In progress`.
  - MR merged: move to `In review` or `Done` (configurable per workflow).
  - Pipeline failed on a linked MR: comment and notify the assignee.
  - Release or tag: mark linked items as released and add release info.
- Item pages show linked GitLab issues, MRs, pipeline status and deployments.
- Optional outbound: create a GitLab issue from a story, keep title and
  status in sync.
- All webhook deliveries are stored with payload and outcome for debugging
  and replay.

### 7.2 Generic webhooks

- Inbound: named endpoints with a secret; a rule maps JSON payload fields to
  an item (by key or field match) and an action (transition, set field,
  comment, create item).
- Outbound: subscribe URLs to events (item created, transitioned, page
  published, risk accepted) with signed payloads and retries.

### 7.3 REST API

- Every UI action is available through a versioned REST API (`/api/v1`)
  described with OpenAPI. The React app uses the same API.

## 8. AI

### 8.1 In-app assistant (bring your own model)

- Provider abstraction with four providers: AWS Bedrock (Converse API with
  tool use; region, model ID and the AWS credential chain), the Claude API
  (official Anthropic SDK), OpenAI or any OpenAI-compatible server (Chat
  Completions), and Azure OpenAI (v1 API, deployment name as the model). API
  keys come from the environment, never from settings. Claude's reasoning
  blocks travel with the conversation so tool use works with thinking on.
- The assistant can use tools that map to the service layer: search, read
  pages and items, create and update items, transition, link, summarize,
  draft pages from templates, suggest risks for an idea, suggest control
  mappings.
- The assistant always acts as the current user and is limited by that
  user's permissions.
- Write actions are shown as a proposal for the user to confirm, unless an
  admin allows auto-apply for specific actions.
- Every AI action is recorded in the audit log, marked as AI-initiated.
- AI can be disabled globally or per space (e.g. for sensitive spaces).

### 8.2 MCP server

- ProWiki exposes an MCP server over Streamable HTTP at `/mcp`.
- Authentication with personal API tokens (bearer) first; OAuth 2.1
  authorization flow later so clients such as VS Code Copilot can sign in
  through the IdP.
- Tools: `search`, `get_page`, `get_item`, `query_items`, `count_items`,
  `create_item`, `update_item`, `transition_item`, `add_comment`, `link_items`,
  `create_page`, `update_page`, `list_risks`, `list_controls`, plus risk
  assessment and acceptance, controls, frameworks and the SoA, page approvals,
  the annual wheel and (for members of CRM spaces) the sales CRM; see
  `docs/mcp.md`. Write tools can be turned off by an admin, or limited to
  members of chosen groups.
- Resources: spaces, pages and items addressable by URI.
- Same permission checks and audit logging as the REST API.

## 9. Search and notifications

- Full-text search across pages, items and comments using PostgreSQL full
  text search, filtered by permissions.
- Filter search by label: every visible page and item with a label, with or
  without search words.
- Notifications: in-app inbox and email (SMTP), with per-user settings;
  daily digest option. Optional Teams/Slack webhooks later.

## 10. Audit and compliance of the tool itself

- Append-only audit log for all changes: who, when, what, before/after,
  source (UI, API, webhook, MCP, AI).
- Page and item history kept indefinitely by default; retention configurable.
- Data export of a whole space (JSON plus attachments) and of registers
  (CSV, XLSX).
- Personal data in ProWiki is minimal; user deletion anonymizes history.

## 11. Architecture overview

```
               +------------------------------+
 Browser ----> |  Go binary (single process)  |
 (React SPA)   |  - static SPA (go:embed)     |
 Copilot ----> |  - REST API /api/v1          |
 (MCP)         |  - MCP server /mcp           | ---> AWS Bedrock
 GitLab -----> |  - webhooks /hooks/...       | ---> GitLab API
               |  - OIDC login                | ---> Entra ID / Keycloak
               |  - background jobs           | ---> SMTP
               +--------------+---------------+
                              |
                        PostgreSQL 15+
                 (self-hosted, RDS, Supabase)
```

- Language: Go. Router: standard library `net/http`. DB: `pgx` with `sqlc`
  generated queries. Migrations embedded and run at startup.
- Frontend: React + TypeScript + Vite, built into the binary.
- Attachments: stored in Postgres by default (simple, one dependency), with
  optional S3-compatible storage for larger installs.
- Background jobs (recurring items, webhook processing, notifications, AI
  runs) in a Postgres-backed job queue, so no Redis or broker is needed.
- Container: static binary in a distroless or scratch image, target under
  50 MB, runs as non-root, configured by environment variables, with
  `/healthz` and `/readyz` endpoints and Prometheus metrics.
- Horizontal scaling: multiple replicas can run against the same database;
  job queue and scheduler use database locks.

See the ADRs in [docs/adr](adr) for the reasoning behind each choice.

## 12. Data model (first cut)

| Table | Purpose |
|---|---|
| `users`, `groups`, `group_members` | Identity and group sync |
| `identity_providers` | OIDC configuration (Entra, Keycloak) |
| `sessions`, `api_tokens` | Browser sessions, personal tokens |
| `spaces`, `space_members` | Spaces and space roles (user or group) |
| `pages`, `page_versions` | Page tree and immutable versions |
| `page_restrictions` | View/edit restrictions per page |
| `item_types`, `field_definitions` | Item types and custom field schema |
| `workflows`, `statuses`, `transitions` | Workflow definitions |
| `items`, `item_history` | Items (custom fields as JSONB) and changes |
| `item_links`, `external_links` | Item relations and GitLab/other links |
| `comments`, `attachments`, `watchers` | Shared by pages and items |
| `views` | Saved boards, lists, timelines and filters |
| `risk_matrices` | Matrix size, labels, thresholds |
| `frameworks`, `requirements` | Imported frameworks |
| `controls`, `control_requirements` | Controls and framework mapping |
| `recurrences` | Recurring templates and schedules |
| `automation_rules` | Triggers, conditions and actions |
| `integrations`, `webhook_deliveries` | GitLab/generic webhooks and log |
| `ai_providers`, `ai_runs` | AI configuration and run log |
| `notifications` | In-app inbox |
| `audit_log` | Append-only audit trail |
| `jobs` | Background job queue |

Risks, ideas, controls tests, incidents and ROPA entries are item types
with specific field definitions; risks additionally use `risk_matrices` for
scoring. Controls are their own table because they are a catalog, not work.

## 13. Delivery plan

| Milestone | Content |
|---|---|
| M1 Foundation | Go server, migrations, OIDC (Entra, Keycloak), users/groups, spaces, permission engine, container, CI, React shell |
| M2 Product development core | Pages and versions, page restrictions, items, workflows, board, list, GitLab webhooks, discovery |
| M3 GRC and AI | Risk register, control catalog, frameworks, annual wheel, timelines, management system templates, MCP server, Bedrock assistant |

The detailed backlog is in [docs/backlog.md](backlog.md).
The behaviour of the application as Given/When/Then scenarios is in
[docs/requirements](requirements/README.md).

## 14. Open questions

1. Licensing and distribution: open source, source-available or closed?
2. Should GitLab issues ever be the source of truth for stories, or only
   tasks below stories?
3. Migration tooling from Jira and Confluence (import of spaces and issues):
   needed in the first version or later?
4. Which frameworks should be shipped first beyond ISO 27001, ISO 27701,
   GDPR and NIS2?
