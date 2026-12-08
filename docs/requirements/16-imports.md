# Import from Jira and Confluence

See [Administration, Moving from Jira and Confluence](../guide/administration.md#moving-from-jira-and-confluence).

```gherkin
Feature: Import from Jira and Confluence
  As an admin
  I want to copy Jira projects and Confluence spaces into ProWiki
  So that we can switch without losing history

  @IMP-001
  Scenario Outline: Sources
    Given I am an admin and the target space exists
    When I start an import from <host> with <credentials>
    Then the import runs in the background
    And the credentials are used only while it runs and are never saved
    Examples:
      | host                    | credentials                                             |
      | Atlassian Cloud         | site URL, account email and API token                   |
      | Data Center or Server   | base URL incl. path, and a personal access token or username and password |

  @IMP-002
  Scenario: Jira issues
    When a Jira project is imported
    Then every issue is copied with description, status, priority, labels, due date, assignee, reporter,
      comments, parent and links (blocks, duplicates, others as "relates to")

  @IMP-003
  Scenario: Matching types and statuses
    Then issue types and statuses are matched by name, otherwise statuses by category (to do, in progress, done)
    And an issue type the space does not have is added

  @IMP-004
  Scenario: Parents the hierarchy does not allow
    Given a Jira sub-task under a task
    Then the two are linked instead of parented

  @IMP-005
  Scenario: Data Center specifics
    Then Jira's "Epic Link" becomes the parent
    And wiki markup in descriptions and comments is converted to rich text

  @IMP-006
  Scenario: Confluence pages
    When a Confluence space is imported
    Then current pages are copied with hierarchy and order from the space's home page
    And formatting, tables, task lists, panels, info/note/warning/tip macros (as callouts), code blocks,
      expand sections and @mentions carry over
    And Confluence-only macros such as the table of contents are left out

  @IMP-007
  Scenario: People
    Then people are matched by email, or by a display name only one user has
    And actions by someone without a match are kept under the importing admin's name,
      with comments starting "Name wrote on date"

  @IMP-008
  Scenario: Silent
    Then imports send no notifications and no webhooks

  @IMP-009
  Scenario: Incremental re-run
    When I run the same import again
    Then only issues, comments and pages that are new are added

  @IMP-010
  Scenario: Progress and notes
    Then the import list shows progress and notes about anything skipped

  @IMP-011
  Scenario: Attachments not yet copied
    Then images and attachments show as a placeholder with their name

  @IMP-012 @planned
  Scenario: Attachments and page comments
    Then images, attachments and Confluence page comments are imported
```
