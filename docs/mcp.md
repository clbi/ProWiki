# Connecting AI assistants (MCP)

ProWiki runs an MCP server over Streamable HTTP at `https://<your-prowiki>/mcp`.
Clients authenticate with a personal API token (Settings > API tokens) sent as
`Authorization: Bearer pwt_...`.

## VS Code (GitHub Copilot)

`.vscode/mcp.json`:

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

## Tools

| Tool | Writes | What it does |
|---|---|---|
| `list_spaces` | | Spaces you can see |
| `search` | | Full-text search over pages, items and comments |
| `get_page` | | A page with its text, properties and approval state |
| `get_item` | | An item with fields, description, next statuses, links, controls and risk |
| `query_items` | | Items matching a query in the ProWiki query language |
| `list_risks` | | The risk register |
| `list_controls` | | Controls of a space |
| `create_item` | yes | Create an item (description in Markdown) |
| `update_item` | yes | Change fields of an item |
| `transition_item` | yes | Move an item to another status |
| `add_comment` | yes | Comment on an item or a page (Markdown) |

Resources: `prowiki://spaces`, `prowiki://pages/{id}` and `prowiki://items/{key}`.

## Permissions and audit

- The assistant acts as the token's user, with exactly that user's
  permissions: tools call the same REST handlers as the web UI.
- Read-only tokens only get the tools that do not change data.
- Admins can turn the MCP server off, or turn off the tools that change data,
  under Settings > API tokens.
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
