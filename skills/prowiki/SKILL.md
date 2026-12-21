---
name: prowiki
description: Use ProWiki through its MCP server, to find and write wiki pages, read and change items (stories, tasks, bugs, ideas, risks, tickets), query work with the ProWiki query language, and do GRC work such as risk assessments, controls, Statement of Applicability, the annual wheel, test management and the sales CRM. Use when the user mentions ProWiki, a space key, an item key such as PROD-12, or asks about their work, risks, controls or compliance stored there.
---

# Using ProWiki

ProWiki is a process wiki with issue tracking, workflows and GRC (risk, compliance, ISMS and PIMS).
You reach it through the `prowiki` MCP server (`https://<prowiki-host>/mcp`). If its tools are not
available, tell the user to add the server (see "Setup" at the end) instead of guessing answers.

## How ProWiki is organized

- **Spaces** hold everything. Each has a short upper-case **key** (`PROD`, `ISMS`) and a **space type**
  (`product`, `ideas`, `management-system`, `test`, `team`, `general`, `support`, `contracts`,
  `vendors`, `crm`). Call `list_spaces` first when you do not know the key.
- **Pages** are wiki pages, addressed by **page id** (from `search`, `get_page` breadcrumbs or a page
  URL). Page bodies are Markdown when you write them.
- **Items** are every kind of work or GRC record: initiative, epic, story, task, bug, milestone, idea,
  risk, nonconformity, audit-finding, control-test, ticket, contract, test-case, test-cycle,
  test-plan. They share one model and are addressed by **item key** (`PROD-12`). Which item types
  exist depends on the space; `get_item` on an item in the space shows real type keys and fields.
- Each item has a **status** in a workflow. Every status belongs to a **category**: `todo`,
  `in_progress` or `done`. Use the category when you mean "open" or "finished", because status
  names differ between spaces.
- **Custom fields** have lower-case keys (`severity`, `story_points`, `folder`) and are set through
  `fields` in `create_item` and `update_item`.
- **Controls** form a space's control catalog and map to **framework requirements** written
  `framework:ref`, such as `iso27001:A.5.15`. `list_frameworks` gives the framework keys.

You act as the signed-in user, with exactly their permissions. Spaces that have turned AI off are
invisible to you. A user without write access only gets the read tools; if a write tool is missing,
say so rather than looking for a workaround. Every change is recorded in ProWiki's audit log.

## Picking a tool

| The user wants to | Use |
|---|---|
| Find something by words | `search` (pages, items and comments; filter by `space`, `kind`, `label`) |
| Read a page or an item | `get_page` (id), `get_item` (key) |
| A filtered list of items | `query_items` with a query (below) |
| "How many", "per status", "per month" | `count_items` with `by`, `split` and `measure` (never count a list yourself) |
| Create or change work | `create_item`, `update_item`, `transition_item`, `add_comment`, `link_items` |
| Write documentation | `create_page`, `update_page` (`mode: append` to add to the end) |
| Risks | `list_risks`, `get_risk_matrix`, `assess_risk`, `decide_risk_acceptance` |
| Controls and compliance | `list_controls`, `get_control`, `create_control`, `update_control`, `link_control`, `list_frameworks`, `search_requirements`, `get_soa`, `set_applicability`, `compliance_overview` |
| Recurring work, the annual wheel (årshjul) | `get_annual_wheel`, `list_recurrences`, `create_recurrence` |
| Page approvals | `list_pending_approvals`, `decide_page_approval` |
| Testing | `list_test_cases`, `get_test_case`, `list_test_cycles`, `get_test_cycle`, `get_test_coverage`, `save_test_steps`, `add_to_test_cycle`, `record_test_result`, `add_test_defect` |
| Sales CRM | `crm_*` tools (only offered to members of a CRM space) |

Details and recipes for risks, controls, tests and CRM: [references/grc-and-more.md](references/grc-and-more.md).

## The query language

