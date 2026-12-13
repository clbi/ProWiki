# Deploying ProWiki

ProWiki is one Go binary with the web app built in, shipped as a small
container image (distroless, runs as non-root, listens on port 8080). It
needs a PostgreSQL database and nothing else. Email, file storage in S3,
single sign-on and AI are optional.

This guide covers, in order:

1. [Get the image](#1-get-the-image)
2. [Create the database](#2-create-the-database)
3. [Choose how people sign in](#3-choose-how-people-sign-in)
4. [Run the container](#4-run-the-container)
5. [First sign-in](#5-first-sign-in)
6. [Optional: email](#6-optional-email)
7. [Optional: attachments in S3, a server folder or SharePoint](#7-optional-attachments-in-s3-a-server-folder-or-sharepoint)
8. [Optional: GitLab](#8-optional-gitlab)
9. [Optional: AI assistant and MCP](#9-optional-ai-assistant-and-mcp)
10. [Operations: health, backups, upgrades](#10-operations)

Every setting is an environment variable. The full list is in the
[README](../README.md#configuration).

## 1. Get the image

Every push to `main` publishes `ghcr.io/clbi/prowiki:main`, and every tag
`vX.Y.Z` publishes `ghcr.io/clbi/prowiki:X.Y.Z` and `:latest`. Pin a version
in production.

Every build also makes SBOMs (software bills of materials), in SPDX and
CycloneDX JSON: one for the image and one for the source (Go modules and npm
packages). Download them as the `sbom-…` artifact of the workflow run. Images
in GHCR also carry an SPDX SBOM and build provenance as attestations; read them
with `docker buildx imagetools inspect ghcr.io/clbi/prowiki:main --format '{{ json .SBOM }}'`.

New GitHub packages are private. Either make the package public under the
package's settings on GitHub, or sign in before pulling with
`docker login ghcr.io` and a token that has `read:packages`.

To build it yourself:

```sh
docker build --build-arg VERSION=$(git describe --tags --always) -t prowiki .
docker run --rm prowiki version
```

## 2. Create the database

ProWiki needs PostgreSQL 15 or later. It creates its tables in its own schema
(`prowiki` by default, see `PROWIKI_DATABASE_SCHEMA`) and applies migrations
at startup (`PROWIKI_MIGRATE_ON_START=true`). It needs no extensions.

Create a database user that owns the schema:

```sql
CREATE ROLE prowiki LOGIN PASSWORD 'change-me';
CREATE DATABASE prowiki OWNER prowiki;
```

Set `PROWIKI_DATABASE_URL`, for example
`postgres://prowiki:change-me@db.internal:5432/prowiki?sslmode=require`.

### Supabase

1. Create a project and copy the connection string under
   **Connect > Session pooler** (port 5432). Do not use the transaction pooler
   (port 6543): ProWiki uses prepared statements and session-level features
   that it does not support. The direct connection also works if your network
   has IPv6.
2. Add `?sslmode=require` to the URL.
3. Keep the default schema `prowiki` so ProWiki's tables stay apart from
   Supabase's own schemas. ProWiki does not use the Supabase API, Auth or
   Storage; row level security is not needed because only ProWiki connects.

### Managed Postgres elsewhere

Azure Database for PostgreSQL, Amazon RDS, Google Cloud SQL and similar work
the same way. Use `sslmode=require` (or `verify-full` with the provider's CA).

## 3. Choose how people sign in

ProWiki supports three ways to sign in. You can combine them. Each can be set
with environment variables, as below, or by a superadmin under
**Administration > System settings > Sign-in** after the first sign-in: start
with local accounts, then add Entra ID or Keycloak there (the client secret is
stored encrypted with `PROWIKI_SECRET_KEY`). Password sign-in can only be
turned off once an identity provider exists, so you cannot lock yourself out.

| Method | When to use | Settings |
|---|---|---|
| Local accounts | No identity provider, small teams, trials | `PROWIKI_LOCAL_ACCOUNTS=true` (the default when no OIDC provider is set) |
| Microsoft Entra ID | Your organization uses Microsoft 365 | `PROWIKI_OIDC_PROVIDERS=entra` and `PROWIKI_OIDC_ENTRA_*` |
| Keycloak (or another OIDC provider) | You run Keycloak, Authentik, Okta, Google | `PROWIKI_OIDC_PROVIDERS=keycloak` and `PROWIKI_OIDC_KEYCLOAK_*` |

In every case, set `PROWIKI_BOOTSTRAP_ADMIN_EMAIL` to the email of the first
administrator.

### Local accounts

Users sign in with email and password. Admins invite users under
**Administration > Users**; each invite is a one-time link that is valid for
7 days. If email is configured (step 6), ProWiki sends the link; otherwise the
admin copies it and sends it. With email, users can also reset a forgotten
password themselves.

Passwords are stored as Argon2id hashes and must have at least 12 characters.
Failed sign-ins are rate limited per email and per IP address.

To turn local accounts on next to an identity provider, set
`PROWIKI_LOCAL_ACCOUNTS=true` explicitly. Users who sign in through the
identity provider cannot add a password themselves, so the provider's rules
(such as MFA) still apply to them. To turn local accounts off, set
`PROWIKI_LOCAL_ACCOUNTS=false`.

### Microsoft Entra ID

1. In the Entra admin center, open **App registrations > New registration**.
   - Name: ProWiki.
   - Supported account types: single tenant.
   - Redirect URI: platform **Web**, `https://prowiki.example.com/auth/callback/entra`.
2. Under **Certificates & secrets**, create a client secret and copy its value.
3. Under **Token configuration**, choose **Add groups claim**, select
   **Security groups**, and under **ID** pick **Group ID**. Optional, but it
   lets you map Entra groups to ProWiki groups.
4. Under **API permissions**, keep `openid`, `profile` and `email` (Microsoft
   Graph, delegated) and grant admin consent.
5. Set:

```sh
PROWIKI_OIDC_PROVIDERS=entra
PROWIKI_OIDC_ENTRA_TYPE=entra
PROWIKI_OIDC_ENTRA_TENANT_ID=<directory (tenant) id>
PROWIKI_OIDC_ENTRA_CLIENT_ID=<application (client) id>
PROWIKI_OIDC_ENTRA_CLIENT_SECRET=<secret value>
PROWIKI_OIDC_ENTRA_NAME=Microsoft
```

Group claims hold object ids. Map them to ProWiki groups with
`POST /api/v1/admin/group-mappings`. If a user is in more than 200 groups,
Entra leaves the claim out; in that case, under **Enterprise applications >
ProWiki > Properties**, assign groups to the application and change the
groups claim to **Groups assigned to the application**.

#### Group sync with Microsoft Graph (optional)

Group claims only change when a user signs in. With Graph sync, ProWiki reads
the members of every mapped Entra group from Microsoft Graph each hour, so
someone removed from a group in Entra loses access within the hour. It also
reads a user's groups from Graph at sign-in when they are in too many for the
token, so the 200-group limit above no longer matters.

1. Under **API permissions**, add the Microsoft Graph **application**
   permission `GroupMember.Read.All` and grant admin consent.
2. Set `PROWIKI_OIDC_ENTRA_GRAPH_SYNC=true`. ProWiki uses the same client id
   and secret, with the client credentials flow.
3. Map Entra groups as above. Nested groups count: a user in a group inside a
   mapped group is a member.

**Administration > Users > Group sync** shows the last run and has a **Sync
now** button. Only members from sign-in are changed, never members added in
ProWiki or by SCIM. If Graph can't return a group, that group is left as it
is. Use either Graph sync or SCIM for groups, not both.

#### Provisioning users and groups with SCIM (optional)

With SCIM, Entra creates users before their first sign-in, disables them when
they leave, and keeps group members up to date, without group claims or
mappings.

1. In ProWiki, under **Administration > Users > Provisioning (SCIM)**, create
   a token and copy it.
2. In Entra, under **Enterprise applications > ProWiki > Provisioning**, set
   the mode to **Automatic**, the tenant URL to
   `https://prowiki.example.com/scim/v2` and the secret token to the token.
   **Test connection**, then save.
3. Assign the users and groups that should have access, and start
   provisioning.

How it maps:

- `userName` and the primary email become the user's email; `active` is the
  status. Removing a user from the app disables them in ProWiki and signs
  them out; their history stays.
- Existing users are matched by email and taken over.
- A provisioned group takes over a ProWiki group with the same name, so give
  space roles to groups before or after provisioning. Members set by SCIM are
  marked **provisioned** and kept apart from members added in ProWiki.
- Removing a group from the app removes its provisioned members but keeps the
  group and its space roles.
- Every change is in the audit log with source `scim`. Okta and other SCIM
  2.0 clients work the same way.

### Keycloak

1. In your realm, create a client: type **OpenID Connect**, client
   authentication **on**, standard flow **on**.
2. Valid redirect URI: `https://prowiki.example.com/auth/callback/keycloak`.
3. Copy the client secret from the **Credentials** tab.
4. Optional: under **Client scopes > prowiki-dedicated > Add mapper > By
   configuration > Group Membership**, add claim `groups` with **Full group
   path** on.
5. Set:

```sh
PROWIKI_OIDC_PROVIDERS=keycloak
PROWIKI_OIDC_KEYCLOAK_TYPE=keycloak
PROWIKI_OIDC_KEYCLOAK_ISSUER=https://sso.example.com/realms/<realm>
PROWIKI_OIDC_KEYCLOAK_CLIENT_ID=prowiki
PROWIKI_OIDC_KEYCLOAK_CLIENT_SECRET=<secret>
PROWIKI_OIDC_KEYCLOAK_NAME=Keycloak
```

To map realm roles instead of groups, set
`PROWIKI_OIDC_KEYCLOAK_GROUPS_CLAIM=realm_access.roles`.

Keycloak sends `email_verified` in its tokens. ProWiki only accepts a first
sign-in when that is `true`, so turn on **Verify email** in the realm's login
settings, or mark imported users' emails as verified. A user whose email is
not verified sees "Your identity provider has not verified your email
address". Only set `PROWIKI_OIDC_KEYCLOAK_TRUST_EMAIL=true` if users cannot
change their own email in the realm.

Any other OpenID Connect provider works with `TYPE=generic` and its issuer URL.

## 4. Run the container

The container must reach the database and be reachable over HTTPS. Put it
behind a reverse proxy or load balancer that terminates TLS, and set
`PROWIKI_BASE_URL` to the public `https://` URL: it is used for sign-in
redirects and in links in email, and it makes session cookies `Secure`.
The proxy must pass WebSocket upgrades on `/api/v1/pages/*/collab` (live
co-editing of pages) and allow long-lived connections; with nginx, set
`proxy_http_version 1.1` and the `Upgrade` and `Connection` headers. If
WebSockets are blocked, pages are still edited one person at a time.

The security log and IP blocking use the client address from
`X-Forwarded-For`, read from the right: entries from proxies on private
addresses are skipped, and the next one is taken. If a CDN or another proxy
on a public address sits in front of the one ProWiki sees (for example
Azure Front Door in front of Container Apps), set
`PROWIKI_TRUSTED_PROXY_HOPS=2`, so the CDN's own address is skipped too.
The default, 1, fits a single proxy.

### Docker

```sh
docker run -d --name prowiki --restart unless-stopped -p 8080:8080 \
  -e PROWIKI_DATABASE_URL='postgres://prowiki:change-me@db:5432/prowiki?sslmode=require' \
  -e PROWIKI_BASE_URL=https://prowiki.example.com \
  -e PROWIKI_BOOTSTRAP_ADMIN_EMAIL=you@example.com \
  ghcr.io/clbi/prowiki:latest
```

### Docker Compose

```yaml
services:
  prowiki:
    image: ghcr.io/clbi/prowiki:latest
    restart: unless-stopped
    ports: ["8080:8080"]
    env_file: prowiki.env # secrets stay out of the compose file
```

### Kubernetes

Run one or more replicas of the image behind a Service and an Ingress. Point
the liveness probe at `/healthz` and the readiness probe at `/readyz`.
Keep secrets (database URL, client secrets, SMTP and S3 keys) in a Secret and
load them with `envFrom`. Several replicas can run at once: sessions,
background jobs and rate limits live in Postgres. Live co-editing of pages
keeps each page's room in the replica that serves it, so with more than one
replica turn on session affinity (sticky sessions) for the Ingress, or people
on different replicas edit the page separately and the second save gets a
conflict message.

### Azure Container Apps

[`deploy/azure/`](../deploy/azure/) has Bicep templates for Container Apps,
PostgreSQL Flexible Server, Key Vault, Azure Files and Log Analytics, and
`.github/workflows/azure-deploy.yml` deploys them on every merge to `main`.
Step-by-step guide (Swedish), including a cost estimate: [azure.md](azure.md).

### AWS (ECS Fargate)

[`deploy/aws/`](../deploy/aws/) has Terraform for ECS on Fargate, RDS for
PostgreSQL, Secrets Manager, S3 and an Application Load Balancer with ACM, and
`.github/workflows/aws-deploy.yml` rolls out every new image from `main`.
Step-by-step guide (Swedish), including a cost estimate: [aws.md](aws.md).

### One Ubuntu server

[`deploy/ubuntu/`](../deploy/ubuntu/) runs PostgreSQL, ProWiki and Caddy
(automatic HTTPS) with Docker Compose, with a nightly backup script. Guide
(Swedish): [ubuntu.md](ubuntu.md).

### Own server with managed PostgreSQL (Proxmox + Supabase)

[`deploy/proxmox/`](../deploy/proxmox/) runs only ProWiki, behind Caddy or a
Cloudflare Tunnel, against a managed database such as Supabase's session
pooler, with a systemd timer that pulls every new image from `main`. Guide
(Swedish): [proxmox.md](proxmox.md).

### AWS App Runner and similar

Use the image, set the environment variables as secrets, expose port 8080 and
use `/readyz` as the health check.

### Fly.io

The repository has a `fly.toml` for a small demo: one machine in Stockholm
(`arn`) that runs `ghcr.io/clbi/prowiki:main`, stops when idle and starts on
the next request. Change `app` and `PROWIKI_BASE_URL` to your own app name,
then:

```sh
fly apps create prowiki-demo
fly secrets set --app prowiki-demo \
  PROWIKI_DATABASE_URL='postgres://prowiki:...@db.<ref>.supabase.co:5432/postgres?sslmode=require' \
  PROWIKI_SECRET_KEY="$(openssl rand -base64 32)" \
  PROWIKI_BOOTSTRAP_ADMIN_EMAIL=you@example.com
fly deploy --ha=false
fly logs   # the one-time admin link is logged at first start
```

To deploy from GitHub Actions instead, add the repository secret
`FLY_API_TOKEN` (an org token from the Fly dashboard), plus
`PROWIKI_DATABASE_URL` unless the Fly app already holds that secret.
`.github/workflows/fly-deploy.yml` then creates the app
if needed, generates `PROWIKI_SECRET_KEY` once, and deploys after every new
image from `main` (or when you run it by hand).

Fly machines reach Supabase's direct connection over IPv6. Keep a single
machine (`--ha=false`, `fly scale count 1`) unless you set up sticky sessions
for live co-editing. While the machine is stopped, background jobs such as
recurrences and digests wait; set `min_machines_running = 1` to keep it on.

## 5. First sign-in

- **Local accounts:** on first start, ProWiki creates the bootstrap admin and
  writes a one-time link to the log:

  ```text
  level=WARN msg="the bootstrap admin has no password yet; open this one-time link within 24 hours to set it" email=you@example.com link=https://prowiki.example.com/set-password?token=...
  ```

  Open the link, choose a password, and you are signed in as admin. If the
  link expires, restart ProWiki to get a new one. The link is not logged again
  once the admin has a password.
- **Entra ID or Keycloak:** sign in with the account whose email matches
  `PROWIKI_BOOTSTRAP_ADMIN_EMAIL`; it gets the superadmin role.

Then, as superadmin:

1. Invite users or let them sign in through your identity provider. Change
   roles under **Administration > Users**: superadmins also change system
   settings, admins manage every space, users and groups, members can create
   spaces, guests only see spaces they are added to.
2. Create a space. Pick the ISMS or PIMS template for a management system.
3. Under **Administration > System settings**, set the role of new users to
   guest if users who sign in through the identity provider should not see
   anything until they are added to a space.

### System settings in the app

Superadmins change these under **Administration > System settings** (and API
keys under **AI settings**), without a restart:

| Setting | Environment variable |
| --- | --- |
| App name in the top left corner, on the sign-in page and in the browser tab | `PROWIKI_APP_NAME` |
| Logo (PNG, JPEG, GIF, WebP or SVG, at most 512 KB) | `PROWIKI_LOGO_FILE` (path to the image file) |
| Accent colour for buttons, links and highlights, as `#rrggbb` | `PROWIKI_ACCENT_COLOR` |
| Role of new users | `PROWIKI_DEFAULT_ROLE` |
| Members can create spaces | `PROWIKI_MEMBERS_CAN_CREATE_SPACES` |
| Space types users can create | `PROWIKI_DISABLED_SPACE_TYPES` |
| Session length | `PROWIKI_SESSION_TTL` |
| Largest attachment | `PROWIKI_ATTACHMENT_MAX_MB` |
| Daily digest hour | `PROWIKI_DIGEST_HOUR` |
| Email and password sign-in | `PROWIKI_LOCAL_ACCOUNTS` |
| Security alerts and automatic blocking (shown in the security view) | `PROWIKI_SECURITY_ALERT_THRESHOLD`, `PROWIKI_SECURITY_ALERT_WINDOW_MINUTES`, `PROWIKI_SECURITY_AUTO_BLOCK`, `PROWIKI_SECURITY_BLOCK_MINUTES` |
| Identity providers (Entra ID, Keycloak, other OIDC), including Graph group sync | `PROWIKI_OIDC_*`; providers set there are read-only in the app, others can be added beside them |
| Email (SMTP) | `PROWIKI_SMTP_*` (locked when `PROWIKI_SMTP_HOST` is set) |
| Where new attachments go | `PROWIKI_ATTACHMENT_STORAGE` |
| Attachment storage (S3) | `PROWIKI_S3_*` (locked when `PROWIKI_S3_BUCKET` is set) |
| Attachment storage (server folder) | `PROWIKI_STORAGE_DIR` |
| Attachment storage (SharePoint/OneDrive) | `PROWIKI_SHAREPOINT_*` (locked when `PROWIKI_SHAREPOINT_SITE_URL` or `PROWIKI_SHAREPOINT_DRIVE_ID` is set) |
| Encrypted backups | `PROWIKI_BACKUP_*` (locked when `PROWIKI_BACKUP_TARGET` is set); see [Backups](backup.md) |
| Claude API, OpenAI and Azure OpenAI keys | `PROWIKI_ANTHROPIC_API_KEY`, `PROWIKI_OPENAI_API_KEY`, `PROWIKI_AZURE_OPENAI_API_KEY` |

The environment variable always wins: when it is set, the setting is shown as
locked in the app. Remove the variable to manage the setting in ProWiki.
Passwords and API keys are stored encrypted with `PROWIKI_SECRET_KEY`, which
must be set to save them. With several replicas, a change reaches the others
within a minute.

## 6. Optional: email

Email is used for notifications, daily digests, invites and password resets.
Without it, the in-app inbox still works and admins copy invite links by hand.
Set it up under **Administration > System settings**, where you can also send
a test email, or with environment variables:

```sh
PROWIKI_SMTP_HOST=smtp.example.com
PROWIKI_SMTP_PORT=587
PROWIKI_SMTP_TLS=starttls # or tls (port 465), or none
PROWIKI_SMTP_USERNAME=prowiki@example.com
PROWIKI_SMTP_PASSWORD=<password>
PROWIKI_SMTP_FROM='ProWiki <prowiki@example.com>'
```

Microsoft 365 (`smtp.office365.com`, port 587, SMTP AUTH turned on for the
mailbox), Amazon SES, SendGrid and Postmark all work.

## 7. Optional: attachments in S3, a server folder or SharePoint

By default, attachments are stored in Postgres, which is fine for small
installs. For many or large files, store them in an S3-compatible bucket, a
folder on the server or a SharePoint/OneDrive document library. Set each one
up under **Administration > System settings > Attachment storage**, where
**Test connection** writes, reads and deletes a test file, then choose where
new files go. Files uploaded earlier stay where they are and keep working;
**Move to ...** moves them in the background, or run
`prowiki storage migrate --from db --to sharepoint` on the server
(`prowiki storage status` shows how many files each storage holds). A storage
that still holds files cannot be removed.

### S3

With environment variables:

```sh
PROWIKI_S3_BUCKET=prowiki-files
PROWIKI_S3_REGION=eu-north-1
PROWIKI_S3_ACCESS_KEY_ID=<key>
PROWIKI_S3_SECRET_ACCESS_KEY=<secret>
# MinIO, Cloudflare R2 and other stores:
# PROWIKI_S3_ENDPOINT=https://minio.example.com
# PROWIKI_S3_PATH_STYLE=true
```

The key needs `s3:PutObject`, `s3:GetObject` and `s3:DeleteObject` on the
bucket. Keep the bucket private: ProWiki checks permissions and streams the
files itself.

### Server folder

Set `PROWIKI_STORAGE_DIR=/data/prowiki` (an absolute path; ProWiki creates it)
and `PROWIKI_ATTACHMENT_STORAGE=local`. On Fly.io or Kubernetes, mount a
volume there. With several replicas, every replica must see the same folder,
such as an NFS or SMB share.

### SharePoint or OneDrive

1. In Entra ID, use the app registration you sign in with, or create one.
   Add the Microsoft Graph **application** permission `Sites.Selected` and
   grant admin consent. Then grant the app write access to the site, for
   example with `POST /sites/{site-id}/permissions` in Graph Explorer
   (roles `write`). `Sites.ReadWrite.All` also works but reaches every site.
2. Under Attachment storage > SharePoint or OneDrive, enter the site URL (such
   as `https://contoso.sharepoint.com/sites/ProWiki`), optionally a library
   and folder, and either pick your Entra sign-in provider as the app
   credentials or enter a tenant id, client id and secret.
3. Press **Test connection**, save, and choose SharePoint for new files.

Or with environment variables:

```sh
PROWIKI_ATTACHMENT_STORAGE=sharepoint
PROWIKI_SHAREPOINT_SITE_URL=https://contoso.sharepoint.com/sites/ProWiki
PROWIKI_SHAREPOINT_FOLDER=ProWiki
PROWIKI_SHAREPOINT_PROVIDER=entra   # or the three lines below
# PROWIKI_SHAREPOINT_TENANT_ID=<tenant id>
# PROWIKI_SHAREPOINT_CLIENT_ID=<client id>
# PROWIKI_SHAREPOINT_CLIENT_SECRET=<secret>
```

Files are stored by attachment id, not by their names, and open only through
ProWiki, which checks who may see them. Keep the folder out of reach of
ordinary site members.

## 8. Optional: GitLab

See [GitLab integration](../README.md#gitlab-integration) in the README. The
GitLab server must be able to reach `PROWIKI_BASE_URL`.

## 9. Optional: AI assistant and MCP

Nothing is sent to an AI model until an admin turns it on under
**Administration > AI settings**. Spaces can opt out under their settings.

### Assistant (AWS Bedrock)

1. In the AWS console, under **Amazon Bedrock > Model access**, enable the
   model you want, for example a Claude model, in your region.
2. Give ProWiki AWS credentials with this policy:

   ```json
   {
     "Version": "2012-10-17",
     "Statement": [{
       "Effect": "Allow",
       "Action": ["bedrock:InvokeModel", "bedrock:InvokeModelWithResponseStream"],
       "Resource": "*"
     }]
   }
   ```

   ProWiki uses the standard AWS credential chain: an IAM role on ECS, EKS
   (IRSA or Pod Identity) or EC2, or `AWS_ACCESS_KEY_ID` and
   `AWS_SECRET_ACCESS_KEY` outside AWS. Narrow `Resource` to the model and
   inference profile ARNs once you know them.
3. Under **Administration > AI settings**, turn the assistant on, set the
   region and the model or inference profile id, and choose which write
   actions run without asking the user first.

### Assistant (Claude API, OpenAI, Azure OpenAI or a compatible server)

Choose the provider under **Administration > AI settings** and paste its API
key there (saved encrypted, needs `PROWIKI_SECRET_KEY`), or set the key as an
environment variable:

| Provider | Key variable | Settings |
|---|---|---|
| Claude API | `PROWIKI_ANTHROPIC_API_KEY` | Model (default `claude-opus-5-5`); optional gateway URL |
| OpenAI | `PROWIKI_OPENAI_API_KEY` | Model, such as `gpt-5` |
| OpenAI-compatible (vLLM, Ollama, LiteLLM) | `PROWIKI_OPENAI_API_KEY`, if the server needs one | Model and server URL, such as `http://ollama:11434/v1` |
| Azure OpenAI | `PROWIKI_AZURE_OPENAI_API_KEY` | Resource endpoint, such as `https://my-resource.openai.azure.com`, and the deployment name |

Azure OpenAI is called through its v1 API (`/openai/v1`), so no API version
is needed. Keys are never shown again once saved; the settings page shows
whether each one is set. The model must support tool (function) calling.

Every assistant run is listed on the AI settings page, and every change it
makes is in the audit log as the user who asked.

### MCP for Copilot and other clients

Turn on the MCP server under **Administration > AI settings**. Users create a
personal API token under **API tokens** and connect their client to
`https://prowiki.example.com/mcp`. See [MCP](mcp.md) for client setup.

## 10. Operations

- **Health:** `/healthz` answers when the process runs; `/readyz` when the
  database is reachable.
- **Logs:** JSON to stdout (`PROWIKI_LOG_FORMAT=text` for people). Each
  request has an id in the `X-Request-Id` header and the logs.
- **Backups:** everything is in Postgres (plus the S3 bucket, server folder or SharePoint library if you use one).
  Turn on ProWiki's encrypted backups under System settings > Backups; they
  cover the database and every attachment, and `prowiki backup restore`
  restores them. See [Backups and restore](backup.md). Your provider's
  point-in-time recovery or `pg_dump --schema=prowiki` work too.
- **Upgrades:** pull the new image and restart. Migrations run at startup
  and only move forward; take a backup before upgrading. To run migrations
  as a separate step, set `PROWIKI_MIGRATE_ON_START=false` on the app and run
  the new image once with it set to `true`.
- **Audit log:** every change and admin action is recorded
  and cannot be edited from the app.
- **Security checklist:**
  - `PROWIKI_DEV_MODE` is unset or `false`.
  - `PROWIKI_BASE_URL` starts with `https://`.
  - The database URL uses `sslmode=require` or stricter.
  - `PROWIKI_WEBHOOK_ALLOW_PRIVATE` stays `false` unless webhooks must reach
    internal services.
  - Secrets come from your platform's secret store, not from the image or a
    committed file.
  - `PROWIKI_SECRET_KEY` is a long random value (for example
    `openssl rand -base64 32`). It encrypts the stored GitLab, GitHub and
    Azure DevOps tokens and the passwords and API keys saved under System
    settings; back it up, because they can't be read without it.
