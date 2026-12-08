# Sales CRM

The sales CRM keeps track of customers and deals: organizations,
the people you talk to, deals that move through a pipeline of stages, and the calls, meetings, emails,
tasks and notes around them.

The CRM lives in **Sales CRM spaces**. Create as many as you need, for example one per team or market; each
has its own pipeline, organizations, contacts, deals and activities, and records never link across spaces.
CRM records do not show up in search or the activity feed. The assistant and MCP clients act as their user,
so they reach a CRM space only through that user's role in it (see [MCP](../mcp.md#sales-crm)).

## Access

Create a space of type **Sales CRM** under **Spaces**. Its members reach its CRM, with their space role:

| Space role | Can |
|---|---|
| Viewer | Read organizations, contacts, deals and activities |
| Editor | Also add and change records, move deals and plan or log activities |
| Admin | Also delete records, change the pipeline stages and erase personal data |

Add and remove members on the space's overview, as for any space. Your CRM spaces are listed under
**Sales** in the left menu, and inside the space under **Sales CRM**. Removing someone closes the CRM for
them at once. Every change to a CRM record is written to the audit log.

Installs that used the CRM before CRM spaces got one CRM space, **Sales CRM**, holding all earlier records;
everyone who had a CRM role became a member with the same role (managers became admins).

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

Space admins edit the stages under **Stages**: rename them, reorder them, set the win probability and add new
ones. A stage can be deleted once it holds no deals. New CRM spaces start with New lead, Contacted, Needs
analysed, Proposal sent and Negotiation.

## Erasing personal data

When a person asks to be forgotten (GDPR Art. 17), a space admin opens their contact and chooses **Erase
personal data**. The dialog shows what will go, asks for a case reference (such as the number of the data
subject request, never the person's name) and for the contact's name typed again. Erasure cannot be undone.

- The contact is deleted, and so are activities that were only about them (linked to no deal or
  organization).
- Deals and shared activities lose the link to them. Deal values, stages, outcomes and dates stay, so the
  pipeline and forecast still add up.
- Their full name, email and phone number are replaced with `[erased]` in deal titles and notes, activity
  subjects and notes, organization notes and other contacts' notes in the space.
- The space's CRM audit history is redacted the same way. Entries about the contact and their deleted
  activities keep who changed what and when, but lose their values.

Mentions that do not use the full name, email or phone (a first name alone, "her") are not found, so check
the notes of linked deals and the organization afterwards. An organization named after the person, such as
a sole trader, is not changed.

If the request is tracked as an item, for example a **Data subject request** in a PIMS space, give its key.
You must be able to edit it, and it gets a comment saying what was erased, without naming the person.

The **Erasures** tab, for space admins, lists every erasure with who did it, when, the case reference,
the request item and how much was removed. The erasure is also written to the audit log and the
security log, again without personal data. Erasure is only available in the web UI and
the REST API, not through MCP or the assistant.
