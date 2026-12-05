# Contract management

A **contracts** space keeps the contracts with customers, suppliers and partners: who the contract is
with, who owns it, what it is worth, how long it runs and when notice must be given. ProWiki reminds the
owner before the notice deadline, renews contracts that renew automatically and links contracts to the
suppliers they cover.

## Set up

Create a space of type **Contracts**. It starts with:

- a **Contract** item type with counterparty, contract type, contract owner, contract number, value,
  currency, billing, signed date, start and end dates, notice period (months), automatic renewal and
  renewal term, how many days before the notice deadline to remind (60 if empty), a link to the signed
  document, and whether the counterparty processes personal data for us (yes creates a task for the data
  processing agreement);
- a **Contract** workflow: Draft, In review, Awaiting approval, Active, Expiring, Renewed, Terminated and
  Expired. Only space admins can **Approve** (Awaiting approval to Active); space admins can change that
  under Space settings → Workflows;
- a **Task** type for follow-up work, the pages **Contract management** and **Contract process**, and a
  yearly **Contract portfolio review** under Recurring work.

## The register

**Contracts** in the space menu lists every contract with its supplier, owner, value, term and notice
deadline (the end date minus the notice period). Contracts near the deadline are yellow and contracts past
it are red. Show open contracts, the ones that need a decision, or all of them; **New contract** creates one.

![Contract register](../images/guide/contracts-register.png)

## Reminders and renewal

ProWiki checks contracts every hour:

- When an active contract reaches the reminder window before its notice deadline, it moves to
  **Expiring** and the contract owner, the assignee and the watchers get a reminder. Another reminder comes a
  week before the deadline, and one when it has passed.
- After the end date, a contract that renews automatically gets a new end date (one renewal term later)
  and stays active. Other contracts move to **Expired**.
- When you set a later end date on an expiring contract, it goes back to Active by itself. You can also
  **Extend** it, **Renew** it when a new contract replaces it, or **Terminate** it.

![Reminder in the notifications](../images/guide/contracts-reminder.png)

Notice deadlines and end dates also show on the **annual wheel** and calendar, under Contracts.

## Suppliers

Link a contract to the supplier with **is contract for** under Links on the contract. The supplier (for
example in a supplier register, the ISMS supplier list or the PIMS processors) then shows **has contract**
with the contract's status, and the register shows the supplier next to the contract.

![A supplier with its contract](../images/guide/contracts-vendor.png)
