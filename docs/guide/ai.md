# AI assistant and MCP

ProWiki works with AI on your terms. Nothing is sent to an AI model until an administrator turns it on, the
AI always acts as the signed-in user with their permissions, and every change it makes is recorded.

![AI settings](../images/guide/ai.png)

## The assistant

Administrators connect the in-app assistant to your own **AWS Bedrock** account under **AI settings**: pick
the region and the model, and the server uses its AWS credentials (an instance or task role, web identity or
access keys). Once it is on, everyone gets an **Assistant** panel.

Ask it things such as:

- *Which stories in Payments are blocked?*
- *Summarise the backup policy and list its controls.*
- *Create a bug for the Swish timeout and assign it to Bo.*

The assistant searches and reads pages, items, risks and controls. When it wants to change something, it
shows a proposal you confirm, unless an administrator allowed that kind of change without asking (create
item, update item, move item, add comment). **Recent assistant runs** shows who asked what, which tools ran
and how many tokens were used.

## MCP for Copilot, Claude and others

ProWiki runs an MCP server at `/mcp`, so tools like GitHub Copilot in VS Code and Claude can search and read
ProWiki, and, if allowed, create and update items. Turn it on under **AI settings > MCP server**. Each person
connects with their own API token, so the client sees exactly what that person may see. Setup for each
client is in [Connecting AI assistants](../mcp.md).

## Keeping spaces out

A space admin can turn AI off for a space in the space's **Settings > AI**. The assistant and MCP clients then
cannot see that space at all.
