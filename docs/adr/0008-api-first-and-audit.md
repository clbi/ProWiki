# 0008: API first, with an append-only audit log

Status: accepted (2026-12-04)

## Context
A compliance tool must itself be auditable, and every feature must be usable
by the UI, automation, MCP and AI.

## Decision
- REST JSON API under `/api/v1`, described in OpenAPI and used by the React
  app. Client types for the frontend are generated from the spec.
- Every write goes through the service layer, which writes the change and an
  `audit_log` entry in the same transaction (actor, source, object, before,
  after, timestamp).
- The audit log is append-only for the application role (no UPDATE/DELETE
  grants).

## Consequences
- Slightly more work per endpoint, but no hidden write paths.
- Audit log can grow large; it is partitioned by month.

## Addendum 2026-12-08: how append-only is enforced, and redaction

The application connects as the role that owns its tables (on the Azure,
AWS and Ubuntu deployments, the database's admin user), so grants cannot
stop it from changing `audit_log`. A trigger does instead
(`audit_log_reject_change`): every UPDATE and DELETE is refused.

One exception exists, for the right to erasure (GDPR Art. 17, CRM erasure
since migration 00039): a transaction that sets `prowiki.audit_redact` to
`on` may rewrite an entry's values (`before`, `after`, `metadata`) to blank
an erased person. Who did what, when, to which object and in which space can
never change, and entries can never be deleted. Each redacted entry's
metadata names the erasure (`redactedBy`), and the erasure itself is audited
with counts, never with the person's data. Future redaction (such as
deleting a user's personal data) must reuse this mechanism rather than turn
the trigger off.

Bulk side effects of one audited action, such as an erasure unlinking and
scrubbing rows, are covered by that action's single entry and its counts;
they do not get an entry per row, which would copy the personal data being
removed back into the log.
