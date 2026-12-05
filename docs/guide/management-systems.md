# Management systems and the annual wheel

## Starting from a template

When you create a space of the **Management system** type you can start from a template:

- **ISMS (ISO/IEC 27001)**: scope, policies, risk method, asset and supplier registers, incidents,
  internal audit and management review. It adds 22 pages of policies and procedures to adapt, register and
  workflow types for assets, suppliers and security incidents, and recurring activities such as access
  reviews, backup restore tests and the management review.
- **PIMS (ISO/IEC 27701 and GDPR)**: a record of processing activities, DPIAs, data subject requests and
  personal data breaches with deadlines, a processor register, privacy policies and recurring activities
  such as retention checks and privacy training.

![The ISMS space](../images/guide/isms.png)

The pages follow the clauses of the standard, so the space reads like the management system itself. Templates
set approval on policy pages, so changes are approved before they are published. Adapt the text to your
organisation, set owners and review dates under **Properties**, and you have a working system on day one.

Registers are item types with their own fields and workflows. Types can set a due date automatically: a new
personal data breach is due in 3 days, matching the 72 hours to notify the authority, and a data subject
request in 30 days.

## Reporting incidents

Everyone needs to be able to report a security incident at once, also people with no access to the ISMS.
**Report an incident** at the bottom of the left menu opens a short form for any member (not guests): what
happened, details, and the fields the type asks for, such as incident type, severity and affected systems.
The report becomes an item in the space that handles it, with the reporter set. Under **My reports** the
reporter follows its status, without seeing anything else in the space.

In ISMS spaces, security incidents are reportable, and in PIMS spaces personal data breaches are. Any item
type can be made reportable in **Space settings › Item types**: tick **Reportable**, choose which fields go in
the report form (**In report form**), and choose a group under **Notify about new items**, such as your
security team. The group's members are told about every new item at once, by notification and email, and
start watching it. Without a group, the space admins are told. Only people who can see the space are
reached, so give the group access to it.

## Recurring work

**Recurring work** in the space menu holds activities that repeat: an access review every quarter, a
supplier review every year, a restore test every month. For each one, set the title, the item type, a
category, a schedule (such as *every 3 months* or *every year on 15 March*), an owner and how many days
ahead the task should be created. ProWiki creates the item when the lead time is reached, assigned to the
owner. **Run now** creates the next one immediately.

## The annual wheel

![The annual wheel](../images/guide/wheel.png)

**Annual wheel** in the left menu shows the year at a glance: recurring activities, scheduled control tests,
page reviews and risk reviews from all spaces you can see. Each ring is a category, and each dot an event,
coloured as done, overdue, open or planned. Switch to **Calendar** or **List**, step between years, or filter
to one space. The **Coming up** list, also on the home page, shows what is next.
