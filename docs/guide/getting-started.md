# Getting started

## Signing in

Open ProWiki and choose how to sign in. Depending on how your organisation set it up, you see a button for
Microsoft (Entra ID), Keycloak, or an email and password form. With email and password, an administrator
sends you an invite link where you choose your password. **Forgot password** sends a reset link if email is
set up.

## The home page

![Home page](../images/guide/home.png)

The home page shows what needs your attention:

- **My open work**: items assigned to you that are not done, earliest due date first. Overdue dates are red.
- **Coming up**: the next activities from the [annual wheel](management-systems.md), such as access reviews,
  backup tests and page reviews.
- **Waiting for your approval**: page changes you are asked to approve, when there are any.
- **Spaces**: every space you can open.

The left menu takes you to spaces and to the cross-space views: **Ideas**, **Timeline**, **Risks**,
**Controls** and **Annual wheel**.

## Spaces

Everything in ProWiki lives in a space: a team, a product or a management system. A space has a page tree,
items, a board, a timeline and its own settings.

![Creating a space](../images/guide/new-space.png)

To create a space, go to **Spaces > New space**, give it a name and a short key (the key prefixes item
numbers, such as `PAY-12`) and choose a type:

- **Product**: delivery work with initiatives, epics, stories, tasks, bugs and ideas.
- **Management system**: start blank, or from the **ISMS (ISO/IEC 27001)** or **PIMS (ISO/IEC 27701 and
  GDPR)** template. See [Management systems](management-systems.md).
- **Team** and **General**: pages and simple work tracking.

## Roles

Each space gives its members a role:

| Role | Can |
|---|---|
| Viewer | Read pages and items, comment |
| Editor | Create and change pages and items |
| Admin | Also manage members, item types, workflows, automation and integrations |

Add members under the space's **Overview**. You can add single users or groups. Pages, items, item types and
single fields can be restricted further; see [Administration](administration.md).

## Finding things

![Search](../images/guide/search.png)

Press `/` or click the search box at the top to search pages, items and comments in every space you can see.
Results show matching words highlighted, the space and the status. Narrow to pages, items or comments, or to
one space. You only ever find what you are allowed to open.

## Staying informed

- **Watch** a page or item to get notified when it changes. Commenting on it, or being @mentioned in it,
  makes you a watcher too.
- **@mention** someone in a page or comment to notify them.
- The bell at the top shows your notifications. Under **Notification settings** (the gear in the bell
  menu) choose an email for each notification, a daily digest, or no email.
