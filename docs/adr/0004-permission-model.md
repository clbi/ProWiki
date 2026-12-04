# 0004: Confluence-style permission model in the service layer

Status: accepted (2026-12-04)

## Context
Permissions must be set per space (project) and per page, like Confluence,
and must apply equally to the UI, API, search, MCP and AI.

## Decision
- Global roles: admin, member, guest.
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
