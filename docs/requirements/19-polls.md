# Polls

See [Polls](../guide/polls.md).

```gherkin
Feature: Poll spaces
  As someone who leads a workshop or meeting
  I want people to vote from their phones
  So that everyone's view counts and risks are scored together

  @POLL-001
  Scenario: New poll space
    When I create a space of type Polls
    Then the space shows Polls in its navigation and has a Polls start page

  @POLL-002
  Scenario: Making a poll
    Given an editor of the space
    When they create a poll
    Then it is a draft with an eight-digit code, live, anonymous and for people with access to the space
    And they can add multiple choice, rating, risk and free text questions, reorder, change and remove them
    And viewers do not see the draft in the list

  @POLL-003
  Scenario: Joining
    Given a poll
    When a signed-in person enters its code or scans its QR code
    Then they see that the poll has not started, the question to answer, or the results once it is closed
    And someone without access to the space is told that no poll has the code,
      unless the poll is open to anyone signed in who has the code

  @POLL-004
  Scenario: Live poll
    Given an open live poll
    Then participants see and can answer only the question the presenter is on
    And the presenter's screen shows how many have answered, not what

  @POLL-005
  Scenario: Self-paced poll
    Given an open self-paced poll
    Then participants see and can answer every question

  @POLL-006
  Scenario: Voting
    Given a question that is open for voting
    When a participant answers it again
    Then the new answer replaces the earlier one
    And answers that do not fit the question are refused
    And answers are refused when the poll is not open, the results are shown or the space is archived

  @POLL-007
  Scenario: Showing results
    When an editor shows the results of a question
    Then voting on it stops and participants see the results
    And hiding them again reopens the voting with the answers kept
    And closing the poll shows participants the results of every question

  @POLL-008
  Scenario: Anonymous polls
    Given an anonymous poll
    Then no one is told who answered what, and votes are not written to the audit log
    And in a poll that is not anonymous, only editors of the space see who answered what
    And whether a poll is anonymous cannot change once someone has answered

  @POLL-009
  Scenario: Changing a question with answers
    Given a question that someone has answered
    Then only its text and description can change until an editor clears the answers

  @POLL-010
  Scenario: Scoring a risk together
    Given a risk question on the inherent or residual risk of a risk
    When participants have placed it on the risk matrix
    Then the result shows the answers per cell, the averages and the median,
      and points out when answers are two or more steps apart
    And participants who cannot see the risk see its title only

  @POLL-011
  Scenario: Saving the agreed score
    Given a risk question with answers
    When an editor who may also edit the risk saves a likelihood and impact
    Then the inherent or residual score of the risk changes, with history and an audit log entry
    And an accepted risk asks for approval again
    And an editor of the poll who may not edit the risk is refused
```
