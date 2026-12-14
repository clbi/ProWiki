# AI assistant and MCP

ProWiki works with AI on your terms. Nothing is sent to an AI model until an administrator turns it on, the
AI always acts as the signed-in user with their permissions, and every change it makes is recorded.

![AI settings](../images/guide/ai.png)

## The assistant

Administrators connect the in-app assistant to your own model under **AI settings**. Pick a provider:

- **AWS Bedrock:** choose the region and the model. The server uses its AWS credentials (an instance or
  task role, web identity or access keys).
- **Claude API (Anthropic):** the model defaults to Claude Opus 5.5. Optionally set a gateway URL.
- **Azure OpenAI:** enter the resource endpoint and the deployment name.
- **OpenAI or OpenAI-compatible:** enter the model, and a server URL for self-hosted servers such as vLLM,
  Ollama or LiteLLM.

API keys live in the server environment, never in ProWiki, and the settings page shows whether one is set.
The model must support tool use. Once the assistant is on, everyone gets an **Assistant** panel.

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
ProWiki, and, if allowed, change things: create and update items and pages, move items through the workflow, comment and link
items. Turn it on under **AI settings > MCP server**, and choose there who may change data: every user, or only members of
groups you pick, such as a "MCP writers" group you create under **Users**. Everyone else can only read, and
nobody can change more through MCP than they can in the web UI. People add the ProWiki URL to
their client, sign in in the browser and allow access, so the client sees exactly what that person may see.
They can disconnect apps under **API tokens > Connected apps**. Clients without sign-in support use a personal
API token instead. Setup for each client is in [Connecting AI assistants](../mcp.md).

Only the client apps listed under **AI settings > MCP server > MCP client apps** can ask for access; it starts with
Claude, GitHub Copilot and VS Code, ChatGPT, Cursor and apps on the user's own computer. Microsoft 365 Copilot and
Copilot Studio sign in with Microsoft Entra instead: see [Koppla Microsoft 365 Copilot](m365-copilot.md) (in Swedish).

## Keeping spaces out

A space admin can turn AI off for a space in the space's **Settings > AI**. The assistant and MCP clients then
cannot see that space at all.
