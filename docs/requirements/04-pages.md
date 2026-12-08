# Wiki pages

See [Writing pages](../guide/pages.md) and spec section 4.3.

## Page tree

```gherkin
Feature: Page tree
  As an editor
  I want pages in a tree
  So that knowledge is organised like the work

  @PAGE-001
  Scenario: Create a page
    Given I am an editor in a space
    When I click New page, or Add child page on a page
    Then a page is created at the top level or under that page

  @PAGE-002
  Scenario: Move and reorder
    Given I am an editor
    When I drag a page to another parent or position in the tree
    Then the page and its children move there

  @PAGE-003
  Scenario: Viewers cannot create pages
    Given I am a space viewer
    Then I see no New page or Edit buttons and the API refuses changes
```

## Editor and content

```gherkin
Feature: Rich text editor

  @PAGE-010
  Scenario: Formatting
    When I edit a page
    Then I can use headings, bold, italic, links, lists, checklists, quotes, code blocks and tables

  @PAGE-011
  Scenario: Callouts
    When I insert a callout
    Then I can choose information, success, warning or danger style
    And pressing Enter on an empty last line leaves the callout

  @PAGE-012
  Scenario: Mermaid diagrams
    When I insert a Mermaid diagram or switch a code block to a diagram
    Then the diagram renders as I type, with an error message for invalid text
    And readers see only the diagram

  @PAGE-013
  Scenario: Images and attachments
    When I upload, paste or drag a file into the page
    Then images appear inline, with a width of 25 to 100 percent and alt text
    And other files become links
    And every file is listed under Attachments
    And files larger than the largest-attachment setting are refused

  @PAGE-014
  Scenario: Mentions
    When I type "@" and pick a person and save
    Then that person gets a notification

  @PAGE-015
  Scenario: Embedded items, lists and boards stay live
    Given a page embeds an item list with the query "type = story AND status = \"In review\""
    When a story moves to In review
    Then the page shows it the next time it is read, with the chosen columns
    And items the reader may not see are left out

  @PAGE-016
  Scenario: Attachments in another storage
    Given a superadmin chose S3, a server folder or SharePoint for attachments
    When I upload a file
    Then it is stored there instead of Postgres, with the same permissions
    And it opens through ProWiki like any other attachment
```

## Charts

```gherkin
Feature: Charts of queried items

  @PAGE-020
  Scenario Outline: Chart kinds
    When I embed a chart of kind "<kind>" with a query
    Then the page shows <result>
    Examples:
      | kind               | result                                                              |
      | Bar chart          | counts per status, type, priority, assignee, reporter, label, parent, space, custom field or month, optionally split by a second grouping |
      | Donut chart        | shares per group, with the smallest groups folded into "Other"     |
      | Table              | groups with counts and shares, or a two-dimensional table with totals |
      | Single number      | how many items match                                                |
      | Created vs resolved| two lines per day, week, month or quarter                           |

  @PAGE-021
  Scenario: Measure
    When I choose a measure
    Then the chart counts items, or sums estimates or a number field such as story_points

  @PAGE-022
  Scenario: Counted server-side with the reader's permissions
    Given a chart over thousands of items
    Then the server counts them
    And restricted items are left out and restricted fields count as empty for the reader
    So two readers may see different numbers on the same page

  @PAGE-023
  Scenario: Drill down
    When I click a group's name in a chart
    Then I see the matching items
```

## Co-editing

```gherkin
Feature: Edit a page together

  @PAGE-030
  Scenario: Live changes
    Given Anna and Bo edit the same page
    When Anna types
    Then Bo sees her change at once, with her coloured cursor and name
    And "Also editing" lists who else is editing
    And the title is shared too

  @PAGE-031
  Scenario: Undo is personal
    When Bo presses undo
    Then only Bo's own changes are undone

  @PAGE-032
  Scenario: Save creates one version with everyone's changes
    When Anna clicks Save
    Then one version is created with all changes so far
    And Bo sees who saved and can keep editing

  @PAGE-033
  Scenario: Unsaved changes when everyone leaves
    When the last editor leaves without saving
    Then the unsaved changes are discarded

  @PAGE-034
  Scenario: Offline while editing
    Given my connection drops while editing
    When I keep typing
    Then my changes stay in the tab and are shared when the connection returns

  @PAGE-035
  Scenario: Pages needing approval are edited by one person at a time
    Given a page requires approval
    Then it is not co-edited, because each change becomes a draft for review
```

## Versions and conflicts

