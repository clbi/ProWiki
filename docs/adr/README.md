# Architecture decision records

| ADR | Decision |
|---|---|
| [0001](0001-single-go-binary.md) | Single Go binary with embedded React frontend |
| [0002](0002-postgres-only.md) | PostgreSQL as the only dependency, Supabase compatible |
| [0003](0003-oidc-authentication.md) | OIDC authentication for Entra ID and Keycloak |
| [0004](0004-permission-model.md) | Confluence-style permission model in the service layer |
| [0005](0005-unified-item-model.md) | One item model for product work and GRC work |
| [0006](0006-gitlab-webhooks.md) | GitLab integration through inbound webhooks and rules |
| [0007](0007-ai-and-mcp.md) | Bring-your-own-model AI and an MCP server |
| [0008](0008-api-first-and-audit.md) | API first, with an append-only audit log |
| [0009](0009-pluggable-attachment-storage.md) | Pluggable attachment storage: Postgres, server folder, S3 or SharePoint |
| [0010](0010-encrypted-backups.md) | Encrypted backups to the attachment storages |

Format: context, decision, consequences. Status is `accepted` unless noted.
