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
