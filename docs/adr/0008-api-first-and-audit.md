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
