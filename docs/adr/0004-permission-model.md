# 0004: Confluence-style permission model in the service layer

Status: accepted (2026-12-04)

## Context
Permissions must be set per space (project) and per page, like Confluence,
and must apply equally to the UI, API, search, MCP and AI.

## Decision
- Global roles: superadmin, admin, member, guest. Admins manage every
  space, users and groups. Superadmins are admins who also change system
  settings (sign-in, email, AI, SCIM, Graph sync) and alone grant or remove
  the superadmin role (added 2026-12-05, see below).
- Space roles granted to users or groups: viewer, editor, admin.
- Page restrictions (view, edit) to users and groups. Restrictions are
  inherited down the page tree and only narrow access.
- Items follow their space; item types and single items can be restricted
  to groups. Sensitive fields can be limited to groups.
- All checks live in one Go package (`authz`) called by the service layer.
  Handlers never query data without going through it.
- For lists and search, permissions are applied in SQL (a precomputed
  `effective_access` view or table per page) so restricted content is never
  loaded or counted.

## Consequences
- One place to test permissions thoroughly; a permission test matrix is part
  of CI.
- Page moves and restriction changes must update effective access; this is
  done in the same transaction.

## Addendum 2026-12-05: superadmin

Settings that used to need environment variables can be changed in the app
(Administration > System settings). These change how everyone signs in and
where data goes, so they need a role above admin. Existing admins became
superadmins in the migration, and the bootstrap admin is always a superadmin.
An admin cannot change a superadmin's role, status or password, and the last
active superadmin cannot be demoted.

## Addendum 2026-12-07: items.Caller

For items, the service-layer entry point is `items.As(principal)`. Its
`Open` hides items the caller may not see (not found), and the returned
`items.Opened` checks edit rights, type restrictions and restricted fields
on every change. REST handlers are thin adapters over it. The package-level
`items.Create`, `Update`, `Move` and `Delete` are for ProWiki's own writers
(automation, recurrences, imports), which act as the system.

Risks and controls followed on 2026-12-07: `risks.Open(ctx, db, principal,
key)` and `controls.As(principal)` apply the same rules, and both offer a
partial update (`PATCH`) so MCP tools change only what they name.
MCP and assistant tools for items, risks and controls call these modules
directly as the user (no in-process HTTP round trip); other tools still
call the REST API in-process.

Item lists followed: every query that lists, searches, counts or exports
items takes its condition from `items.As(principal).Visible(items.Scope{…})`
(not deleted, viewable space, item and type restrictions, archived spaces
only when asked) and its hidden fields from `Caller.Hidden` or
`HiddenByField`. Code outside `items` doesn't call `authz.ItemFilter`.

## Addendum 2026-12-07: CRM access

The sales CRM keeps its own access list (`crm_access`), but its roles and
what each may do are part of this package's matrix: `authz.CRMRole`,
`authz.CRMAllows(role, action)` and `authz.RequireCRM(ctx, db, principal,
action)` with the actions view, edit, delete and pipeline. REST handlers,
`/me` and the AI and MCP tool lists all use them; package `crm` does no
access checks of its own.

## Addendum 2026-12-08: denied groups

Space admins can deny groups access to a space (`space_denied_groups`). A deny
wins over every grant: `authz.MemberRole` returns none for a principal in a
denied group, and `authz.SpaceFilter` excludes the space, so items, pages,
search, activity, exports, AI and MCP follow without changes of their own.
Queries that pick recipients by user (notifications, risk and page
approvers) use `authz.UserDeniedSQL`; `notify` inlines the same condition
because it cannot import `authz`.

Global admins and superadmins are not affected. They manage the whole
installation and could lift the deny anyway, and keeping them out would
leave a space with no one able to fix it. A space admin cannot deny a group
they are in, so they cannot lock themselves out. Changes are audited as
`space.deny_add` and `space.deny_remove`.
