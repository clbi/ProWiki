# Administration

## Users

![Users and groups](../images/guide/users.png)

**Users** under Administration lists everyone with how they sign in and when they last did. Administrators
can:

- Change a user's role: **Admin** (manages everything), **Member** (can create spaces) or **Guest** (sees only
  spaces they are added to).
- **Disable** a user, which signs them out at once.
- With local accounts, invite users by email and send them a link to set or reset their password.

Users who sign in with Entra ID or Keycloak are created at their first sign-in.

## Groups

Groups give many people a role in a space at once, and are used for restrictions. Create groups and add or
remove members on the Users page. With Entra ID or Keycloak, group claims from the identity provider can be
mapped to ProWiki groups through the API (`/api/v1/admin/group-mappings`), and those memberships are
refreshed at each sign-in.

## Permissions in a space

Space admins add users and groups to a space as viewer, editor or admin under the space's **Overview**; see
[Getting started](getting-started.md#roles).

## Restrictions

When a space role is too broad, restrict further:

| What | Where | Effect |
|---|---|---|
| A page | **Restrictions** on the page | Only the named users and groups can view, or edit, the page and its children |
| An item | **Visible to the space** on the item | Only the named users and groups can see the item |
| An item type | **Settings > Item types** | Only the named users and groups can see items of that type, such as HR cases |
| A field | **Settings > Item types**, *Visible to* on the field | Only members of the chosen groups see and change the field, such as salary or a security finding |

Restricted content is hidden everywhere: lists, boards, search, the timeline, the risk register, the annual
wheel, notifications, exports, the assistant and MCP. Space admins always see everything in their space.

## Moving from Jira and Confluence

**Administration > Import** copies a Jira project or a Confluence space from Atlassian Cloud, or from Data
Center or Server, into a ProWiki space. Create the space first, then choose where Jira or Confluence is hosted
and enter the site, the sign-in details and the project or space key. The sign-in details are used only while
the import runs and are never saved.

- **Atlassian Cloud**: the site (such as `https://acme.atlassian.net`), the email of an account that can see
  the project or space, and an [API token](https://id.atlassian.com/manage-profile/security/api-tokens).
- **Data Center or Server**: the address you open Jira or Confluence at, including any path (such as
  `https://intranet.example.com/jira`), and a personal access token (create it under your profile), or a
  username and password. ProWiki must be able to reach that address. Jira's "Epic Link" becomes the
  parent, and descriptions and comments written in Jira's wiki markup are converted to rich text.

From **Jira** you get every issue with its description, status, priority, labels, due date, assignee,
reporter, comments, parent and links (blocks, duplicates and others as "relates to"). Issue types and
statuses are matched by name, and otherwise statuses by their category (to do, in progress, done). An issue
type the space doesn't have is added. Where Jira allows a parent that ProWiki's hierarchy doesn't, such as a
sub-task under a task, the two are linked instead.

From **Confluence** you get the current pages with their hierarchy and order, starting from the space's home
page. Formatting, tables, task lists, panels and info, note, warning and tip macros (as callouts), code
blocks, expand sections and @mentions carry over. Macros that only make sense in Confluence, such as the
table of contents, are left out.

People are matched by email, or else by a display name only one user has. What someone without a match did is
kept under your name, and their comments start with "Name wrote on date". Imports don't send notifications or
webhooks. Images and attachments are not copied yet; they show as a placeholder with their name.

Running the same import again adds only issues, comments and pages that are new, so you can import once to
try it out and again on the day you switch. The import list shows progress and notes about anything skipped.

## Organisation settings

- **AI settings**: the assistant and the MCP server; see [AI assistant and MCP](ai.md).
- **Risks > Risk matrix**: the organisation's risk matrix and appetite; see [Managing risks](risks.md).
- **Controls > Frameworks**: frameworks in use; see [Controls and compliance](compliance.md).

Server settings such as sign-in providers, email and file storage are environment variables, described in
the [deployment guide](../deployment.md).
