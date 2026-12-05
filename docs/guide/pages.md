# Writing pages

Pages hold the knowledge around your work: specs, how-tos, policies and procedures. They live in a tree in
each space's left menu.

![A page with a callout, a Mermaid diagram and a live list of items](../images/guide/page.png)

## Creating and editing

Click **New page** above the page tree, or **Add child page** (the **+** that appears when you point at a page) to create a page under it. You can pick a
template to start from (see [Templates](#templates)). Click **Edit** on a page to change it, then **Save**.
Every save creates a new version.

### Editing together

Several people can edit the same page at once. Everyone sees the others' changes as they type, with a
coloured cursor and name for each person, and **Also editing** above the title lists who else is there.
The title is shared too. Undo only undoes your own changes.

![Two people editing a page at once](../images/guide/page-coedit.png)

Edits are shared live but not saved: **Save** creates the version, with everyone's changes so far. The
others see who saved and can keep editing; their next save adds their changes on top. If the last
person leaves without saving, the unsaved changes are gone, just as when you edit alone. If the
connection drops, keep typing: your changes stay in the tab and are shared when it comes back.

Pages that need [approval](#approval) are edited one person at a time, because each change becomes
a draft for review.

![Editing a page](../images/guide/page-edit.png)

The toolbar has headings, bold, italic, links, lists, checklists, quotes, code blocks and tables. It also has:

- **Callout**: a coloured box for information, success, warnings or danger. Choose the style in the box's
  corner. Press Enter on an empty last line to leave the callout.
- **Mermaid diagram**: flowcharts, sequence diagrams, state diagrams, Gantt charts and more, written as
  text. You see the diagram update as you type, and a message if the text has an error. Readers see only the
  diagram. Any code block can be switched to a diagram with the selector in its corner.
- **Attach image or file**: upload, paste or drag files into the page. Images appear in the text. Click an
  image to set its width (25 to 100 percent) and its alt text. Other files become links, and every file is
  listed under **Attachments** below the page.
- **Embed item**, **Embed item list** and **Embed board**: live views of work items inside the page. An
  item list runs a [query](work.md#the-query-language), so a page such as "Stories in review" stays current
  by itself. Choose which columns the list shows (type, key, status, priority, assignee, due date, labels,
  estimate, updated).
- **Embed chart**: a chart of every item a query matches, counted by the server, so it covers thousands of
  items. See [Charts](#charts) below.
- Type `@` to mention a person; they get a notification.

## Charts

**Embed chart** turns a query into numbers on the page, much like the Jira gadgets in Confluence:

- **Bar chart**: items per status, type, priority, assignee, reporter, label, parent, space, a custom field
  or a month (created, resolved or due). Add **Split by** to stack a second grouping, such as status by type.
- **Donut chart**: share per group; the smallest groups fold into "Other".
- **Table**: the groups with counts and shares, or with **Split by** a two-dimensional table with totals.
- **Single number**: how many items match, for example open high-priority bugs.
- **Created vs resolved**: two lines per day, week, month or quarter, to see whether the backlog grows.

**Measure** counts items, or sums their estimates or a number field such as story points
(`story_points`). Leave **Space** empty to count across every space you can see. Click a group's name to
open the matching items.

Charts are counted with the reader's permissions: restricted items are left out and restricted fields count
as empty, so two people can see different numbers on the same page.

![A page with charts](../images/guide/page-charts.png)

## Comments

Select text on a page and click **Comment** to start a thread anchored to that text. The text stays
highlighted until the thread is resolved. General comments go at the bottom of the page.

## Versions

**History** lists every version with its author. Open one to read it, **Compare** it with another version, or
**Restore** it. Restoring creates a new version, so nothing is lost. If two people edit the same page, the
second save is stopped and they are asked to review the other change first.

## Labels

Labels are short tags such as `gdpr` or `policy`, shared with [items](work.md). They are shown under the
title; editors click **Add labels** or **Edit labels** and pick from the labels already in use, or type a new
one. Click a label to see every page and item with it. Labels are one word each: spaces become dashes and
capitals become lowercase. Changing labels does not create a new version.

## Page properties and reviews

**Properties** gives each page an owner, a status (draft, in review, approved, retired), a classification
(public, internal, confidential, restricted), a review interval and your own custom fields. They are shown
under the title.

When the review date comes, the page shows up as due in the [annual wheel](management-systems.md) and on
the owner's home page. After checking the page, the owner clicks **Mark reviewed**, which sets the next
review date from the interval. **Page register** in the space menu lists every page with its properties,
so you can see which documents are overdue for review, and export the list to Excel.

## Approval

For controlled documents such as policies, open **Properties**, tick **Changes need approval before they are published** and add approvers. Edits are
then saved as a draft and sent with **Submit for approval**. Readers keep seeing the approved version until
an approver accepts the change. Approvers find the request on their home page under **Waiting for your
approval**. Nobody can approve their own change.

## Templates

Templates give new pages a title, a body and properties. ProWiki has built-in templates, and space admins can
add their own under **Settings > Page templates**. Titles can use `{{date}}`, `{{user}}` and `{{space}}`,
such as `Meeting notes {{date}}`.

## Restrictions

By default a page is visible to everyone in the space. **Restrictions** limits who can view or edit a page
and its children to named people or groups. See [Administration](administration.md).
