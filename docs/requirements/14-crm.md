# Sales CRM

See [Sales CRM](../guide/crm.md).

## Access

```gherkin
Feature: CRM access
  The CRM lives in CRM spaces (space type "Sales CRM"); space membership
  decides who reaches each one.

  @CRM-001 @retired
  Scenario: Closed by default for everyone (replaced by @CRM-008)

  @CRM-002 @retired
  Scenario: Only superadmins grant access (replaced by @CRM-009)

  @CRM-003 @retired
  Scenario: CRM roles (replaced by @CRM-010)

  @CRM-004 @retired
  Scenario: Revoking closes at once (replaced by @CRM-011)

  @CRM-005 @retired
  Scenario: Space roles give no CRM access (CRM access is now a space role)

  @CRM-006
  Scenario: Kept out of search and the activity feed
    Then CRM records never appear in search or the activity feed

  @CRM-007
  Scenario: Audited
    Then every change to a CRM record is written to the audit log, with its CRM space

  @CRM-008
  Scenario: Several CRM spaces, each its own CRM
    When I create a space of type "Sales CRM"
    Then it starts with the default pipeline stages and no records
    And organizations, contacts, deals, activities and stages in one CRM space never show in another
    And a record cannot link to a record in another CRM space

  @CRM-009
  Scenario: Members reach the CRM
    Given Anna is not a member of the CRM space SALES
    Then she cannot open its CRM
    When a space admin adds Anna as a member
    Then Anna sees SALES under Sales in the left menu and can open its CRM

  @CRM-010
  Scenario Outline: Space roles in a CRM space
    Given I am a "<role>" in a CRM space
    Then I can <can>
    Examples:
      | role   | can                                                                |
      | viewer | read organizations, contacts, deals and activities                 |
      | editor | also add and change records, move deals and plan or log activities |
      | admin  | also delete records, change the pipeline stages and erase personal data |

  @CRM-011
  Scenario: Leaving closes at once
    When I am removed from the CRM space
    Then my next request to its CRM is refused

  @CRM-012
  Scenario: Other space types have no CRM
    Then a product, team or other non-CRM space has no CRM

  @CRM-013
  Scenario: The old global CRM moved into a CRM space
    Given an install that used the CRM before CRM spaces
    When it upgrades
    Then its records are in a CRM space named "Sales CRM" (key CRM, or SALES if CRM was taken)
    And everyone who had a CRM role is a member with the same role, a manager becoming admin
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

  @CRM-080 @retired
  Scenario: Tools follow the CRM role (replaced by @CRM-083)

  @CRM-083
  Scenario: Tools follow roles in CRM spaces
    Given I am in no CRM space
    Then the crm_* MCP tools are not offered to me at all
    Given I am at most a viewer in my CRM spaces
    Then I get only the read tools
    Given I am an editor or admin in a CRM space
    Then I also get crm_save_organization, crm_save_contact, crm_save_deal and crm_save_activity
    And each call is checked against my role in its own space

  @CRM-084
  Scenario: Tools work in one CRM space
    Given I am a member of the CRM spaces SALES and NORTH
    When a crm_* tool is called without a space
    Then it asks for the space and names SALES and NORTH
    Given I am in only one CRM space
    Then the tools use it without a space

  @CRM-081
  Scenario: Deletes and stages stay in the web UI
    Then deleting records and changing pipeline stages are not available through MCP

  @CRM-082
  Scenario: Role checked on every call
    Given I am removed from the CRM space while my MCP client is connected
    Then the next CRM tool call is refused
```

## Right to erasure

```gherkin
Feature: Erasing a contact's personal data
  So that we can answer a request to be forgotten (GDPR Art. 17)

  @CRM-085
  Scenario: Only space admins erase
    Given I am an editor in the CRM space SALES
    Then I cannot erase a contact or read the erasure log

  @CRM-086
  Scenario: Erasing a contact
    Given the contact "Lena Ek" with an activity only about her, a deal and a shared activity on that deal
    When a space admin erases her under the case reference "DSR-1"
    Then the contact and the activity only about her are deleted
    And the deal and the shared activity no longer link to her
    And the deal keeps its value, stage and status
    And her full name, email and phone are replaced with "[erased]" in the space's titles, subjects and notes

  @CRM-087
  Scenario: Preview before erasing
    When a space admin starts erasing a contact
    Then they see how many activities go, links are removed, texts are blanked and audit entries are redacted
    And they must give a case reference and type the contact's name to confirm

  @CRM-088
  Scenario: The audit history is redacted
    When a contact is erased
    Then the space's CRM audit entries no longer hold her name, email, phone or other values about her
    And who changed what and when stays
    And the audit log still refuses changes outside an erasure

  @CRM-089
  Scenario: The erasure is logged without personal data
    When a contact is erased
    Then the Erasures tab lists who erased, when, the case reference and the counts
    And the audit log and the security log record the erasure without naming the person

  @CRM-090
  Scenario: Linked to the data subject request
    Given the data subject request PIMS-12 that I can edit
    When I erase a contact with the request item PIMS-12
    Then PIMS-12 gets a comment about the erasure that does not name the person
    Given a request item I cannot see or edit
    Then the erasure is refused

  @CRM-091
  Scenario: Not through MCP
    Then erasing personal data is not available through MCP or the assistant
```
