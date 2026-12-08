# 0007: Bring-your-own-model AI and an MCP server

Status: accepted (2026-12-04)

## Context
Customers want to use their own AI (AWS Bedrock first) inside ProWiki, and
query ProWiki from assistants such as GitHub Copilot.

## Decision
- An `ai.Provider` interface (chat with tool use, streaming). First
  implementation: AWS Bedrock Converse API via the AWS SDK for Go v2,
  credentials from the default chain (IAM role, env) or configured keys.
- One tool registry in Go maps tools to service-layer functions. The same
  registry is used by the in-app assistant and by the MCP server, so both
  have identical capabilities and permission checks.
- MCP server over Streamable HTTP at `/mcp` using the official Go MCP SDK.
  Auth with personal API tokens first, OAuth 2.1 later.
- AI and MCP act as the calling user. Write tools can be disabled by an
  admin; in-app write actions are confirmed by the user by default.
- Every AI and MCP call is logged (`ai_runs`, `audit_log` with source).

## Consequences
- No model is bundled; nothing is sent to an AI provider unless an admin
  configures one.
- Spaces can opt out of AI to protect sensitive content.

## Notes (2026-12-04, G-13/G-14)
- Registry tools call the REST API in-process (`apiCaller` in
  `internal/server/mcp.go`) as the calling user instead of calling service
  functions directly. That way every tool gets the REST API's permission
  checks, validation and audit logging without a second implementation.
  (Amended 2026-12-08: most tools now call domain modules directly, which
  hold the permission checks themselves: items, risks, controls, spaces
  through `spaces.As(p).Open`, the CRM, frameworks, compliance and
  recurrence lists. Page writes and comments, page approvals, the annual
  wheel, SoA changes, recurrence creation and user lookup still go through
  `apiCaller`, as do exports; move them as their rules move out of the
  handlers.)
- The MCP server runs stateless with JSON responses, so it needs no session
  storage and works behind any load balancer.
- AI settings live in the `app_settings` table (key `ai`), changed by admins.

## Notes (2026-12-04, G-15/G-16)
- `internal/ai` holds the `Provider` interface, the Bedrock provider
  (ConverseStream via the AWS SDK for Go v2, default credential chain only)
  and the assistant loop. The server keeps no conversation state: the client
  sends the transcript each turn, and a turn that proposes changes returns a
  `pending` object the client sends back with the user's decisions.
- A flag on the principal (`Principal.AI`) makes `authz` hide spaces with
  `ai_enabled = false`, for both the assistant and MCP.
