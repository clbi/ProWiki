# Platform, audit and operations

See the [deployment guide](../deployment.md), ADR
[0001](../adr/0001-single-go-binary.md), [0002](../adr/0002-postgres-only.md)
and [0008](../adr/0008-api-first-and-audit.md).

## Audit log

```gherkin
Feature: Audit log
  As an auditor
  I want every change recorded and unchangeable
  So that ProWiki itself meets the controls it helps manage

  @AUD-001
  Scenario: Every change is recorded
    When anything changes data or settings
    Then the audit log records who, when, what, before and after, and the source
      (ui, api, webhook, mcp, ai, scim, import, system)

  @AUD-002
  Scenario: Append-only
    When anyone, including the application itself, tries to update or delete an audit entry
    Then the database refuses it

  @AUD-003
  Scenario: Recorded in the same transaction
    Then a change and its audit entry are committed together or not at all

  @AUD-004
  Scenario: Secrets are not audited
    Then passwords, tokens, API keys and client secrets never appear in audit entries

  @AUD-005
  Scenario: Kept after deletion
    When a space is deleted
    Then its audit entries are kept and the deletion is recorded
```

## Security log

```gherkin
Feature: Security log

  @SEC-001 @in-progress
  Scenario: Security events are logged
    # Being built in a parallel pull request. Update this scenario when it lands.
    Then sign-ins, failed sign-ins, sign-outs, password changes, token creation and revocation,
      and role changes are recorded in a security log that superadmins can read
```

## Mobile and accessibility

```gherkin
Feature: Works on phones and tablets
  Native apps are a non-goal; the web UI must work well on small screens.

  @MOB-001
  Scenario: Navigation drawer
    Given a screen narrower than the large breakpoint
    Then the left menu is a drawer opened from the top bar
    And it closes when I navigate

  @MOB-002
  Scenario Outline: Usable on a phone
    Given a phone-sized screen
    When I open "<screen>"
    Then it is readable and usable without horizontal page scrolling
    Examples:
      | screen          |
      | Home            |
      | Page tree       |
      | A page          |
      | An item         |
      | Board           |
      | Risk register   |
      | Report form     |

  @MOB-003
  Scenario: Keyboard and screen readers
    Then interactive controls are reachable by keyboard and icons have accessible labels or are hidden from screen readers

  @MOB-004
  Scenario: English only
    Then the UI is in English
```

## Deployment and operations

```gherkin
Feature: One container, Postgres only

  @OPS-001
  Scenario: Single binary
    Then ProWiki is one Go binary with the React app embedded, in a distroless container under 50 MB
      that runs as non-root

  @OPS-002
  Scenario: Postgres is the only dependency
    Then ProWiki needs only PostgreSQL 15 or later, self-hosted or managed (RDS, Supabase)
    And jobs, sessions, attachments (by default), search and the scheduler all use Postgres

  @OPS-003
  Scenario: Migrations
    When ProWiki starts with PROWIKI_MIGRATE_ON_START not false
    Then embedded migrations run forward only
    And with it false, migrations can be run as a separate step

  @OPS-004
  Scenario: Health
    Then /healthz answers when the process runs and /readyz when the database is reachable

  @OPS-005
  Scenario: Logs and request ids
    Then logs are JSON on stdout (text with PROWIKI_LOG_FORMAT=text)
    And each request has an id in the X-Request-Id header and the logs

  @OPS-006
  Scenario: Several replicas
    Given several replicas share one database
    Then background jobs and scheduled work run once, using database locks (SKIP LOCKED)
    And setting changes reach every replica within a minute

  @OPS-007
  Scenario: Configuration by environment
    Then ProWiki is configured with environment variables, and a superadmin can change many settings in the app

  @OPS-008
  Scenario: Attachments in S3
    Given PROWIKI_S3_* is set (AWS S3, MinIO, Cloudflare R2 and other stores)
    Then new attachments are stored in the bucket instead of Postgres

  @OPS-010
  Scenario: Move attachments between storages from the command line
    When I run "prowiki storage migrate --from s3 --to sharepoint"
    Then every file in S3 is copied to SharePoint, checked against its checksum and removed from S3
    And "prowiki storage status" shows how many files each storage holds

  @OPS-009
  Scenario: Version command
    When I run "prowiki version"
    Then it prints the version and exits
```

## Security requirements

```gherkin
Feature: Secure defaults

  @SECR-001
  Scenario: Production checks
    Then in production PROWIKI_DEV_MODE is off, PROWIKI_BASE_URL uses https
      and the database URL uses sslmode=require or stricter

  @SECR-002
  Scenario: Server-side request forgery protection
    Given PROWIKI_WEBHOOK_ALLOW_PRIVATE is false
    Then outbound webhooks, imports and OAuth client metadata fetches refuse private and loopback addresses

  @SECR-003
  Scenario: Encrypted secrets
    Then GitLab, GitHub and Azure DevOps tokens, mailbox passwords, SMTP passwords, AI keys
      and OIDC client secrets are encrypted with PROWIKI_SECRET_KEY

  @SECR-004
  Scenario: Hashed credentials
    Then passwords are Argon2id hashes, and API tokens, webhook secrets, password links and sessions are stored as hashes

  @SECR-005
  Scenario: Permission checks in the service layer
    Then every entry point (UI, REST API, MCP, assistant, search, exports, embeds, notifications)
      applies the same permission rules, and "not found" is answered for content the caller may not see

  @SECR-006
  Scenario: Supply chain
    Then CI builds SBOMs (SPDX and CycloneDX) for the image and the source

  @SECR-007 @planned
  Scenario: Personal data minimisation
    When a user is deleted
    Then their history is anonymised
```

## Quality gates

```gherkin
Feature: Continuous integration

  @CI-001
  Scenario: Every pull request
    Then CI runs the web lint, typecheck, tests and build,
      gofmt, go vet, Go tests with the race detector, builds the image, checks its size and smoke tests it
```

## Restore from a backup

```gherkin
Feature: Restore a backup
  As an operator
  I want to restore ProWiki from an encrypted backup
  So that I can recover after losing the database

  @OPS-011
  Scenario: Restore into an empty database
    Given an empty Postgres database
    And the backup's files downloaded to a folder
    When I run "prowiki backup restore --from <folder>" with the passphrase and the old PROWIKI_SECRET_KEY
    Then the database is migrated to the backup's version, every table is loaded in one transaction
    And attachments go back to their storage, or into the database when that storage cannot be reached
    And newer migrations are applied and the restore is recorded in the security log

  @OPS-012
  Scenario: Restore refuses to overwrite by accident
    Given the database already has users
    When I run "prowiki backup restore" without --replace
    Then nothing is changed and I am told to use an empty database or --replace

  @OPS-013
  Scenario: Damaged or incomplete backups are detected
    When a part is missing, cut short or changed, or the passphrase is wrong
    Then the restore stops before committing anything and names the problem
```
