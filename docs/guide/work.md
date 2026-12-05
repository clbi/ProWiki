# Tracking work

Work in ProWiki is made of **items**. Each space has item types; a product space starts with initiative,
epic, story, task, bug, idea, risk and milestone. Space admins can add types, custom fields and workflows
under **Settings**.

## The item list

![The item list](../images/guide/items.png)

**Items** in the space menu lists everything in the space. Change status and priority directly in the list.
Use **Create item** to add one, and **Excel** or **CSV** to export what you see.

### The query language

Type a query in the search box to filter and sort. Examples:

| Query | Shows |
|---|---|
| `assignee = me() AND category != done` | My open items |
| `type = story AND status = "In review"` | Stories waiting for review |
| `due < +7d AND category != done ORDER BY due` | Open items due within a week |
| `label IN (gdpr, security)` | Items with either label |
| `priority >= high ORDER BY priority DESC` | High and highest priority first |
| `text ~ "swish"` | Items mentioning Swish in the title or description |

Fields include `key`, `type`, `status`, `category` (todo, in_progress, done), `assignee`, `reporter`,
`priority`, `label`, `title`, `text`, `start`, `due`, `created`, `updated` and your custom fields. Dates
accept `today()` and offsets such as `-30d` or `+2w`. Click the **?** next to the box for the full reference.
The same language is used in embedded item lists, the timeline, automation rules and saved views.

### Saved views and bulk edit

**Save view** stores the current query, so you and your team can reopen it from **Saved views**. Shared views
are visible to everyone in the space.

Tick items in the list to edit many at once: assign, change status or priority, set dates, move them under a
parent, or add and remove labels. The change applies to all of them or none.

## The board

![The board](../images/guide/board.png)

**Board** shows items as cards in columns by status. Drag a card to move it through the workflow; ProWiki only
offers the moves the workflow allows. Filter by type, show only your own items, and group cards into
**swimlanes** by assignee or by parent. Dragging a card to another swimlane reassigns it or moves it to
that parent. Columns can
have WIP limits, and the board can be saved as a view like the list.

## An item

![An item](../images/guide/item.png)

An item has a description, child items, links (such as *blocks* or *relates to*), attachments, comments and a
full history of changes. The side panel holds the status, watchers, visibility, assignee, priority, labels,
parent, dates, estimate and custom fields. Changes save as you make them. Labels suggest the labels already in
use on items and pages; click a label in a list or on the board to see the items with it.

- **Links**: link items in any space. Blocking links show on the [timeline](timeline.md).
- **Comments**: write with formatting and `@mentions`; everyone watching is notified.
- **Visible to the space** opens restrictions, to limit an item to named people or groups.
- **History** shows who changed what and when.
