# Automation and integrations

See [Integrations and automation](../guide/integrations.md), ADR
[0006](../adr/0006-gitlab-webhooks.md) and [0008](../adr/0008-api-first-and-audit.md).

## Automation rules

```gherkin
Feature: Automation rules
  As a space admin
  I want rules of the form "when X, if condition, do Y"
  So that routine moves happen by themselves

  @AUTO-001
  Scenario Outline: Triggers
    Given a rule with the trigger "<trigger>"
    When <event>
    Then the rule runs
    Examples:
      | trigger                   | event                                         |
      | item created              | an item is created in the space               |
      | item transitioned         | an item moves (optionally: to a given status) |
      | gitlab.branch.created     | GitLab reports a new branch naming an item    |
      | gitlab.mr.opened          | a merge request naming an item is opened      |
      | gitlab.mr.merged          | that merge request is merged                  |
      | gitlab.mr.closed          | that merge request is closed                  |
      | gitlab.pipeline.failed    | a pipeline on a linked merge request fails    |
      | gitlab.pipeline.succeeded | that pipeline succeeds                        |
      | webhook.received          | a generic inbound webhook matches an item (optionally: a given webhook and event) |

  @AUTO-002
  Scenario: Condition in the query language
    Given a rule with the condition "type = bug"
    When a story triggers it
    Then the rule is skipped and the run log says why

  @AUTO-003
  Scenario Outline: Actions
    When a rule runs with the action "<action>"
    Then <result>
    Examples:
      | action    | result                                                       |
      | transition| the item moves to the status, if the workflow allows it      |
      | assign    | the item is assigned to a user, the reporter, or nobody      |
      | add_label | the label is added                                           |
      | comment   | a comment is added, with placeholders such as {{url}}, {{ref}}, {{title}} and {{user}} filled in |
      | update    | fields are set, with placeholders converted to the field type |

  @AUTO-004
  Scenario: Rules cannot loop forever
    Given rule A's action triggers rule B, which triggers rule A
    Then automation stops after a depth of 3

  @AUTO-005
  Scenario: Recent runs
    When I open Recent runs
    Then I see what each rule did and why it was skipped or failed

  @AUTO-006
  Scenario: Invalid rules are refused
    When I save a rule with a target status filter on a trigger other than "item transitioned",
      or a webhook filter on a trigger other than "webhook.received"
    Then the rule is refused with an explanation
```

## GitLab webhooks

```gherkin
Feature: GitLab connection
  As a product manager
  I want GitLab events to link and move items
  So that developers can stay in GitLab

  @GL-001
  Scenario: Add a connection
    Given I am a space admin
    When I add a GitLab connection under Settings > GitLab
    Then I see a webhook URL and a secret token
    And the secret is shown only once and only its hash is stored

  @GL-002
  Scenario: Verify the token
    When GitLab posts to the webhook URL
    Then the request is accepted only if X-Gitlab-Token matches the secret (constant-time comparison)
    And requests to a disabled connection are refused

  @GL-003
  Scenario: Detect item keys
    Given a branch "feature/PAY-6-swish", a merge request titled "PAY-6: Swish" or a commit message "fix PAY-6"
    When GitLab sends push, merge request or pipeline events
    Then the branch, merge request or commit is linked to PAY-6 and shown on the item with its state

  @GL-004
  Scenario: Events drive automation
    Given the rule "when a merge request is merged, move to Done"
    When a merge request naming PAY-6 is merged
    Then PAY-6 moves to Done

  @GL-005
  Scenario: Delivery log and replay
    When I open the delivery log
    Then every delivery is stored with payload and outcome
    And I can replay a delivery

  @GL-006
  Scenario: Archived spaces pause webhooks
    Given the space is archived
    Then incoming GitLab and generic webhooks are not processed
```

## Issue sync with GitLab, GitHub and Azure DevOps

