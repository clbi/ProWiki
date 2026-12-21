# ProWiki: risks, controls, compliance, tests and CRM

Read this when the work goes beyond pages and ordinary items.

## Risks

Risks are items of type `risk` with a risk assessment beside them.

1. `get_risk_matrix` first: it gives the likelihood and impact scales (1 to the matrix size, with
   labels), the score levels and the risk appetite. Map the user's words ("unlikely", "severe") to
   those numbers; do not assume a 5x5 matrix.
2. Create the risk with `create_item` (`type: risk`) in the space's register, then `assess_risk`.
3. `assess_risk` takes inherent `likelihood` and `impact` (before treatment) and
   `residualLikelihood` and `residualImpact` (after). Each pair goes together; 0 clears a pair. Also
   `treatment` (`mitigate`, `accept`, `transfer`, `avoid`), `treatmentPlan`, `owner`, `category`,
   `threat`, `vulnerability`, `assets` and `reviewDate`. Only the fields you pass change.
4. Choosing `accept` asks for acceptance approval. `decide_risk_acceptance` approves or rejects it;
   space admins decide, and risks above the risk appetite need an admin. Always ask the user before
   deciding.
5. `list_risks` lists the register, highest effective score first (`includeClosed` for done ones).
6. Link a mitigating control with `link_control` (`kind: mitigates`, `item: RISK-4`), or link two
   items with `link_items` (`type: mitigates`).

## Controls and compliance

- `list_frameworks` gives framework keys (for example `iso27001`). `search_requirements` finds
  requirements by reference (`A.5.15`) or words ("access control").
- Requirements are always written `framework:ref`, such as `iso27001:A.5.15`.
- `create_control` needs `space`, `ref` (such as `AC-01`) and `title`; add `requirements`, `owner`,
  `status` (`planned`, `in_progress`, `implemented`, `not_applicable`), `effectiveness`
  (`effective`, `partially_effective`, `ineffective`), `testFrequencyMonths` and
  `evidenceFrequencyMonths`.
- `update_control` takes the control id, or its `ref` together with `space`. Record a test with
  `lastTestedAt` and `effectiveness`; record evidence with `lastEvidenceAt`; map or unmap
  requirements with `addRequirements` and `removeRequirements`.
- `link_control` links a control to a risk (`mitigates`), an evidence item (`evidence`, which also
  sets the evidence date to today) or a policy page (`policy`, pass `pageId`).
- `get_soa` reads a space's Statement of Applicability for one framework. Coverage is `covered`,
  `partial`, `gap` or `not_applicable`; pass `coverage: gap` to list only what is missing.
- `set_applicability` marks a requirement applicable or not. A requirement that does not apply
  needs a `justification`.
- `compliance_overview` summarizes coverage, control counts and overdue tests per space and
  framework. Start here for "how compliant are we?".

Typical gap analysis: `compliance_overview` → `get_soa` for the framework → `search_requirements`
for each gap → propose controls → after the user agrees, `create_control` with the requirements →
`link_control` to the relevant risks and policy pages.

## Annual wheel and recurring work

- `get_annual_wheel` for a year shows recurring work, page reviews, risk reviews and contract dates,
  and whether each is done or only planned.
- `create_recurrence` creates an item each time work is due. `rule` is an iCalendar RRULE:
  `FREQ=YEARLY;BYMONTH=3;BYMONTHDAY=1` (every 1 March), `FREQ=MONTHLY;BYDAY=1MO` (first Monday each
  month), `FREQ=MONTHLY;INTERVAL=3;BYMONTHDAY=15` (quarterly on the 15th). Also give `type`,
  `startDate`, and optionally `category` (the wheel's grouping, such as `Audits`), `leadDays`, `owner`
  and `priority`.

## Page approvals

Some pages require approval. `update_page` on them creates a draft; `list_pending_approvals` lists
drafts and whether the user may approve; `decide_page_approval` publishes or rejects one. Only the
page's approvers may decide, and only after the user says so.

## Test management

Test spaces have space type `test`.

- Create test cases, cycles and plans with `create_item` (types `test-case`, `test-cycle`,
  `test-plan`). A cycle's `parent` is its plan. A test case's folder goes in
  `fields: {"folder": "Billing/Invoices"}`.
- `save_test_steps` replaces the whole script: pass every step, each with `action`, optional `data`
  and `expected`.
- Link a test case to what it tests with `link_items` (`type: tests`, from the test case to the story
  or requirement). `get_test_coverage` on a story shows its test cases and latest results.
- Run a cycle: `add_to_test_cycle`, then `record_test_result` per case, with step results in step
  order (the overall result follows from them) or an overall `status`, plus `environment` and
  `comment`. `add_test_defect` raises a bug from a failed run, or links an existing one with `key`.
- `list_test_cycles` and `get_test_cycle` report progress: passed, failed, blocked and not run.

## Sales CRM

- Only members of a CRM space (space type `crm`) get the `crm_*` tools; viewers get the read tools.
- Every tool takes `space`, the CRM space key, which can be left out when the user is in only one.
- Organizations, contacts, stages and owners can be named instead of passing ids.
- `crm_pipeline` gives stages, probabilities and open value. `crm_list_deals` filters by `status`
  (`open`, `won`, `lost`), `stage`, `organization`, `contact` and `owner`.
- `crm_save_organization`, `crm_save_contact`, `crm_save_deal` and `crm_save_activity` create a
  record, or change one when `id` is given. Mark a deal won or lost with `status` (and `lostReason`).
  Activities have a `kind`: `call`, `meeting`, `email`, `task` or `note`.
- CRM data is for people with CRM access only: do not copy it into wiki pages or items unless the
  user asks. Deleting records and changing pipeline stages is done in the web UI.
