# Connecting AI assistants (MCP)

ProWiki runs an MCP server over Streamable HTTP at `https://<your-prowiki>/mcp`.
Clients sign in with OAuth: give the client the URL, it opens ProWiki in the
browser, and the user allows access. Clients without OAuth support can send a
personal API token (Settings > API tokens) as `Authorization: Bearer pwt_...`.

## VS Code (GitHub Copilot)

`.vscode/mcp.json`:

```json
{
  "servers": {
    "prowiki": { "type": "http", "url": "https://prowiki.example.com/mcp" }
  }
}
```

VS Code asks you to sign in the first time it starts the server. Claude and
other clients that support remote MCP servers work the same way: add the URL.

With a token instead:

```json
{
  "servers": {
    "prowiki": {
      "type": "http",
      "url": "https://prowiki.example.com/mcp",
      "headers": { "Authorization": "Bearer ${input:prowiki-token}" }
    }
  },
  "inputs": [{ "id": "prowiki-token", "type": "promptString", "description": "ProWiki API token", "password": true }]
}
```

### Teach the assistant ProWiki

[`skills/prowiki`](../skills/prowiki/SKILL.md) is an Agent Skill that explains ProWiki's model,
tools and query language to the assistant, so it picks the right tool and does not invent keys or
statuses. Install it in GitHub Copilot, Claude or another client as described in
[skills/README.md](../skills/README.md).

## OAuth details

ProWiki is its own OAuth 2.1 authorization server, following the MCP
authorization specification:

- `/mcp` answers 401 with `WWW-Authenticate: Bearer resource_metadata="…"`,
  pointing at `/.well-known/oauth-protected-resource/mcp` (RFC 9728), which
  names ProWiki as the authorization server
  (`/.well-known/oauth-authorization-server`, RFC 8414).
- Clients identify themselves with a client ID metadata document (an HTTPS URL
  as `client_id`) or register at `/oauth/register` (RFC 7591). Only public
  clients with PKCE (S256) are supported. The consent page shows who
  published the app, or warns that a self-registered app is unverified.
- Scopes: `mcp:read`, and `mcp:write` for tools that change data.
- Access tokens last an hour and only work on `/mcp` (the `resource`,
  RFC 8707). Refresh tokens last 30 days and rotate on every use.
- Users see and disconnect their apps under Settings > API tokens >
  Connected apps. `/oauth/revoke` (RFC 7009) lets clients sign out.
- Client metadata documents are fetched from public addresses only, unless
  `PROWIKI_WEBHOOK_ALLOW_PRIVATE` is set.

### Allowed client apps

Only MCP client apps on a list in Settings > AI > MCP client apps can ask
users for access. Without the list, anyone could register a look-alike app
(say, one called "Claude") whose redirect URI is their own server, send a user
the sign-in link, and receive the user's access when the user clicks Allow.

An app is allowed by its client ID metadata document URL, or by the redirect
URIs it registers at `/oauth/register`. Every redirect URI must be on the
list, both when an app registers and each time it asks for access, so apps
registered before the list existed get no new access. Apps that are already
connected keep working until the user disconnects them.

The list starts with:

| App | Client ID URLs | Redirect URIs |
|---|---|---|
| Claude (web, desktop, mobile, Claude Code) | `https://claude.ai/oauth/mcp-oauth-client-metadata`, `https://claude.ai/oauth/claude-code-client-metadata` | `https://claude.ai/api/mcp/auth_callback` |
| GitHub Copilot and VS Code | `https://vscode.dev/oauth/client-metadata.json` | `https://vscode.dev/redirect` |
| ChatGPT | `https://chatgpt.com/oauth/client.json`, `https://chatgpt.com/oauth/*/client.json` | `https://chatgpt.com/connector_platform_oauth_redirect`, `https://chatgpt.com/connector/oauth/*` |
| Cursor | | `cursor://anysphere.cursor-mcp/oauth/callback`, `https://www.cursor.com/agents/mcp/oauth/callback` |
| Apps on the user's own computer | | `http://127.0.0.1:*/*`, `http://localhost:*/*`, `http://[::1]:*/*` |

