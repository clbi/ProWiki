# 0003: OIDC authentication for Entra ID and Keycloak

Status: accepted (2026-12-04)

## Context
Customers sign in with Microsoft Entra ID or Keycloak. Groups from the IdP
should drive access in ProWiki.

## Decision
- Generic OpenID Connect (authorization code flow with PKCE) using
  `coreos/go-oidc` and `golang.org/x/oauth2`. Entra ID and Keycloak are
  presets on top of the generic provider. Several providers can be enabled.
- Users are provisioned on first login. Group membership is synced from a
  configurable claim (`groups` for Entra, `groups`/`roles` for Keycloak), with
  a mapping table from IdP group to ProWiki group. Entra group overage
  (over 200 groups) is handled through Microsoft Graph when configured.
- Server-side sessions stored in Postgres, referenced by a secure, HttpOnly,
  SameSite=Lax cookie. CSRF protection for state-changing requests.
- Personal API tokens (hashed) for API, MCP and automation.
- A bootstrap admin is set by environment variable (email or subject) so the
  first install can be configured. Local password login is not supported in
  production; a dev-only login exists for local development.
- SCIM provisioning is a later option.

## Consequences
- No password storage in ProWiki.
- Group sync happens at login; a periodic sync through Graph/Keycloak admin
  API can be added later for deprovisioning.
