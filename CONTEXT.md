# ProWiki domain glossary

**Item**: one unit of work or GRC record in a space (story, task, bug, idea, risk, control test, incident, ROPA entry…). All share the `items` table (ADR 0005).

**Item change**: one thing that happened to an item: created, updated, transitioned, commented or deleted. Every write to an item, including data kept beside it such as a risk assessment, ends by recording its item change (`items.Record`). Recording an item change is the only way history, change hooks, automation, outgoing webhooks, notifications and the audit log are reached for items. _Avoid_: event (that word is taken by automation jobs and webhook payloads).

**Space type**: what a space is for (product, management system, support, contracts, vendor management…). It decides only what a new space starts with (workflow, item types, pages, recurring work) and which extra sections its navigation shows; any space can use any feature afterwards. All space types live in one registry (`internal/spacetypes`). _Avoid_: space kind, space template (a template is a management system starting point such as ISMS).

**Space access**: opening a space on someone's behalf (`spaces.As(p).Open`). It decides what the person may do there (role, archive, delete, CRM) and gives the "archived" refusal. REST handlers and AI tools both go through it; nothing else works out space permissions. Cross-space queries hide archived spaces with `authz.ActiveSpace`.

**Attachment**: a file on a page, item or control, kept in the storage backend chosen in the system settings (ADR 0009). Every attachment, uploaded in the app or arriving by email, goes through `storage.Files.Attach`, which logs suspicious files to the security log and counts a file on a control as evidence. Files outside Postgres are removed with `Files.Purge` after the deleting transaction commits.

**Scheduled task**: periodic background work with a name and an interval, such as "recurring items" or "support mail" (`internal/schedule`). Shared tasks run once per interval across all servers; local ones (reloading settings) run on every server. _Avoid_: job (a job is one queued unit of work in `internal/jobs`, such as sending one email).

**System setting**: a setting superadmins change in the app, which an environment variable can lock (`internal/sysconfig`). Each setting is described once: its name, environment variable, default, checks, and any secret it owns. Rules that another package knows (valid space types, storage that still holds files) are added with `Store.Check` and hold for every change. _Avoid_: config (package config only reads what the server needs before the database is reachable).

**Poll**: a set of questions that people join with a code and answer, live (one question at a time, led by a presenter) or self-paced (`internal/polls`). Its **participants** are whoever answers; they need not be members of the space. Votes are never written to the audit log, because that would name the voters of an anonymous poll. _Avoid_: survey, session, vote (a vote is one participant's answer to one question).