Desktop apps such as Claude Code, VS Code and Cursor receive the sign-in on
the user's own computer, where nobody else can read it. In a pattern, a port
of `*` matches any port (or none) and a path segment of `*` matches any one
segment. Hosts must match exactly, and plain `http` is only allowed for
localhost.

### Microsoft Entra access tokens (Microsoft 365 Copilot)

Microsoft 365 Copilot and Copilot Studio sign users in with Entra and need a
confidential client, so they use Entra as the authorization server instead of
ProWiki. With Settings > AI > Microsoft 365 Copilot and other Entra apps
turned on, `/mcp` also accepts Entra access tokens that:

- are signed by the tenant of the chosen Entra identity provider (issuer v1 or
  v2, `tid` checked),
- are issued for the ProWiki API app (`aud` is its client id or
  `api://<client id>`),
- are delegated, with `MCP.Read` or `MCP.Write` in `scp` (write tools need
  `MCP.Write`),
- come from an allowed client app (`azp` or `appid`), when that list is set,
- belong to a user who has signed in to ProWiki with that provider (`oid`).

Entra tokens work on `/mcp` only. Refusals are logged in the security log.
Setup, step by step, in Swedish: [guide/m365-copilot.md](guide/m365-copilot.md).

## Tools

| Tool | Writes | What it does |
|---|---|---|
| `list_spaces` | | Spaces you can see |
| `search` | | Full-text search over pages, items and comments |
| `get_page` | | A page with its text, properties and approval state |
| `get_item` | | An item with fields, description, next statuses, links, controls and risk |
| `query_items` | | Items matching a query in the ProWiki query language |
| `count_items` | | Counts of matching items, grouped by status, type, assignee, label, a custom field or a date period |
| `list_risks` | | The risk register |
| `list_controls` | | Controls of a space |
| `create_item` | yes | Create an item (description in Markdown) |
| `update_item` | yes | Change fields of an item |
| `transition_item` | yes | Move an item to another status |
| `add_comment` | yes | Comment on an item or a page (Markdown) |
| `link_items` | yes | Link two items (blocks, relates to, mitigates, implements, ...) |
| `create_page` | yes | Create a wiki page, optionally under a parent (Markdown) |
| `update_page` | yes | Change a page's title, or replace or append to its text (Markdown); pages that need approval get a draft |

### Risks, controls and compliance

| Tool | Writes | What it does |
|---|---|---|
| `get_risk_matrix` | | Likelihood and impact scales, levels and risk appetite |
| `list_frameworks` | | Installed frameworks and their keys |
| `search_requirements` | | Framework requirements by reference or title |
| `get_control` | | A control with requirements, linked risks, evidence and policy pages |
| `get_soa` | | A space's Statement of Applicability for a framework, optionally only gaps |
| `compliance_overview` | | Coverage per space and framework, controls and overdue tests |
| `list_pending_approvals` | | Page drafts waiting for approval |
| `get_annual_wheel` | | The annual wheel for a year: recurring work, reviews and contract dates |
| `list_recurrences` | | Recurring work of a space |
| `assess_risk` | yes | Set likelihood and impact (inherent and residual), treatment and plan, owner, review date; only passed fields change |
| `decide_risk_acceptance` | yes | Approve or reject an accepted risk |
| `create_control` | yes | Add a control, mapped to requirements written `framework:ref` |
| `update_control` | yes | Record a test, change status, effectiveness or evidence, map or unmap requirements |
| `link_control` | yes | Link a control to a risk it mitigates, an evidence item or a policy page |
| `set_applicability` | yes | Mark a requirement applicable or not, with justification |
| `decide_page_approval` | yes | Approve or reject a page draft (approvers only) |
| `create_recurrence` | yes | Add recurring work (iCalendar RRULE) to a space and the annual wheel |

### Test management

