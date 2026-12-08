# Risk management

See [Managing risks](../guide/risks.md) and spec section 5.2.

## Risk matrix

```gherkin
Feature: Organisation risk matrix
  As an administrator
  I want one risk matrix for the whole organisation
  So that risk scores are comparable across spaces

  @RISK-001
  Scenario: Configure the matrix
    Given I am an admin
    When I open Risks > Risk matrix
    Then I can set the size, the likelihood and impact step names, the levels with colours and starting scores,
      the risk appetite and who approves accepted risks within appetite

  @RISK-002
  Scenario Outline: Matrix validation
    When I save a matrix with <input>
    Then it is refused with "<message>"
    Examples:
      | input                                   | message                                   |
      | 2 likelihood steps                      | the matrix must be square, 3x3 to 6x6     |
      | 5 likelihood and 4 impact steps         | the matrix must be square, 3x3 to 6x6     |
      | an empty or 41 character axis label     | axis labels must be 1 to 40 characters    |
      | 1 level, or 7 levels                    | use 2 to 6 levels                         |
      | a first level starting at 2             | the first level must start at 1           |
      | levels not increasing                   | levels must start at increasing scores    |
      | appetite 30 on a 5x5 matrix             | risk appetite must be 1 to 25             |

  @RISK-003
  Scenario: Shrinking needs rescoring
    Given risks are scored 5 on a 5x5 matrix
    When I change the matrix to 4x4
    Then it is refused until those risks are rescored
```

## Recording and assessing risks

```gherkin
Feature: Risk assessment

  @RISK-020
  Scenario: Record a risk
    Given I am an editor in a space with a Risk type
    When I create a risk "Ransomware encrypts file servers"
    Then I can fill in category, owner, threat, vulnerability and affected assets

  @RISK-021
  Scenario: Inherent score from the matrix
    When I set likelihood 4 and impact 5 on a 5x5 matrix
    Then the inherent score is 20 and its level and colour come from the matrix

  @RISK-022
  Scenario: Treatment and residual risk
    When I choose a treatment (mitigate, accept, transfer or avoid) and describe the plan
    And set residual likelihood and impact
    Then the residual score and level are calculated

  @RISK-023
  Scenario: Effective score
    Then the score that counts is the residual score when assessed, otherwise the inherent score
    And a risk is "above appetite" when that score is higher than the appetite

  @RISK-024
  Scenario: Review date in the annual wheel
    When I set a review date on a risk
    Then the review shows in the annual wheel

  @RISK-025
  Scenario: Linked controls
    When a control is linked to the risk as mitigating it
    Then the control is listed on the risk

  @RISK-026
  Scenario: Assessment is an item change
    When a risk is assessed
    Then the change is in the item's history, the activity feed and the audit log
```

## Acceptance

```gherkin
Feature: Risk acceptance

  @RISK-040
  Scenario: Accept sends the risk for a decision
    When I choose the treatment "accept"
    Then the risk waits for an acceptance decision
    And the approvers are notified with the score and the appetite

  @RISK-041
  Scenario Outline: Who decides
    Given the matrix approver setting is "<setting>" and the risk's effective score is <relation> the appetite
    Then the decision is made by <who>
    Examples:
      | setting     | relation    | who                                              |
      | space_admin | at or below | space admins of the risk's space (or any admin)  |
      | space_admin | above       | an organisation admin                            |
      | admin       | at or below | an organisation admin                            |

  @RISK-042
  Scenario: Record the decision
    When an approver approves or rejects the acceptance with a note of at most 2000 characters
    Then the decision, who made it, the note and the time are kept on the risk and in the audit log

  @RISK-043
  Scenario: No decision when nothing is pending
    When someone decides on a risk that is not waiting for acceptance
    Then it is refused with "this risk is not waiting for an acceptance decision"
```

## Register

```gherkin
Feature: Risk register

  @RISK-060
  Scenario: Organisation-wide register
    When I open Risks in the left menu
    Then I see risks from every space I can see
    And counts of risks, risks above appetite, acceptances waiting for a decision and reviews due
    And heat maps of inherent and residual risk
    And a table with owner, inherent and residual level, treatment, status and next review

  @RISK-061
  Scenario: Filter and export
    Then I can filter by space, include closed risks, and export to Excel or CSV

  @RISK-062
  Scenario: Restricted risks stay hidden
    Given a risk restricted to "HR"
    Then it is not counted or shown for people outside "HR"
```
