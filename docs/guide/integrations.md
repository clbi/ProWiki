# Integrations and automation

## Automation rules

![Automation rules](../images/guide/automation.png)

Space admins add rules under **Settings > Automation**. A rule has:

- A **trigger**: an item is created or moves to a status, a GitLab event (branch created, merge request
  opened, merged or closed, pipeline failed or succeeded), or an inbound webhook.
- An optional **condition** in the [query language](work.md#the-query-language), such as `type = bug`.
- One or more **actions**: move the item to a status, assign it, add a label, write a comment, or update
  fields. Comments can use placeholders from the event, such as `{{url}}`, `{{ref}}`, `{{title}}` and
  `{{user}}`.

**Recent runs** shows what each rule did and why it skipped or failed.

## GitLab

For a step-by-step walkthrough with screenshots (in Swedish), see [Flytta ärenden automatiskt från Git](git-koppling.md).

Product managers work on stories in ProWiki while developers stay in GitLab. Connect them under
**Settings > GitLab**:

1. Add a connection. ProWiki shows a webhook URL and a secret token; the secret is shown only once.
2. In GitLab, add a webhook to the project or group with that URL and token, for push, merge request and
   pipeline events.
3. Mention item keys such as `PAY-6` in branch names, merge request titles and descriptions, or commit
   messages.

ProWiki links the branches, merge requests and commits to the item, where they appear with their state.
Add automation rules to move the work: for example, *when a merge request is opened, move to In review*,
and *when it is merged, move to Done*. Every delivery is logged and can be replayed.

## Issue sync with GitLab, GitHub and Azure DevOps

Product managers shape stories in ProWiki; developers work on issues in their own tracker. Under **Space settings >
Issue sync**, a space admin connects a GitLab project, a GitHub repository or an Azure DevOps project with an
access token (stored encrypted; the server needs `PROWIKI_SECRET_KEY`).

- Pick item types to send automatically, such as Story. Any other item can be sent from its page with
  **Create issue in GitLab** (or GitHub, Azure DevOps).
- ProWiki keeps the issue's title, description (as Markdown, or HTML in Azure DevOps) and labels up to date,
  with a link back to the item. Edit those in ProWiki: changes made in the tracker are overwritten.
- Moving the item to a done status closes the issue, and moving it back reopens it. Closing or reopening the
  issue in the tracker moves the item, checked every two minutes, so ProWiki needs no public address.
- The item page shows the issue and its state. **Stop syncing** keeps the issue but stops updates.

Tokens: GitLab needs the `api` scope, GitHub a fine-grained token with read and write access to issues, and
Azure DevOps a personal access token with Work Items (read and write). In Azure DevOps choose the work item type
(User Story by default); its done and active states are found automatically.

## Inbound webhooks

**Settings > Webhooks** accepts JSON from other tools, such as monitoring or a service desk. Map paths in the
payload to an event name, an item key, or a custom field to match on, and optionally create an item when
nothing matches, such as *Incident: {{title}}*. Inbound webhooks trigger automation rules like GitLab events
do.

## Outbound webhooks

Outbound webhooks send ProWiki events to your URL: items created, updated, moved, commented on or deleted,
and pages created or updated. Requests are signed with HMAC-SHA256 in the `X-ProWiki-Signature` header and
retried with backoff. Use **Send test event** to check the endpoint, and the delivery log to see and retry sends.

## Exports and the API

- Item lists, the risk register, controls, the Statement of Applicability and the page register export to
  **Excel** and **CSV**.
- **Settings > Export** downloads a whole space as a ZIP with pages, items and attachments.
- Everything in the app is available through the REST API, described in `/api/v1/openapi.yaml`. Create a
  personal **API token** from the key icon at the top right.
