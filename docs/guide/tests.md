# Test management

A **Test management** space holds test cases and the test cycles that run them, in the way Jira teams use
a test management plugin: a test case library in folders, step-by-step scripts, cycles with a result per
step, bugs raised from failed tests, and traceability to the stories and requirements that are tested.

Create one under **Spaces → New space** and pick *Test management*. It starts with the item types Test case,
Test cycle, Test plan and Bug, and a start page.

## Test cases

Open **Tests** in the space. Test cases are listed with their folder, number of steps, what they test, their
status and their latest result. Folders come from the *Folder* field of each case (such as `Billing/Payments`)
and show as a tree on the left.

![Test case library](../images/guide/tests-library.png)

A test case has an objective, a precondition, priority, component and test type, and a **test script**: steps
with an action, test data and the expected result. Use **Edit steps** to add, reorder and remove steps. Test
cases go Draft, In review and Approved; Deprecated cases keep their history but are not offered for new cycles.

Link a test case to the story, requirement or control it tests with the link type **tests**. Under
**Executions** the case shows its result in every cycle.

![A test case with its script and executions](../images/guide/tests-case.png)

## Test cycles and plans

A test cycle is one round of testing, such as a regression run for a release on staging. It has an
environment, a version, dates and an assignee. Group the cycles of a release under a **test plan** by
setting the plan as the cycle's parent. The **Test cycles** tab shows each cycle's progress, per plan.

![Test cycles grouped by plan](../images/guide/tests-cycles.png)

## Running tests

Open a cycle and use **Add test cases** to pick cases from the library, by folder or text. Click a case to run
it: mark each step Pass, Fail or Blocked and write the actual result. The result of the case follows from its
steps (a failed step fails it, a blocked step blocks it, all passed passes it), or pick one yourself. Add the
environment and a comment, and **Save result**.

From a failed run, **Raise bug** creates a Bug in the space with the failed steps, expected and actual results
in its description, and links it to the run. You can also link an existing bug by its key. The results are
kept with the steps as they were run, so later changes to the script do not rewrite history. Every result is
recorded in the audit log.

![Running a test case in a cycle](../images/guide/tests-cycle-player.png)

## Coverage and traceability

A story or requirement that a test case tests shows **Test coverage**: its test cases with their latest results.

![Test coverage on a story](../images/guide/tests-coverage.png)

The **Traceability** tab lists every tested item with its test cases and an overall result, and the test
cases that are not linked to anything yet.

![Traceability](../images/guide/tests-traceability.png)

## Through MCP and the assistant

Copilot, Claude or the in-app assistant can do the same through the test tools: list and read test cases
and cycles, write a test script, add cases to a cycle, record results and raise bugs. See [MCP](../mcp.md).
For example: "Run through QA-10 with me and record the results" or "Which stories in release 2.4 have failing
tests?".

## Who can do what

Space viewers see test cases, cycles and results. Editors write test cases, plan cycles and record results.
People see coverage and runs only for test cases and cycles they can see.
