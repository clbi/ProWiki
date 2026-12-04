# 0006: GitLab integration through inbound webhooks and rules

Status: accepted (2026-12-04)

## Context
Product managers work in ProWiki, developers in GitLab. Items should move
automatically when work happens in GitLab.

## Decision
- One integration per GitLab project or group, with a generated webhook URL
  and secret (`X-Gitlab-Token`, compared in constant time).
- Deliveries are stored first and processed by a background job, so the
  webhook returns quickly and failed processing can be replayed.
- Item keys (`ABC-123`) are parsed from branch names, MR titles and
  descriptions, and commit messages.
- Events become generic automation triggers (`gitlab.mr.merged`,
  `gitlab.pipeline.failed`, ...) evaluated by the same rule engine as other
  automation. Default rules are created with the integration.
- Optional outbound sync with a GitLab access token (create GitLab issue from
  a story, post status back).
- Generic inbound webhooks use the same pipeline with a JSON mapping step.

## Consequences
- Adding GitHub or Azure DevOps later is a new event parser, not a new
  engine.
- Idempotency: deliveries are deduplicated on GitLab's event UUID header.
