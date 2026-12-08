# Sales CRM

See [Sales CRM](../guide/crm.md).

> **In progress (December 2026):** the CRM is being changed from a separate
> module with its own CRM roles into a space type, so that access follows
> space roles. The scenarios below describe the behaviour on `main` today.
> When that work lands, update the access scenarios (`@CRM-001` to
> `@CRM-006`) and the AI/search scenarios, and mark replaced ones `@retired`.

## Access

```gherkin
Feature: CRM access
  The CRM is separate from spaces and needs an explicit grant.

  @CRM-001 @in-progress
  Scenario: Closed by default for everyone
    Given nobody has been granted a CRM role
    Then nobody sees Sales CRM, including admins and superadmins

  @CRM-002 @in-progress
  Scenario: Only superadmins grant access
    Given I am a superadmin
    When I give Anna the CRM role "editor" under Administration > CRM access
    Then Anna sees Sales CRM in the left menu
    And an admin who is not a superadmin cannot grant or revoke CRM roles

  @CRM-003 @in-progress
  Scenario Outline: CRM roles
    Given I have the CRM role "<role>"
    Then I can <can>
    Examples:
      | role    | can                                                                                   |
      | viewer  | read organizations, contacts, deals and activities                                    |
      | editor  | also add and change records, move deals and plan or log activities                    |
      | manager | also delete records and change the pipeline stages                                    |

  @CRM-004 @in-progress
  Scenario: Revoking closes at once
    When a superadmin revokes my CRM role
    Then my next CRM request is refused

  @CRM-005 @in-progress
  Scenario: Space roles give no CRM access
    Given I am a space admin of every space
    But I have no CRM role
    Then I cannot open the CRM

  @CRM-006 @in-progress
  Scenario: Kept out of search and the activity feed
    Then CRM records never appear in search or the activity feed

  @CRM-007
  Scenario: Audited
    Then grants, revocations and every change to a CRM record are written to the audit log
```

## Pipeline and deals

```gherkin
Feature: Pipeline

  @CRM-020
  Scenario: Board of open deals
    When I open the pipeline
    Then open deals are cards in stage columns
    And each column shows the number of deals, their total value and the stage's win probability
    And above the board are the pipeline value and the weighted forecast
      (each deal's value times its stage's probability, summed per currency)

  @CRM-021
  Scenario: Move deals
    Given I am a CRM editor
    When I drag a card to another column or within a column
    Then the deal changes stage or order
    And while dragging, Won and Lost drop zones appear

  @CRM-022
  Scenario: Next step on cards
    Then a card shows the deal's next planned activity, red when overdue and amber when due today
    And a deal with nothing planned shows "No next step"

  @CRM-023
  Scenario: Filter
    Then I can filter by text or show only my own deals

  @CRM-024
  Scenario: A deal
    Then a deal has a value and currency, an organization, a contact person, an owner and an expected close date
    And the stage path moves it with one click
    And Won, Lost (with an optional reason) and Reopen close and reopen it
    And picking a contact fills in their organization

  @CRM-025
  Scenario: Viewers cannot change
    Given I am a CRM viewer
    Then I cannot drag cards or change deals
```

## Organizations, contacts and activities

```gherkin
Feature: Organizations, contacts and activities

  @CRM-040
  Scenario: Organization page
    Then it lists its people, deals and every activity on the organization, its contacts and its deals

  @CRM-041
  Scenario: Contact page
    Then it lists the person's deals and activities

  @CRM-042
  Scenario: Deleting keeps deals
    Given I am a CRM manager
    When I delete an organization or contact
    Then their deals are kept

  @CRM-043
  Scenario: Activities
    When I plan a call, meeting, email or task with a due time, or log a note
    Then it shows on the deal, contact or organization
    And ticking it marks it done and moves it to the history
    And the Activities tab lists my planned activities, or everyone's, across all deals
```

## Stages

```gherkin
Feature: Pipeline stages

  @CRM-060
  Scenario: Default stages
    Given a new install
    Then the stages are New lead, Contacted, Needs analysed, Proposal sent and Negotiation

  @CRM-061
  Scenario: Manage stages
    Given I am a CRM manager
    Then I can rename, reorder, set win probability and add stages

  @CRM-062
  Scenario: Delete only empty stages
    When I delete a stage that holds deals
    Then it is refused
```

## AI and MCP

```gherkin
Feature: CRM through the assistant and MCP

  @CRM-080 @in-progress
  Scenario: Tools follow the CRM role
    Given I have no CRM role
    Then the crm_* MCP tools are not offered to me at all
    Given I am a CRM viewer
    Then I get only the read tools
    Given I am a CRM editor or manager
    Then I also get crm_save_organization, crm_save_contact, crm_save_deal and crm_save_activity

  @CRM-081
  Scenario: Deletes and stages stay in the web UI
    Then deleting records and changing pipeline stages are not available through MCP

  @CRM-082
  Scenario: Role checked on every call
    Given my CRM role is revoked while my MCP client is connected
    Then the next CRM tool call is refused
```
