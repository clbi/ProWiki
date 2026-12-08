# Search, notifications, home page and activity

## Search

```gherkin
Feature: Search
  As a user
  I want to find pages, items and comments quickly
  Without ever seeing what I am not allowed to open

  @SRCH-001
  Scenario: Quick search
    When I press "/" or click the search box and type "backup"
    Then I see matching pages, items and comments with the words highlighted, the space and the status

  @SRCH-002
  Scenario: Narrow results
    When I narrow to pages, items or comments, or to one space
    Then only those results are shown

  @SRCH-003
  Scenario: Permission filtering
    Given a page restricted to "HR" contains "salary"
    When a user outside "HR" searches "salary"
    Then the page is not found, not even as a count

  @SRCH-004
  Scenario: Search by label
    When I filter search by the label "gdpr", with or without words
    Then I see every page and item with that label that I can see

  @SRCH-005
  Scenario: Archived spaces and AI opt-out
    Then content in archived spaces is left out of search
    And search through the assistant or MCP leaves out spaces that opted out of AI

  @SRCH-006
  Scenario: CRM records are not searchable
    Then organizations, contacts, deals and activities in the sales CRM never appear in search
```

## Watching and notifications

```gherkin
Feature: Notifications

  @NOTE-001
  Scenario: Who watches
    Then the reporter and assignee of a new item watch it
    And the new assignee of an item watches it
    And commenting on, or being @mentioned in, a page or item makes me a watcher
    And I can Watch or Unwatch any page or item myself

  @NOTE-002
  Scenario Outline: Notification kinds
    When <event>
    Then the people concerned get a "<kind>" notification, except the person who did it
    Examples:
      | event                                      | kind     |
      | I am assigned an item                      | assigned |
      | someone comments on what I watch           | comment  |
      | an item I watch changes status             | status   |
      | someone @mentions me                       | mention  |
      | an item of a type I am notified about is created | created |
      | a page or item I watch changes             | updated  |
      | a contract nears its notice deadline       | reminder |

  @NOTE-003
  Scenario: Only people who may see it are notified
    Given an item restricted to "HR"
    When it changes
    Then watchers outside "HR" are not notified and do not learn about it

  @NOTE-004
  Scenario: In-app inbox
    When I open the bell at the top
    Then I see my notifications, newest first, and can mark them read

  @NOTE-005
  Scenario Outline: Email preference
    Given SMTP is configured
    When I choose "<choice>" under Notification settings
    Then I get <result>
    Examples:
      | choice            | result                                                                        |
      | Each notification | an email about a minute after something happens, unless I already read it in ProWiki |
      | Daily digest      | one email a day at the digest hour with everything I have not read            |
      | No email          | only the bell in ProWiki                                                      |

  @NOTE-006
  Scenario: Imports are silent
    When an import from Jira or Confluence runs
    Then no notifications or webhooks are sent
```

## Home page and activity feed

```gherkin
Feature: Home page

  @HOME-001
  Scenario: What needs my attention
    When I open the home page
    Then I see "My open work": items assigned to me that are not done, earliest due date first, overdue dates in red
    And "Coming up": the next activities from the annual wheel
    And "Waiting for your approval" when page drafts await my approval
    And the spaces I can open

  @HOME-002
  Scenario: Latest activity
    When I open the activity feed
    Then I see recent changes to pages, items, risks, comments and spaces that I can see
    And several changes by one person to one object within an hour are folded into one entry

  @HOME-003
  Scenario: Navigation
    Then the left menu leads to spaces and to the cross-space views Ideas, Timeline, Risks, Controls and Annual wheel
```
