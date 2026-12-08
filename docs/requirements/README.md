# ProWiki requirements (Given / When / Then)

This folder is the requirements specification for ProWiki, written as
behaviour scenarios in Gherkin style (Given / When / Then). It describes what
the application does **today**, derived from the code, the
[specification](../spec.md), the [ADRs](../adr), the [user guide](../guide)
and the [deployment guide](../deployment.md).

The spec explains *why* and the intended scope; these scenarios state the
observable behaviour that must hold, so they can be used for acceptance
testing, regression checks and onboarding.

## Files

| File | Area |
|---|---|
| [01-identity-and-access.md](01-identity-and-access.md) | Sign-in (OIDC, local accounts), sessions, roles incl. superadmin, users, groups, SCIM, Graph sync, API tokens |
| [02-system-settings.md](02-system-settings.md) | In-app system settings vs environment variables, secrets |
| [03-spaces.md](03-spaces.md) | Spaces, space types, members, archive and delete, export, AI opt-out |
| [04-pages.md](04-pages.md) | Page tree, editor, co-editing, embeds, charts, versions, comments, labels, properties, reviews, approval, templates, restrictions |
| [05-items-and-work.md](05-items-and-work.md) | Items, item types, custom fields, workflows, query language, list, bulk edit, saved views, board, timeline, restrictions |
| [06-discovery.md](06-discovery.md) | Ideas, scoring, screening, promotion, portfolio views |
| [07-search-notifications-activity.md](07-search-notifications-activity.md) | Search, watchers, mentions, notifications, digest, home page, activity feed |
| [08-automation-and-integrations.md](08-automation-and-integrations.md) | Automation rules, GitLab webhooks, issue sync (GitLab, GitHub, Azure DevOps), inbound and outbound webhooks, REST API, exports |
| [09-risks.md](09-risks.md) | Risk matrix, risk register, assessment, acceptance |
| [10-controls-and-compliance.md](10-controls-and-compliance.md) | Frameworks, controls, control tests, Statement of Applicability |
| [11-management-systems.md](11-management-systems.md) | ISMS/PIMS templates, registers (ROPA, DPIA, breaches), reporting, recurring work, annual wheel |
| [12-support.md](12-support.md) | Support spaces: mailboxes, tickets, replies, FAQ, AI drafts |
| [13-contracts-and-vendors.md](13-contracts-and-vendors.md) | Contract register, reminders and renewal, vendor management |
| [14-crm.md](14-crm.md) | Sales CRM: access, pipeline, deals, organizations, contacts, activities, stages |
| [15-ai-and-mcp.md](15-ai-and-mcp.md) | In-app assistant, AI providers, MCP server, OAuth for MCP clients |
| [16-imports.md](16-imports.md) | Jira and Confluence import |
| [17-platform-and-operations.md](17-platform-and-operations.md) | Audit log, mobile, deployment, health, security, non-functional requirements |

## Conventions

- Each scenario has a stable id tag such as `@AUTH-012`. Ids are never reused;
  when a requirement is dropped, mark it `@retired` instead of deleting the id.
- Scenarios are grouped under a `Feature` with a short user story.
- Roles used in the scenarios:
  - **superadmin**: global role above admin; system settings, AI settings, CRM access.
  - **admin**: manages every space, users and groups.
  - **member**: signed-in user who may create spaces (if allowed).
  - **guest**: sees only spaces they are added to.
  - **space viewer / editor / admin**: role within one space.
- "the user can see" always means after every permission rule (space role,
  page, item, item type and field restrictions, AI opt-out) has been applied.
- Status tags:
  - no tag: implemented and expected to pass.
  - `@in-progress`: being changed right now; the scenario describes the
    current behaviour and a note says what is changing.
  - `@planned`: in the spec or backlog but not yet built.

## Work in progress (December 2026)

These areas were being changed when this specification was written. Their
scenarios describe the behaviour on `main` and must be updated when the work
lands:

- **CRM as a space type**: the sales CRM is moving from a separate module
  with its own CRM roles to a space type ([14-crm.md](14-crm.md)).
- **Theming and branding**: organisation logo, colours and name in the UI
  ([02-system-settings.md](02-system-settings.md), section *Branding*).
- **Security log**: a log of security events such as sign-ins and failed
  attempts ([17-platform-and-operations.md](17-platform-and-operations.md),
  section *Security log*).

## Keeping this up to date

When a pull request changes behaviour, update or add the matching scenarios in
the same pull request. New modules get a new numbered file and a line in the
table above.
