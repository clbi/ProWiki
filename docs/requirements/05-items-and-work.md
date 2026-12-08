# Items and work tracking

Everything that moves through a workflow is an item (ADR
[0005](../adr/0005-unified-item-model.md)). See [Tracking work](../guide/work.md)
and [Planning on the timeline](../guide/timeline.md).

## Items

```gherkin
Feature: Items
  As a product manager
  I want to track work as items with keys, types and statuses
  So that the team can plan and follow it

  @ITEM-001
  Scenario: Create an item
    Given I am an editor in the space "PAY"
    When I create a story titled "Pay with Swish"
    Then it gets the next key, such as "PAY-12"
    And its status is the first status of the story type's workflow
    And I am its reporter and a watcher

  @ITEM-002
  Scenario: Item fields
    Then an item has a title, description (rich text), type, status, assignee, reporter,
      priority, labels, start date, due date, estimate and the custom fields of its type

  @ITEM-003
  Scenario: Changes save as they are made
    When I change the assignee in the side panel
    Then the change is saved immediately and appears in the item's history

  @ITEM-004
  Scenario: Hierarchy
    Given a product space with the default hierarchy initiative > epic > story > task
    When I set a story's parent to an epic
    Then the story is a child of the epic
    But a parent that is not one level above in the hierarchy is refused

  @ITEM-005
  Scenario Outline: Typed links between items in any space
    When I link "PAY-12" to "OPS-3" with "<relation>"
    Then both items show the link, with the inverse wording on "OPS-3"
    Examples:
      | relation       |
      | blocks         |
      | relates to     |
      | duplicates     |
      | mitigates      |
      | implements     |
      | evidence for   |
      | is contract for|

  @ITEM-006
  Scenario: Comments with mentions
    When I comment on an item with formatting and "@Bo"
    Then Bo is notified and becomes a watcher
    And every watcher of the item is notified

  @ITEM-007
  Scenario: Attachments on items
    When I attach a file to an item
    Then it is listed under the item's attachments

  @ITEM-008
  Scenario: History
    When I open the item's History
    Then I see who changed what and when, with before and after values

  @ITEM-009
  Scenario: One recorded change per write
    When anything changes an item (UI, API, MCP, assistant, automation, webhook, import, scheduler)
    Then exactly one item change is recorded
    And that change drives history, automation, outgoing webhooks, notifications and the audit log

  @ITEM-010
  Scenario: Delete an item
    Given I am an editor
    When I delete an item
    Then it is removed and the deletion is recorded in the audit log
```

## Item types and custom fields

```gherkin
Feature: Item types and custom fields

  @ITEM-020
  Scenario: Manage item types
    Given I am a space admin
    When I add the item type "Incident" under Settings > Item types
    Then I choose its name, colour, workflow and hierarchy level

  @ITEM-021
  Scenario Outline: Custom field types
    When I add a field of type "<type>" to an item type
    Then items of that type store and validate values as <type>
    Examples:
      | type         |
      | text         |
      | number       |
      | rating       |
      | select       |
      | multi_select |
      | date         |
      | url          |
      | yes_no       |
      | user         |

  @ITEM-022
  Scenario: Invalid field values are refused
    Given a select field with options "Low, Medium, High"
    When I set it to "Huge" through the API
    Then the change is refused

  @ITEM-023
  Scenario: Automatic due date
    Given the type "Personal data breach" sets the due date 3 days after creation
    When a breach is created
    Then its due date is 3 days later

  @ITEM-024
  Scenario: Milestone types
    Given I mark an item type as a milestone type
    Then its items are drawn as diamonds on their due date on the timeline
```

## Workflows

```gherkin
Feature: Workflows

  @ITEM-040
  Scenario: Statuses have categories
    Given a workflow with statuses in the categories todo, in_progress and done
    Then boards, the query language ("category") and reports use the category

  @ITEM-041
  Scenario: Only allowed transitions
    Given the workflow allows Backlog -> Selected but not Backlog -> Done
    When I try to move an item from Backlog to Done
    Then the move is refused and only allowed moves are offered

  @ITEM-042
  Scenario: Transition needs a role
    Given the transition "Approve" requires the space admin role
    When an editor tries it
    Then it is refused

  @ITEM-043
  Scenario: Transition needs fields
    Given the transition "Send for approval" requires the fields counterparty and start date
    When I try it while a required field is empty
    Then it is refused and the missing fields are named

  @ITEM-044
  Scenario: Edit a workflow
    Given I am a space admin
    When I add, rename or reorder statuses and transitions in the workflow editor
    Then items follow the new workflow
```

