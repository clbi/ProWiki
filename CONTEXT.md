# ProWiki domain glossary

**Item**: one unit of work or GRC record in a space (story, task, bug, idea, risk, control test, incident, ROPA entry…). All share the `items` table (ADR 0005).

**Item change**: one thing that happened to an item: created, updated, transitioned, commented or deleted. Every write to an item, including data kept beside it such as a risk assessment, ends by recording its item change (`items.Record`). Recording an item change is the only way history, change hooks, automation, outgoing webhooks, notifications and the audit log are reached for items. _Avoid_: event (that word is taken by automation jobs and webhook payloads).
