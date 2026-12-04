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
