# Controls and compliance

See [Controls and compliance](../guide/compliance.md) and spec section 5.3.

## Frameworks

```gherkin
Feature: Frameworks
  As a compliance owner
  I want the requirements I must meet as structured data
  So that controls can be mapped to them

  @CTRL-001
  Scenario: Install from the built-in library
    Given I am an admin
    When I open Controls > Frameworks and click Install
    Then I can install ISO/IEC 27001:2022 Annex A, ISO/IEC 27701:2019 Annex A and B,
      GDPR (EU) 2016/679 and the NIS2 Directive (EU) 2022/2555

  @CTRL-002
  Scenario: Only identifiers and short titles are shipped
    Then built-in frameworks contain requirement identifiers and short titles, not licensed standard text

  @CTRL-003
  Scenario: Import a framework
    Given I am an admin
    When I import a framework as YAML or CSV
    Then its requirements are created
    And importing again with the same key updates the framework

  @CTRL-004
  Scenario: Search requirements
    When I search requirements by reference or title
    Then I get matches across all installed frameworks
```

## Controls

```gherkin
Feature: Control catalogue

  @CTRL-020
  Scenario: Create a control
    Given I am an editor in a management system space
    When I create the control "C-01 Offline backups tested quarterly"
    Then it has a reference, title, description, owner, status, effectiveness, test frequency and evidence
    And its status defaults to "planned"

  @CTRL-021
  Scenario Outline: Allowed values
    Then status is one of planned, in_progress, implemented, not_applicable
    And effectiveness is empty or one of effective, partially_effective, ineffective
    When I save a control with the status "<value>"
    Then it is <result>
    Examples:
      | value       | result   |
      | implemented | accepted |
      | done        | refused  |

  @CTRL-022
  Scenario: Unique reference per space
    When I create a second control "C-01" in the same space
    Then it is refused with "control C-01 already exists in this space"

  @CTRL-023
  Scenario: Map to requirements across frameworks
    When I map C-01 to ISO 27001 A.8.13 and NIS2 Art. 21(2)(c)
    Then C-01 counts for both requirements in each framework's Statement of Applicability

  @CTRL-024
  Scenario: Link risks, evidence and policies
    When I link C-01 to a risk it mitigates, an evidence item and a policy page
    Then all three are listed on the control, and the control is listed on the risk

  @CTRL-025
  Scenario: Overdue tests
    Given C-01 is tested every 3 months and was last tested 4 months ago
    Then C-01 is flagged "test overdue" in red
    And an implemented control with a test frequency that was never tested is also overdue
    And "Test or evidence overdue" filters the list to such controls

  @CTRL-026
  Scenario: Cross-space list and export
    When I open Controls in the left menu
    Then I see controls from all spaces I can see
    And every control list exports to Excel and CSV
```

## Control tests

```gherkin
Feature: Scheduled control tests

  @CTRL-040
  Scenario: Schedule tests
    Given C-01 is tested every 3 months
    When I tick "schedule tests"
    Then a test task is created ahead of each due date, assigned to the control owner
    And the test shows in the annual wheel

  @CTRL-041
  Scenario: Completing the test records it
    When the test task moves to a done status
    Then the control's last-tested date is set to the completion date (never moved backwards)
    And a test result on the task updates the control's effectiveness
    And the next due date follows from the frequency
```

## Evidence reminders

```gherkin
Feature: Evidence reminders for controls

  @CTRL-050
  Scenario: Evidence interval
    Given C-01 needs evidence every 3 months and evidence was last collected on 2026-08-01
    Then the next evidence is due 2026-11-01
    And after that date C-01 is flagged "evidence overdue" in red in the control catalog
    And an implemented control with an evidence interval and no evidence yet is also overdue
    And controls that are not applicable are never overdue

  @CTRL-051
  Scenario: Collecting evidence starts a new interval
    When an editor attaches a file to C-01 under "Evidence files", or links an evidence item
    Then the last evidence date becomes today and the next due date moves one interval ahead
    And editors can also set the last evidence date by hand
    And viewers can list and download evidence files but not upload them

  @CTRL-052
  Scenario: The owner is reminded
    Given C-01 has an owner and an evidence interval
    Then the owner gets a reminder notification 14 days before evidence is due, and another once it is overdue
    And an implemented control with no evidence yet gives one reminder
    And each reminder is sent once per due date
    And the reminder is emailed by the owner's notification settings when email is set up in system settings

  @CTRL-053
  Scenario: Evidence in the annual wheel and compliance overview
    Then each due evidence date shows in the annual wheel under "Control evidence", linking to the control
    And overdue evidence is red in the wheel
    And the compliance overview counts controls with overdue evidence per framework
```

## Statement of Applicability

```gherkin
Feature: Statement of Applicability

  @SOA-001
  Scenario: One row per requirement
    When I open Statement of Applicability in a management system space and choose a framework
    Then I see every requirement with the controls in this space that meet it

  @SOA-002
  Scenario Outline: Coverage
    Given a requirement <state>
    Then its coverage is "<coverage>"
    Examples:
      | state                                                        | coverage       |
      | has an implemented control that is not ineffective           | Covered        |
      | has mapped controls but none implemented and working         | Partial        |
      | is applicable and has no control                             | Gap            |
      | is marked not applicable                                     | Not applicable |

  @SOA-003
  Scenario: Coverage bar and filters
    Then a bar shows the share covered, partial and gap
    And I can filter by Gap, Partial, Covered or Not applicable

  @SOA-004
  Scenario: Exclude a requirement
    Given every requirement starts as applicable
    When I untick Applicable and write a justification
    Then the requirement is not applicable and the justification is part of the statement
    And a justification is required to exclude a requirement

  @SOA-005
  Scenario: Export
    When I export the Statement of Applicability
    Then I get Excel or CSV with requirement, applicability, justification, controls and coverage

  @SOA-006
  Scenario: Compliance overview
    Then an overview shows coverage per space and framework, the number of controls and overdue tests
```