For test management spaces (space type `test`). Create test cases, test cycles and test plans with
`create_item` (types `test-case`, `test-cycle`, `test-plan`; a cycle's parent is its plan) and link a test
case to what it tests with `link_items` and type `tests`.

| Tool | Writes | What it does |
|---|---|---|
| `list_test_cases` | | Test cases of a space, optionally in a folder, with what they test and their latest result |
| `get_test_case` | | A test case's steps, what it tests and its results in every cycle |
| `list_test_cycles` | | Test cycles with plan, environment, version and results per status |
| `get_test_cycle` | | The test cases in a cycle with step results, comments and defects |
| `get_test_coverage` | | The test cases that test an item, with their latest results |
| `save_test_steps` | yes | Replace a test case's steps (action, test data, expected result) |
| `add_to_test_cycle` | yes | Add test cases to a cycle |
| `record_test_result` | yes | Record a result, per step or overall, with environment and comment |
| `add_test_defect` | yes | Raise a bug from a run, or link an existing one |

### Sales CRM

The CRM lives in CRM spaces (space type `crm`); each has its own pipeline,
organizations, contacts, deals and activities, and space membership decides who
reaches it. Users in no CRM space are not offered the tools at all; someone who
is only a viewer gets the read tools, editors and admins also the write tools.
Every tool takes `space`, the CRM space key, which can be left out when the user
is in only one CRM space. Deleting records and changing the pipeline stages stay
in the web UI.

| Tool | Writes | What it does |
|---|---|---|
| `crm_pipeline` | | Stages with probability, open deals and open value |
| `crm_list_organizations` | | Organizations, optionally searched |
| `crm_get_organization` | | An organization (id or name) with contacts, deals and open activities |
| `crm_list_contacts` | | Contacts, optionally at one organization |
| `crm_list_deals` | | Deals filtered by status, stage, organization, contact or owner |
| `crm_get_deal` | | A deal with all its activities |
| `crm_list_activities` | | Calls, meetings, emails, tasks and notes |
| `crm_save_organization` | yes | Create or change an organization |
| `crm_save_contact` | yes | Create or change a contact |
| `crm_save_deal` | yes | Create or change a deal: stage, value, won or lost |
| `crm_save_activity` | yes | Log or plan an activity, or mark it done |

Organizations, contacts and stages can be named instead of passing ids.

Resources: `prowiki://spaces`, `prowiki://pages/{id}` and `prowiki://items/{key}`.

## Permissions and audit

- The assistant acts as the signed-in or token's user, with exactly that user's
  permissions: tools call the same REST handlers as the web UI.
- Read-only tokens and `mcp:read` sign-ins only get the tools that do not change data.
- Admins can turn the MCP server off, or turn off the tools that change data,
  under **AI settings > MCP server**. They also choose who may change data
  through MCP: every user, or only members of chosen groups (local, IdP or
  SCIM groups). Everyone else gets only the read tools. This grant comes on
  top of the user's own space and page permissions, never instead of them.
- CRM tools additionally need the user's CRM role, checked again on every call.
- Every change is recorded in the audit log with source `mcp`.

The tools live in one registry (`internal/tools`) that the in-app assistant
uses too.

# In-app assistant

Admins turn the assistant on under Settings > API tokens > AI settings
(`/settings/ai`), with an AWS Bedrock region and a model or inference profile
id that supports tool use in the Converse API. ProWiki stores no AWS keys:
credentials come from the server's environment (task or instance role, web
identity, or `AWS_ACCESS_KEY_ID`/`AWS_SECRET_ACCESS_KEY`). The role needs
`bedrock:InvokeModelWithResponseStream` on the model.

- An "Ask AI" button opens a chat panel on every page. The assistant knows
  which page or item you are looking at.
- It uses the same tools as the MCP server, as the signed-in user, with audit
  source `ai`.
- Tools that change data are shown as proposals to approve or decline,
  unless an admin lets the assistant apply some of them without asking.
- Every request is logged in `ai_runs` (user, question, tools, status, tokens)
  and listed for admins on the AI settings page.

## Opting a space out of AI

Space admins can turn off "Allow AI in this space" (Space settings > AI).
Neither the assistant nor MCP clients can then see or change anything in the
space, for any user, including global admins.
