# 0005: One item model for product work and GRC work

Status: accepted (2026-12-04)

## Context
Ideas, stories, risks, control tests, incidents and recurring tasks all need
workflows, boards, timelines, comments, links, notifications and webhooks.
Building separate modules would duplicate most of that.

## Decision
- One `items` table with common fields plus JSONB custom fields validated
  against `field_definitions` for the item type.
- Item types and workflows are configurable per space; shipped templates
  define idea, initiative, epic, story, task, bug, risk, control test,
  incident, nonconformity, DPIA, data subject request, breach, ROPA entry,
  asset and vendor.
- Domain behavior that is more than fields (risk scoring, idea scoring,
  breach deadlines) is implemented as typed extensions in Go keyed on
  item type "kind", not as generic scripting.
- Controls and frameworks are separate tables, because they are a catalog,
  not work that flows.

## Consequences
- Boards, timelines, the annual wheel, automation and AI work on every type
  from day one.
- JSONB fields need indexes per commonly queried field; the query language
  translates field names to JSONB paths.
