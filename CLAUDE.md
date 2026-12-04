# ProWiki

Process wiki with issue tracking, workflows and GRC (risk, compliance, ISMS/PIMS). Single Go binary with an embedded React frontend, backed by Postgres. See `docs/spec.md`, `docs/backlog.md` and `docs/adr/`.

## Agent skills

### Issue tracker

Issues are tracked in GitHub Issues for `clbi/ProWiki`, via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

Default vocabulary: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `CONTEXT.md` at the root and ADRs in `docs/adr/`. See `docs/agents/domain.md`.