```gherkin
Feature: Issue sync
  As a product manager
  I want stories to appear as issues in the developers' tracker
  So that we work in our own tools but stay in step

  Background:
    Given PROWIKI_SECRET_KEY is set
    And a space admin connected a GitLab project, GitHub repository or Azure DevOps project with an access token

  @SYNC-001
  Scenario: Token is stored encrypted
    Then the access token is stored encrypted and never returned

  @SYNC-002
  Scenario: Send item types automatically
    Given the type Story is set to sync
    When a story is created
    Then an issue is created in the tracker with a link back to the item

  @SYNC-003
  Scenario: Send a single item
    When I click "Create issue in GitLab" (or GitHub, Azure DevOps) on any item
    Then an issue is created and shown on the item with its state

  @SYNC-004
  Scenario: ProWiki owns title, description and labels
    When I change the title, description or labels in ProWiki
    Then the issue is updated (description as Markdown, or HTML in Azure DevOps)
    And changes made to those in the tracker are overwritten

  @SYNC-005
  Scenario: Status both ways
    When the item moves to a done status
    Then the issue is closed, and moving it back reopens it
    When the issue is closed or reopened in the tracker
    Then the item moves accordingly within about two minutes (polling, no public address needed)

  @SYNC-006
  Scenario: Azure DevOps work item type
    Given an Azure DevOps connection
    Then I choose the work item type (User Story by default) and its done and active states are found automatically

  @SYNC-007
  Scenario: Stop syncing
    When I click Stop syncing on an item
    Then the issue is kept but no longer updated
```

## Inbound webhooks

```gherkin
Feature: Generic inbound webhooks

  @WH-001
  Scenario: Named endpoint with a secret
    Given I am a space admin
    When I create an inbound webhook under Settings > Webhooks
    Then I get a URL and a secret, and requests without the right secret are refused

  @WH-002
  Scenario: Map the payload
    Given the mapping reads the event from "$.event" and the item key from "$.issue.key"
    When a JSON payload arrives
    Then the matching item is found by key, or by a custom field value
    And automation rules with the trigger "webhook.received" run for it

  @WH-003
  Scenario: Create an item when nothing matches
    Given the webhook creates "Incident: {{title}}" when no item matches
    When a payload with title "DB down" arrives
    Then an item "Incident: DB down" is created

  @WH-004
  Scenario: Deliveries are logged
    Then each inbound delivery is stored with its payload and outcome
```

## Outbound webhooks

```gherkin
Feature: Outbound webhooks

  @OUT-001
  Scenario Outline: Subscribe to events
    Given a subscription for "<event>"
    When that event happens in the space
    Then a POST is sent to the subscribed URL with the event as JSON
    Examples:
      | event             |
      | item.created      |
      | item.updated      |
      | item.transitioned |
      | item.commented    |
      | item.deleted      |
      | page.created      |
      | page.updated      |

  @OUT-002
  Scenario: Signed requests
    Then each request has the headers X-ProWiki-Event, X-ProWiki-Delivery (stable across retries)
      and X-ProWiki-Signature "t=<unix seconds>,v1=<hex HMAC-SHA256 of "<t>.<body>">"

  @OUT-003
  Scenario: Retries with backoff
    Given the endpoint answers 500
    Then the send is retried with backoff, the last try about 20 minutes after the first
    And the delivery log shows the attempts, response code and last error, and I can retry

  @OUT-004
  Scenario: Test event
    When I click Send test event
    Then a signed test event is sent and its result shown

  @OUT-005
  Scenario: Private addresses are refused
    Given PROWIKI_WEBHOOK_ALLOW_PRIVATE is false
    When a webhook URL resolves to a private or loopback address
    Then the send is refused
```

## REST API and exports

```gherkin
Feature: REST API

  @API-001
  Scenario: API first
    Then every action in the web app is available under /api/v1, which the React app itself uses
    And the API is described in /api/v1/openapi.yaml

  @API-002
  Scenario: Same rules everywhere
    Then the UI, REST API, MCP, assistant and search apply the same permission checks in the service layer

  @API-003
  Scenario: Errors
    Then errors are JSON with a code and a message, and use 400, 401, 403, 404 and 409 consistently
```

```gherkin
Feature: Exports

  @EXP-001
  Scenario: Registers to Excel and CSV
    Then item lists, the risk register, controls, the Statement of Applicability and the page register
      can be exported to Excel (XLSX) and CSV, with the viewer's permissions applied

  @EXP-002
  Scenario: Whole space
    Given I am a space admin
    When I export the space
    Then I get a ZIP with its pages, items and attachments
```
