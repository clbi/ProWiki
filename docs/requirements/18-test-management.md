# Test management

See [Test management](../guide/tests.md).

```gherkin
Feature: Test management spaces
  As a tester or QA lead
  I want test cases, test cycles and their results next to the work they test
  So that we know what is tested, how it went and what failed

  @TEST-001
  Scenario: New test management space
    When I create a space of type Test management
    Then it has the item types Test case (workflow Draft, In review, Approved, Deprecated),
      Test plan and Test cycle (workflow Not started, In progress, Done) and Bug (Open, In progress, Fixed, Closed)
    And a Test case has objective, precondition, folder, component, test type and estimated time
    And a Test cycle has environment and version
    And the space shows Tests in its navigation and has a Test management start page

  @TEST-002
  Scenario: Test script
    Given a test case
    When an editor saves steps with an action, test data and expected result
    Then the steps are kept in order and empty steps are dropped
    And a step with data but no action is refused
    And viewers cannot change the script

  @TEST-003
  Scenario: Folders
    Given test cases with folders such as Billing/Payments
    When I open Tests
    Then the folders show as a tree with the number of cases in and below each
    And picking a folder lists the cases in it and its subfolders

  @TEST-004
  Scenario: What a test case tests
    Given a test case linked with "tests" to a story
    Then the story shows Test coverage with the test case and its latest result
    And Traceability lists the story with its test cases and an overall result
    And people who cannot see the test case see no coverage from it

  @TEST-005
  Scenario: Test cycle
    Given a test cycle
    When an editor adds test cases to it
    Then each case is added once, not executed
    And items that are not test cases are refused
    And the cycle shows its progress per result, and cycles under a test plan are grouped by plan

  @TEST-006
  Scenario: Executing a test case
    Given a test case in a cycle
    When an editor marks each step Pass, Fail or Blocked with an actual result
    Then the result is Fail if a step failed, else Blocked if a step was blocked, Pass if all passed,
      and In progress if only some steps have a result
    And the editor may set the result, environment and comment by hand
    And who ran it and when are recorded, with an audit log entry
    And later changes to the script do not change the steps of the run

  @TEST-007
  Scenario: Defects
    Given a failed run
    When an editor raises a bug from it
    Then a Bug is created in the space with the failed steps, expected and actual results
    And it is listed as a defect of the run
    And an existing item can be linked as a defect by its key, and defects can be removed

  @TEST-008
  Scenario: Execution history
    Given a test case run in several cycles
    Then the test case lists its results per cycle, latest first
    And the library shows the latest result and its cycle

  @TEST-009
  Scenario: Testing through MCP
    Given an MCP client or the assistant acting for an editor
    Then it can list and read test cases and cycles, read coverage, save a test script,
      add test cases to a cycle, record results per step or overall, and raise or link bugs
    And the same permissions and audit log apply as in the web UI
```