`query_items` and `count_items` take the same language as ProWiki's item lists, saved views and
automation rules.

```
type = story AND category != done ORDER BY priority DESC
assignee = me() AND due < +7d AND category != done ORDER BY due
label IN (gdpr, nis2) OR text ~ "data breach"
type = bug AND severity = Critical AND parent IS EMPTY
created >= -30d AND space = PROD
```

- Operators: `=`, `!=`, `<`, `<=`, `>`, `>=`, `IN (a, b)`, `NOT IN (...)`, `~` and `!~` (contains),
  `IS EMPTY`, `IS NOT EMPTY`. Combine with `AND`, `OR` and parentheses. Quote values with spaces:
  `status = "In review"`.
- Fields: `key`, `space`, `type`, `status`, `category` (`todo`, `in_progress`, `done`), `assignee`,
  `reporter`, `priority` (`lowest` … `highest`, ordered), `label`, `title`, `text` (title and
  description), `description`, `start`, `due`, `created`, `updated`, `resolved`, `estimate`, `score`,
  `parent`, and any custom field key.
- `me()` (or `currentUser()`) is the user. Dates take `2026-12-31`, `today()`, or offsets from today
  such as `-7d`, `+2w`, `3m`, `-1y`.
- An empty query lists the latest items. A syntax error names the position; fix the query and retry.

## Working well

1. **Look before you write.** Find the space key with `list_spaces`, and read an existing item in the
   space with `get_item` to learn its type keys, status names and custom fields. Never invent a key,
   status or field.
2. **Change status with `transition_item`, never `update_item`.** `get_item` lists the statuses the
   item can move to; ProWiki refuses moves the workflow does not allow.
3. **Only pass what changes.** `update_item`, `assess_risk` and `update_control` keep every field you
   leave out. An empty string clears a text or date field. `labels` and `description` replace the old
   value, so read first and send the full new value when adding to them.
4. **People** are given as an email address, a name, or `"me"`.
5. **Dates** are `YYYY-MM-DD`.
6. **Write Markdown** for descriptions, comments and page bodies: headings, lists, task lists
   (`- [ ] item`) and code fences.
7. **Pages that need approval** do not change at once: `update_page` creates a draft that waits for an
   approver. Tell the user that.
8. **Confirm before larger changes.** Before creating or changing many items or pages, or deciding an
   approval or risk acceptance, show the user what you will do and wait for a yes.
9. **Link to what you show.** Results carry a `url`; give it to the user with item keys and page
   titles so they can open them in ProWiki.
10. **Answer in the user's language.** ProWiki's names (status, types, fields) stay as they are.

## Common tasks

- **"What am I working on?"** `query_items` with `assignee = me() AND category != done ORDER BY priority DESC`.
- **"Status of the release / epic X"** `get_item` on the epic, then `query_items` with `parent = PROD-40`,
  and `count_items` with `by: category` for the summary.
- **"Write up this meeting"** `create_page` in the right space (ask for the parent page if it matters);
  create action items with `create_item` and mention their keys on the page.
- **"File a bug"** `create_item` with `type: bug`, a clear title, steps to reproduce, expected and actual
  result in the description, and `fields: {"severity": "Major"}` when the space has that field.
- **"What does our policy say about X?"** `search` with `kind: page`, then `get_page` and quote it with
  the page link.
- **"Overdue items per assignee"** `count_items` with query `due < today() AND category != done` and
  `by: assignee`.

## Setup

The user adds the ProWiki MCP server to their client once. In VS Code, `.vscode/mcp.json`:

```json
{ "servers": { "prowiki": { "type": "http", "url": "https://<prowiki-host>/mcp" } } }
```

VS Code opens ProWiki in the browser to sign in. An admin may need to allow the client under
Settings > AI > MCP client apps, and to allow data changes under AI settings > MCP server.
Microsoft 365 Copilot signs in with Entra instead; see ProWiki's `docs/guide/m365-copilot.md`.
