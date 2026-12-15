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
Feature: Security log and alerts
  Superadmins see suspicious activity and security-relevant changes under
  Administration > Security. Suspicious input is logged, not blocked, and
  passwords, tokens and other secrets are never logged.

  @SEC-001
  Scenario: Security events are logged
    Then sign-ins, failed and rate-limited sign-ins, SSO failures, invalid or read-only token use,
      password resets, denied API requests, and changes to users, roles, groups, space members,
      denied groups, restrictions, tokens, OAuth grants, CRM access and settings
      are recorded in a security log that only superadmins can read

  @SEC-002
  Scenario Outline: Suspicious requests are logged
    When someone sends "<request>"
    Then the security log records "<event>" with the client address and, when signed in, the user
    Examples:
      | request                                        | event                  |
      | GET /../../etc/passwd                          | request.path_traversal |
      | GET /.env                                      | request.probe          |
      | a search for <script>alert(1)</script>         | input.xss              |
      | a field containing ' OR '1'='1                 | input.sqli             |
      | a JSON body that does not parse                | request.malformed      |

  @SEC-003
  Scenario Outline: Suspicious uploads are logged
    When someone uploads "<file>" to a page, an item or a support mailbox
    Then the security log records "<event>" and the file is still stored
    Examples:
      | file                               | event                   |
      | a Windows or Linux executable      | upload.executable       |
      | invoice.pdf.exe                    | upload.double_extension |
      | report.pdf holding HTML            | upload.type_mismatch    |
      | an SVG with onload or <script>     | upload.active_content   |

  @SEC-004
  Scenario: Browse and filter the log
    Given I am a superadmin
    When I open Administration > Security
    Then I can filter the log by category, minimum severity, address, time and free text
    And open an entry to see its details

  @SEC-005
  Scenario: Security view with a timeline
    Given I am a superadmin
    When I open Administration > Security
    Then I see events over the last 24 hours, 7 days or 30 days as stacked bars by category
    And clicking a bar shows that period's events in the log
    And I see the addresses with most suspicious events and the blocked addresses

  @SEC-006
  Scenario: Alert on many suspicious events from one address
    Given the alert threshold is 20 events in 10 minutes
    When one address causes 20 attacks, odd uploads or failed sign-ins within 10 minutes
    Then every superadmin gets a security notification, and an email by their notification settings
    And the alert is in the security log
    And the same address raises no new alert within the window

  @SEC-007
  Scenario: Block addresses
    Given automatic blocking is on with 60 minute blocks
    When an address raises an alert
    Then requests from it are refused for 60 minutes, except from superadmins signed in with a session
    And API tokens from a blocked address are refused before they are checked, so guesses are neither tried nor logged
    And a superadmin can block an address by hand for a number of hours and lift any block, recorded in the audit and security logs
    And private, loopback and the superadmin's own addresses cannot be blocked
    And with several servers each alert is raised and sent once

  @SEC-008
  Scenario: Retention
    Then security log entries older than a year are deleted

  @SEC-009
  Scenario: The log cannot be flooded
    When one address causes more than 30 suspicious or sign-in events in a minute
    Then one "security.throttled" entry is written and further events from it are not logged that minute
    And admin changes are always logged

  @SEC-010
  Scenario: The client address cannot be faked
    Given ProWiki runs behind a reverse proxy
    Then the address logged and blocked is the one the proxy adds to X-Forwarded-For
    And entries added by proxies on private addresses are skipped
    And with PROWIKI_TRUSTED_PROXY_HOPS=2 the address a CDN in front of the proxy adds is skipped too
    And a Fly-Client-IP header is only trusted on Fly.io, where Fly's proxy sets it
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

  @OPS-014
  Scenario: Restore an older backup over an upgraded database
    Given the database is on a newer version than the backup
    When I run "prowiki backup restore --replace"
    Then the database is emptied and rolled back to the backup's version before the backup is loaded

  @OPS-013
  Scenario: Damaged or incomplete backups are detected
    When a part is missing, cut short or changed, or the passphrase is wrong
    Then the restore stops before changing anything, migrations included, and names the problem
```

## New versions

```gherkin
Feature: Open tabs survive a deploy

  @OPS-015
  Scenario: A tab from the previous version opens a screen
    Given ProWiki was open in a tab before a new version was deployed
    When I open a screen whose code was split out, such as an item or a page
    Then the page reloads once and shows the screen from the new version

  @OPS-016
  Scenario: No reload loop
    Given the page reloaded for a missing code chunk less than 30 seconds ago
    When a code chunk fails to load again
    Then the error is shown instead of another reload
```