```gherkin
Feature: Page versions

  @PAGE-040
  Scenario: Every save is a version
    When I save a page
    Then a new immutable version with me as author is created

  @PAGE-041
  Scenario: History, compare and restore
    When I open History
    Then I see every version with its author and time
    And I can open a version, compare two versions, and restore one
    And restoring creates a new version, so nothing is lost

  @PAGE-042
  Scenario: Edit conflict
    Given Anna and Bo both opened version 3 outside co-editing
    And Anna saved version 4
    When Bo saves based on version 3
    Then Bo's save is stopped and he is asked to review Anna's change first
```

## Comments

```gherkin
Feature: Page comments

  @PAGE-050
  Scenario: Inline comment
    When I select text and click Comment
    Then a thread is anchored to that text and the text stays highlighted until the thread is resolved

  @PAGE-051
  Scenario: Page-level comment
    When I write a comment at the bottom of the page
    Then it is shown under the page and watchers are notified

  @PAGE-052
  Scenario: Commenting makes me a watcher
    When I comment on a page
    Then I watch the page
```

## Labels

```gherkin
Feature: Page labels

  @PAGE-060
  Scenario: Add labels
    Given I am an editor
    When I add the labels "GDPR" and "data policy"
    Then the page has the labels "gdpr" and "data-policy"
    And no new page version is created

  @PAGE-061
  Scenario: Autocomplete from labels in use
    When I type a label
    Then labels already used on pages and items are suggested

  @PAGE-062
  Scenario: Browse by label
    When I click a label
    Then I see every page and item with it that I can see
```

## Properties, reviews and the page register

```gherkin
Feature: Page properties and reviews

  @PAGE-070
  Scenario: Properties
    When I open Properties
    Then I can set an owner, a status (draft, in review, approved, retired),
      a classification (public, internal, confidential, restricted), a review interval and custom fields
    And they are shown under the title

  @PAGE-071
  Scenario: Review due
    Given a page has a review interval and its review date has come
    Then the page is due in the annual wheel and on the owner's home page

  @PAGE-072
  Scenario: Mark reviewed
    Given I am the page owner
    When I click Mark reviewed
    Then the next review date is set from the interval

  @PAGE-073
  Scenario: Page register
    When I open Page register in a space
    Then I see every page I can see with its properties and review state
    And I can export the list to Excel or CSV
```

## Approval (document control)

```gherkin
Feature: Page approval

  Background:
    Given the page "Information security policy" has "Changes need approval before they are published"
    And approvers are set

  @PAGE-080
  Scenario: Edits become a draft
    When an editor saves a change
    Then it is saved as a draft
    And readers keep seeing the approved version

  @PAGE-081
  Scenario: Submit and approve
    When the editor clicks Submit for approval
    Then approvers see it on their home page under "Waiting for your approval"
    When an approver accepts it
    Then the draft becomes the published version

  @PAGE-082
  Scenario: Reject
    When an approver rejects the draft with a comment
    Then the draft goes back to its author with the comment and the published version is unchanged

  @PAGE-083
  Scenario: No self-approval
    When the author of a draft tries to approve it
    Then it is refused

  @PAGE-084
  Scenario: Decisions are recorded
    When a draft is approved or rejected
    Then the decision, the approver and the time are kept in the approval history and the audit log
```

## Templates

```gherkin
Feature: Page templates

  @PAGE-090
  Scenario: Built-in and space templates
    When I create a page
    Then I can start from a built-in template or one a space admin added under Settings > Page templates

  @PAGE-091
  Scenario: Template placeholders
    Given a template titled "Meeting notes {{date}}"
    When I create a page from it
    Then the title is "Meeting notes" followed by today's date
    And "{{user}}" and "{{space}}" are replaced with my name and the space name

  @PAGE-092
  Scenario: Templates carry properties
    When I create a page from a template with properties
    Then the new page gets the template's title, body and properties
```

## Restrictions

```gherkin
Feature: Page restrictions

  @PAGE-100
  Scenario: Restrict viewing
    Given I am an editor of a page
    When I restrict viewing to the group "HR"
    Then only members of "HR" (and space admins) can see the page and its children
    And it is hidden from the tree, search, embeds, the assistant and MCP for everyone else

  @PAGE-101
  Scenario: Restrict editing
    When I restrict editing to "Anna"
    Then other editors can read but not change the page and its children

  @PAGE-102
  Scenario: Restrictions only narrow access
    Given a page is restricted to a user who is not in the space
    Then that user still cannot see it, because restrictions never widen access beyond the space

  @PAGE-103
  Scenario: Inherited restrictions
    Given a parent page is restricted
    When a child page is added under it
    Then the child is restricted the same way
```
