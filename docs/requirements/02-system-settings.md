# System settings

Settings that used to be environment-only can be changed in the app by a
superadmin. See [deployment guide, System settings](../deployment.md#system-settings-in-the-app).

```gherkin
Feature: System settings in the app
  As a superadmin
  I want to change server settings without a restart
  So that I can run ProWiki without editing the deployment

  Background:
    Given I am a superadmin

  @SYS-001
  Scenario: Only superadmins reach system settings
    Given I am an admin but not a superadmin
    When I open Administration > System settings or AI settings
    Then access is refused

  @SYS-002
  Scenario Outline: Settings available in the app
    When I open System settings
    Then I can change "<setting>", which defaults to the environment variable <env>
    Examples:
      | setting                     | env                               |
      | Role of new users           | PROWIKI_DEFAULT_ROLE              |
      | Members can create spaces   | PROWIKI_MEMBERS_CAN_CREATE_SPACES |
      | Session length              | PROWIKI_SESSION_TTL               |
      | Largest attachment          | PROWIKI_ATTACHMENT_MAX_MB         |
      | Daily digest hour           | PROWIKI_DIGEST_HOUR               |
      | Email and password sign-in  | PROWIKI_LOCAL_ACCOUNTS            |
      | Identity providers          | PROWIKI_OIDC_*                    |
      | Email (SMTP)                | PROWIKI_SMTP_*                    |
      | Where new attachments go    | PROWIKI_ATTACHMENT_STORAGE        |
      | Attachment storage (S3)     | PROWIKI_S3_*                      |
      | Attachment storage (folder) | PROWIKI_STORAGE_DIR               |
      | Attachment storage (SharePoint) | PROWIKI_SHAREPOINT_*          |
      | Claude API, OpenAI, Azure OpenAI keys (on AI settings) | PROWIKI_ANTHROPIC_API_KEY, PROWIKI_OPENAI_API_KEY, PROWIKI_AZURE_OPENAI_API_KEY |

  @SYS-003
  Scenario: Environment variable wins and locks the setting
    Given PROWIKI_SMTP_HOST is set in the environment
    When I open System settings
    Then the SMTP settings are shown as locked and cannot be changed in the app

  @SYS-004
  Scenario: Database value overrides the environment default
    Given PROWIKI_SESSION_TTL is not set
    When I set the session length to 8 hours in the app
    Then new sessions last 8 hours without a restart

  @SYS-005
  Scenario: Secrets are sealed and never returned
    Given PROWIKI_SECRET_KEY is set
    When I save an SMTP password, an AI API key or an OIDC client secret
    Then it is stored encrypted with PROWIKI_SECRET_KEY
    And it is never returned by the API nor written to the audit log
    And the page only shows whether a value is set

  @SYS-006
  Scenario: Secrets need the secret key
    Given PROWIKI_SECRET_KEY is not set
    When I try to save a secret
    Then the save is refused with a message that the secret key is required

  @SYS-007
  Scenario: Changes reach every replica
    Given ProWiki runs with several replicas
    When I change a setting on one replica
    Then the other replicas apply it within a minute

  @SYS-008
  Scenario: Test email
    Given SMTP is configured
    When I send a test email
    Then an email is sent to me and failures are shown with the server's error

  @SYS-009
  Scenario: Some settings stay environment-only
    Then PROWIKI_WEBHOOK_ALLOW_PRIVATE, PROWIKI_SECRET_KEY, PROWIKI_BASE_URL and the database URL
      can only be set in the environment

  @SYS-010
  Scenario: Setting changes are audited
    When I change a setting
    Then the audit log records who changed which setting, without secret values
```

## Attachment storage

```gherkin
Feature: Choose where attachments are stored
  As a superadmin
  I want to keep files in Postgres, a server folder, S3 or SharePoint
  So that files live where the organisation manages its documents

  @SYS-030
  Scenario: Choose the storage for new files
    Given the S3 bucket and the SharePoint library are set up
    When I choose SharePoint under Attachment storage
    Then new attachments on pages, items and support emails are stored in SharePoint
    And files uploaded before stay where they are and still open

  @SYS-031
  Scenario: A storage must be set up before it is chosen
    Given no server folder is set
    Then I cannot choose the server folder for new files

  @SYS-032
  Scenario: Test a storage's settings
    When I enter SharePoint settings and press Test connection
    Then ProWiki signs in to Microsoft Graph, writes, reads and deletes a test file
    And I see the error from Microsoft if it fails

  @SYS-033
  Scenario: SharePoint uses the sign-in app registration
    Given an Entra identity provider is set up
    When I pick it as the app credentials for SharePoint
    Then ProWiki uses its tenant, client id and secret, and no second secret is stored

  @SYS-034
  Scenario: Move existing files
    Given 120 files are in Postgres and new files go to SharePoint
    When I press "Move to SharePoint or OneDrive"
    Then the files are moved in the background, each checked against its checksum
    And the page shows how many were moved and how many failed
    And only one move runs at a time

  @SYS-035
  Scenario: A storage that holds files keeps its settings
    Given 3 files are in the S3 bucket
    When I try to remove the S3 settings
    Then I am told to move the files first
```

## Backups

```gherkin
Feature: Encrypted backups
  As a superadmin
  I want ProWiki to back itself up, encrypted, to storage we control
  So that we can recover everything after a mistake or an outage

  @SYS-036
  Scenario: Turn on scheduled backups
    Given the S3 bucket is set up under Attachment storage
    When I choose to save backups in the S3 bucket every day at 02:00 UTC, keeping the latest 14
    And I generate a passphrase and confirm that I have saved it somewhere safe
    Then every day at 02:00 UTC the whole database and every attachment are backed up
    And each backup is encrypted with the passphrase before it leaves the server
    And it is saved in a backups folder in the bucket

  @SYS-037
  Scenario: The passphrase is never shown again
    Given a backup passphrase is saved
    When I open the system settings
    Then I only see that a passphrase is saved
    And I am warned that backups cannot be restored without it and that a lost passphrase makes them useless

  @SYS-038
  Scenario: Back up now and see the history
    When I press "Back up now"
    Then a backup runs in the background
    And the history shows when each backup ran, who started it, its size and whether it succeeded

  @SYS-039
  Scenario: Old backups are deleted
    Given 14 backups are kept
    When the 15th backup succeeds
    Then the oldest backup's files are deleted and the history marks it as deleted
    And failed backups never cause a good backup to be deleted

  @SYS-040
  Scenario: A failed backup is reported
    When a backup fails, such as because the storage cannot be reached
    Or a backup makes no progress for ten minutes, such as when the server restarts or a storage call hangs
    Then every superadmin gets a notification, and an email if they want instant email
    And the failure is in the backup history and the security log

  @SYS-041
  Scenario: The backup storage keeps its settings
    Given backups go to the server folder
    When I try to remove the server folder's settings
    Then I am told that backups need it

  @SYS-042
  Scenario: Backup settings from the environment
    Given PROWIKI_BACKUP_TARGET is set, with the passphrase and optionally the schedule, hour and number to keep
    Then the backup settings are locked in the app to those values
    And PROWIKI_BACKUP_PASSPHRASE on its own leaves the saved settings alone and is only used to restore
```

## Branding

```gherkin
Feature: Theming and branding
  As an organisation
  I want ProWiki to show our name, logo and colours

  @SYS-020
  Scenario: Organisation name and logo
    Given I am a superadmin
    When I set the app name (at most 40 characters) and upload a logo (PNG, JPEG, GIF, WebP or SVG, at most 512 KB)
    Then every user sees them in the app shell, on the sign-in page and in the browser tab
    And PROWIKI_APP_NAME and PROWIKI_LOGO_FILE lock them like other system settings

  @SYS-043
  Scenario: Organisation accent colour
    Given I am a superadmin
    When I choose an accent colour under Name, logo and colour
    Then the page previews it before I save
    And once saved the app shell, buttons, links and highlights take its hue for every user, also on the sign-in page
    And their lightness stays as in the default theme, in both light and dark mode, so text keeps its contrast
    And very strong colours are toned down and "Use the default colour" brings the ink-indigo theme back
    And PROWIKI_ACCENT_COLOR (#rrggbb) locks the setting like other system settings

  @SYS-044
  Scenario: Light and dark mode
    Given I am signed in
    When I press the moon or sun button in the top bar
    Then the app switches between the light look (soft cards on a pale page) and the dark look (glass cards on a glowing night background)
    And my browser remembers the choice
    And until I choose, the app follows my operating system's light or dark setting
```
