# Spaces

A space holds pages and items, like a Jira project and a Confluence space in
one. Space types live in one registry (`internal/spacetypes`); see
[CONTEXT.md](../../CONTEXT.md).

## Creating spaces and space types

```gherkin
Feature: Create a space
  As a member
  I want to create a space of the right type
  So that it starts with useful item types, workflows and pages

  @SPACE-001
  Scenario: Who can create spaces
    Given "members can create spaces" is off
    When a member tries to create a space
    Then it is refused
    But an admin can still create spaces
    And guests can never create spaces

  @SPACE-002
  Scenario: Key and name
    When I create a space with the name "Payments" and the key "PAY"
    Then the space exists and its items get keys such as "PAY-1"
    And I become a space admin of it
    And a key that is already in use is refused

  @SPACE-003
  Scenario Outline: Space types decide what a new space starts with
    When I create a space of type "<type>"
    Then it starts with <content>
    And its navigation shows <sections>
    Examples:
      | type              | content                                                                                   | sections                     |
      | Product           | initiative, epic, story, task, bug, risk and milestone types on a delivery workflow       | standard sections            |
      | Ideas             | Idea type on the Discovery workflow, and a Task type for screening follow-ups             | Ideas                        |
      | Management system | tasks, nonconformities, audit findings, risks and control tests; optionally an ISMS or PIMS template | Controls, Statement of Applicability |
      | Team              | pages and tasks                                                                           | standard sections            |
      | General           | pages and tasks (the default type)                                                        | standard sections            |
      | Support           | Ticket type, Support workflow, FAQ articles and a Reply guidelines page                   | FAQ                          |
      | Contracts         | Contract and Task types, Contract workflow, process pages and a yearly portfolio review   | Contracts                    |
      | Vendor management | Vendor, Vendor assessment, Vendor offboarding, Risk and Task types, policy and register pages, recurring reviews | Vendor risks                 |
      | Polls             | pages and tasks, and a Polls start page                                                   | Polls                        |

  @SPACE-004
  Scenario: The type only sets the starting point
    Given a space of type "Team"
    Then a space admin can add any item type, workflow or feature to it afterwards

  @SPACE-005
  Scenario: A superadmin turns off space types
    Given a superadmin turned off the "Support" type in the system settings
    When a member creates a space
    Then "Support" is not offered and creating a Support space is refused
    But a superadmin can still create a Support space
    And existing Support spaces keep working
    And a type added to the registry later can be turned off the same way
```

## Members and roles

```gherkin
Feature: Space members

  @SPACE-020
  Scenario Outline: Space roles
    Given I have the space role "<role>"
    Then I can <can>
    Examples:
      | role   | can                                                                                   |
      | viewer | read pages and items and comment                                                       |
      | editor | also create and change pages and items                                                 |
      | admin  | also manage members, item types, workflows, templates, automation, integrations and settings |

  @SPACE-021
  Scenario: Add users and groups
    Given I am a space admin
    When I add the group "Security" as editor under Overview
    Then every member of "Security" can edit in the space
    And a user's effective role is the highest of their direct and group roles

  @SPACE-022
  Scenario: Non-members do not see the space
    Given I am a member but not in the space, directly or through a group
    Then the space is not listed for me, its content is not found in search, and its URLs answer "not found"

  @SPACE-023
  Scenario: Admins see every space
    Given I am a global admin
    Then I can open and manage every space

  @SPACE-024
  Scenario: Membership changes are audited
    When a space admin adds, changes or removes a member
    Then the audit log records it

  @SPACE-025
  Scenario: Deny a group access to a space
    Given I am a space admin
    And "Contractors" is denied under Denied groups on the overview
    Then members of "Contractors" cannot open, list, search or get notified about the space
    Even when they are members directly or through another group
    And AI, MCP and exports do not reach the space for them

  @SPACE-026
  Scenario: Global admins are not affected by a deny
    Given I am a global admin or superadmin in a denied group
    Then I can still open and manage the space

  @SPACE-027
  Scenario: I cannot deny my own group
    Given I am a space admin but not a global admin
    When I try to deny a group I belong to
    Then I am told I cannot deny a group I belong to

  @SPACE-028
  Scenario: Denies are audited
    When a space admin denies a group or allows it again
    Then the audit log and the security log record it
```

## Archive, restore and delete

```gherkin
Feature: Space lifecycle

  @SPACE-040
  Scenario: Archive a space
    Given I am a space admin of "OLD"
    When I archive "OLD" in Space settings > Archive and delete
    Then "OLD" becomes read-only
    And it is hidden from the space list, search, reports and the annual wheel
    And its mailboxes and incoming webhooks pause
    And the space shows an "archived" banner

  @SPACE-041
  Scenario: Open an archived space
    Given "OLD" is archived and I am a member of it
    When I open Archived spaces
    Then I see "OLD" and can read it
    And only archive, restore, delete and export are available in its settings

  @SPACE-042
  Scenario: Changes to an archived space are refused
    Given "OLD" is archived
    When anyone tries to change a page or item in it
    Then the change is refused with "the space is archived"

  @SPACE-043
  Scenario: Restore a space
    Given "OLD" is archived and I am its space admin
    When I click Restore
    Then "OLD" is active and editable again

  @SPACE-044
  Scenario: Only superadmins can delete a space
    Given I am a space admin but not a superadmin
    Then I cannot delete the space

  @SPACE-045
  Scenario: Delete a space with confirmation
    Given I am a superadmin
    When I choose Delete space
    Then I see how many pages, items and attachments (and their size) it holds
    When I type the space key to confirm
    Then the space and everything in it are deleted for good, including attachments in S3
    And the audit log keeps its entries and records the deletion

  @SPACE-046
  Scenario: Delete needs the right key
    When I confirm deletion with a different text than the space key
    Then nothing is deleted and I am told to type the space key
```

## Space settings

```gherkin
Feature: Space settings

  @SPACE-060
  Scenario: Opt a space out of AI
    Given I am a space admin
    When I turn off "Allow AI in this space"
    Then neither the assistant nor MCP clients can see or change anything in the space,
      for any user, including global admins

  @SPACE-061
  Scenario: Export a whole space
    Given I am a space admin
    When I choose Settings > Export
    Then I download a ZIP with the space's pages, items and attachments

  @SPACE-062
  Scenario: Rename and describe
    Given I am a space admin
    When I change the space name or description
    Then the change is saved and audited, and the key stays the same
```
