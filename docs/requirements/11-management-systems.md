# Management systems, reporting, recurring work and the annual wheel

See [Management systems and the annual wheel](../guide/management-systems.md)
and spec sections 5.4 and 5.5.

## Templates (ISMS, PIMS)

```gherkin
Feature: Management system templates
  As a compliance owner
  I want to start an ISMS or PIMS from a template
  So that I have a working management system on day one

  @MS-001
  Scenario: ISMS template
    When I create a Management system space from "ISMS (ISO/IEC 27001)"
    Then it has pages for scope, policies, risk method, internal audit and management review following the clauses
    And register and workflow types for assets, suppliers and security incidents
    And recurring activities such as access reviews, backup restore tests and the management review
    And security incidents are reportable

  @MS-002
  Scenario: PIMS template
    When I create a Management system space from "PIMS (ISO/IEC 27701 and GDPR)"
    Then it has a record of processing activities (ROPA), DPIAs, data subject requests and personal data breaches
    And a processor register, privacy policies and recurring activities such as retention checks and privacy training
    And personal data breaches are reportable

  @MS-003
  Scenario: Policy pages need approval
    Then policy pages created from a template require approval before changes are published

  @MS-004
  Scenario: Templates are data
    Then templates are YAML files in the binary, so new standards can be added without code changes

  @MS-005
  Scenario Outline: Deadlines on registers
    When a "<type>" is created
    Then its due date is <days> days later
    Examples:
      | type                  | days |
      | Personal data breach  | 3    |
      | Data subject request  | 30   |

  @MS-006
  Scenario: ROPA as a structured register
    Then processing activities are items with fields for our role, purpose, legal basis, data subjects,
      data categories, special categories, recipients, retention, transfers and transfer mechanism,
      with list views, history, permissions and links
    And answering yes to "Likely high risk (DPIA needed)?" creates a linked "DPIA: <title>" item
```

## Reporting incidents

```gherkin
Feature: Report an incident without space access
  As any employee
  I want to report a security incident or a data breach at once
  Even though I have no access to the ISMS

  @REP-001
  Scenario: Report form
    Given I am a member (not a guest)
    When I click "Report an incident" at the bottom of the left menu
    Then I see a short form with what happened, details and the fields the type puts in the report form
    When I send it
    Then an item is created in the handling space with me as reporter

  @REP-002
  Scenario: Guests cannot report
    Given I am a guest
    When I try to file a report
    Then it is refused with "guests cannot file reports"

  @REP-003
  Scenario: Follow my reports
    When I open My reports
    Then I see the status of my own reports
    And nothing else in the space

  @REP-004
  Scenario: The notify group is told at once
    Given the type's "Notify about new items" group is "Security team"
    When a report is filed
    Then members of "Security team" who can see the space get a notification and an email and start watching
    And without a group, the space admins are told

  @REP-005
  Scenario: Make any type reportable
    Given I am a space admin
    When I tick Reportable on an item type and choose fields "In report form"
    Then the type appears in the report form with those fields
```

## Recurring work

```gherkin
Feature: Recurring work

  @REC-001
  Scenario: Define recurring work
    Given I am a space admin
    When I add "Quarterly access review" with an item type, a category, an owner,
      a schedule "every 3 months" (iCalendar RRULE) and a lead time of 14 days
    Then it is listed under Recurring work and in the annual wheel

  @REC-002
  Scenario: Lead time
    Given the lead time is 14 days
    When the next occurrence is 14 days away
    Then an item is created, assigned to the owner, with the occurrence date as due date
    And it is linked to its recurrence so history per occurrence is kept

  @REC-003
  Scenario: Validation
    When I set a lead time outside 0 to 365 days, or an invalid RRULE
    Then the recurrence is refused

  @REC-004
  Scenario: Run now
    When I click Run now
    Then the next occurrence's item is created immediately

  @REC-005
  Scenario: Several replicas
    Given ProWiki runs with several replicas
    Then each occurrence is created exactly once (database locks)
```

## Annual wheel

```gherkin
Feature: Annual wheel (årshjul)

  @WHEEL-001
  Scenario: The year at a glance
    When I open Annual wheel in the left menu
    Then I see recurring activities, scheduled control tests, page reviews, risk reviews
      and contract notice deadlines and end dates from every space I can see
    And each ring is a category and each dot an event coloured done, overdue, open or planned

  @WHEEL-002
  Scenario: Views and filters
    Then I can switch to Calendar or List, step between years and filter to one space

  @WHEEL-003
  Scenario: Coming up
    Then the Coming up list, also on the home page, shows the next events

  @WHEEL-004
  Scenario: Archived and restricted content
    Then events from archived spaces and restricted items are left out
```
