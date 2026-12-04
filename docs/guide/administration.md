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

## Organisation settings

- **AI settings**: the assistant and the MCP server; see [AI assistant and MCP](ai.md).
- **Risks > Risk matrix**: the organisation's risk matrix and appetite; see [Managing risks](risks.md).
- **Controls > Frameworks**: frameworks in use; see [Controls and compliance](compliance.md).

Server settings such as sign-in providers, email and file storage are environment variables, described in
the [deployment guide](../deployment.md).
