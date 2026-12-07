# Sales CRM

The sales CRM is a small module beside the wiki for keeping track of customers and deals: organizations,
the people you talk to, deals that move through a pipeline of stages, and the calls, meetings, emails,
tasks and notes around them.

It is deliberately **separate from spaces**. CRM records do not show up in search or the activity feed, and space
roles do not give access to it. The assistant and MCP clients act as their user, so they reach the CRM
only for people with a CRM role, within that role (see [MCP](../mcp.md#sales-crm)).

## Access

Nobody can see the CRM until a superadmin grants them a CRM role under **Administration → CRM access**.
That includes admins and the superadmin themselves. There are three roles:

| Role | Can |
|---|---|
| Viewer | Read organizations, contacts, deals and activities |
| Editor | Also add and change records, move deals and plan or log activities |
| Manager | Also delete records and change the pipeline stages |

People with a role see **Sales CRM** in the left menu. Revoking the role closes the CRM for them at once.
Grants, revocations and every change to a CRM record are written to the audit log.

## The pipeline

![Pipeline](../images/guide/crm-pipeline.png)

Open deals are cards in stage columns. Each column shows the number of deals, their total value and a bar
for the stage's win probability. Above the board are the pipeline value and the **weighted forecast**:
each deal's value times its stage's probability, summed per currency.

- Drag a card to another column, or within a column to reorder it.
- While dragging, **Won** and **Lost** drop zones appear at the bottom of the screen.
- A card shows the deal's next planned activity, red when overdue and amber when due today. A deal with
  nothing planned says **No next step**, so stalled deals stand out.
- Filter by text or show only your own deals.

## Deals, organizations and contacts

![Deal](../images/guide/crm-deal.png)

A deal has a value and currency, an organization, a contact person, an owner and an expected close date.
The stage path at the top moves it with one click; **Won**, **Lost** (with an optional reason) and
**Reopen** close and reopen it. Picking a contact fills in their organization.

Organization pages list their people, deals and every activity on the organization, its contacts and its
deals. Contact pages do the same for a person. Deleting an organization or contact keeps their deals.

## Activities

Plan a call, meeting, email or task with a due time, or log a note of what happened. Tick an activity to
mark it done; it then moves to the history. The **Activities** tab lists your planned activities, or
everyone's, across all deals.

## Stages

Managers edit the stages under **Stages**: rename them, reorder them, set the win probability and add new
ones. A stage can be deleted once it holds no deals. New installs start with New lead, Contacted, Needs
analysed, Proposal sent and Negotiation.
