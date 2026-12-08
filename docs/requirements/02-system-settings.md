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
      | Attachment storage (S3)     | PROWIKI_S3_*                      |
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

## Branding

```gherkin
Feature: Theming and branding
  As an organisation
  I want ProWiki to show our name, logo and colours

  @SYS-020 @in-progress
  Scenario: Organisation branding
    # Being built in a parallel pull request. Update this scenario when it lands.
    Given I am a superadmin
    When I set the organisation name, logo and accent colour
    Then every user sees them in the app shell and on the sign-in page
```
