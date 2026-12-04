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