## Query language

```gherkin
Feature: Query language
  One language is used by the list, embedded lists, charts, the timeline,
  automation conditions, saved views, the API, MCP and the assistant.

  @ITEM-060
  Scenario Outline: Queries
    When I query "<query>"
    Then I get <result>
    Examples:
      | query                                         | result                                       |
      | assignee = me() AND category != done          | my open items                                |
      | type = story AND status = "In review"         | stories waiting for review                   |
      | due < +7d AND category != done ORDER BY due   | open items due within a week, earliest first |
      | label IN (gdpr, security)                     | items with either label                      |
      | priority >= high ORDER BY priority DESC       | high and highest priority first              |
      | text ~ "swish"                                | items mentioning Swish in title or description |

  @ITEM-061
  Scenario: Fields and dates
    Then the fields key, type, status, category, assignee, reporter, priority, label, title, text,
      start, due, created, updated and custom fields can be queried
    And dates accept today() and offsets such as -30d or +2w

  @ITEM-062
  Scenario: Errors
    When I type an invalid query
    Then I see an error that points at the problem, and no items

  @ITEM-063
  Scenario: Permission filtering
    When any query runs
    Then only items the caller may see are returned, and restricted fields cannot be used to infer values
```

## List, bulk edit, saved views and export

```gherkin
Feature: Item list

  @ITEM-080
  Scenario: Inline changes
    When I change the status or priority of an item in the list
    Then the change is saved

  @ITEM-081
  Scenario: Bulk edit is all or nothing
    Given I tick 20 items
    When I assign them, change status or priority, set dates, move them under a parent, or add or remove labels
    Then all 20 change, or none do if any change is not allowed

  @ITEM-082
  Scenario: Saved views
    When I save the current query as a view, shared with the space
    Then everyone in the space can reopen it from Saved views
    And a private view is visible only to me

  @ITEM-083
  Scenario: Export
    When I click Excel or CSV
    Then I download the items I see in the list, without restricted items or fields
```

## Board

```gherkin
Feature: Kanban board

  @ITEM-100
  Scenario: Columns by status
    When I open Board
    Then items are cards in columns by status

  @ITEM-101
  Scenario: Drag to transition
    When I drag a card to another column
    Then the item moves through the workflow if that transition is allowed
    And columns the card cannot move to are not offered

  @ITEM-102
  Scenario: Swimlanes
    Given swimlanes by assignee
    When I drag a card to another swimlane
    Then the item is reassigned
    And with swimlanes by parent, the item moves to that parent

  @ITEM-103
  Scenario: Filters, WIP limits and saved boards
    Then I can filter by type, show only my items, set WIP limits on columns and save the board as a view
```

## Timeline

```gherkin
Feature: Timeline

  @ITEM-120
  Scenario: Bars from dates
    When I open Timeline in a space or across all spaces
    Then items with start and due dates are bars, and the orange line is today
    And I can zoom between weeks, months and quarters

  @ITEM-121
  Scenario: Group and filter
    Then I can group by parent, space, assignee or type and filter with the query language

  @ITEM-122
  Scenario: Drag to reschedule
    When I drag a bar, or one of its ends
    Then the start and due dates change

  @ITEM-123
  Scenario: Dependencies
    Given "PAY-1" blocks "PAY-2"
    Then a line is drawn between them
    And the line is red when "PAY-1" ends after "PAY-2" starts

  @ITEM-124
  Scenario: Items without dates
    Then they are listed below the chart
    And "Schedule from today" gives one a start and due date

  @ITEM-125
  Scenario: Done items hidden by default
    Then done items show only when "Show done" is ticked
```

## Item restrictions

```gherkin
Feature: Item, item type and field restrictions

  @ITEM-140
  Scenario: Restrict a single item
    When I restrict an item to the group "HR" with "Visible to the space"
    Then only members of "HR" and space admins can see it

  @ITEM-141
  Scenario: Restrict an item type
    Given the item type "HR case" is visible only to "HR"
    Then items of that type are hidden from everyone else

  @ITEM-142
  Scenario: Restrict a field
    Given the field "Salary" is visible only to "HR"
    Then others neither see nor can change that field

  @ITEM-143
  Scenario: Restricted content is hidden everywhere
    Then restricted items and fields are left out of lists, boards, search, the timeline, the risk register,
      the annual wheel, notifications, exports, charts, the assistant and MCP
```
