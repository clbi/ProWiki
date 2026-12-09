# Discovery (ideas)

See [Evaluating ideas](../guide/discovery.md) and spec section 5.1.

```gherkin
Feature: Evaluate ideas before delivery
  As a product manager
  I want to capture, score and screen ideas
  So that only validated ideas become delivery work

  @IDEA-001
  Scenario: Discovery workflow
    Given an ideas space
    Then the idea type uses the Discovery workflow:
      New, Evaluating, Validated, Approved, Promoted, plus Parked and Rejected

  @IDEA-009
  Scenario: Ideas is a space type
    When I create a space of type "Ideas"
    Then it starts with the Idea type on the Discovery workflow and a Task type for follow-up work
    And its navigation shows Ideas with the Ranked, Matrix and Funnel views for that space
    And its members reach it like any other space: viewers read, editors add and change ideas

  @IDEA-010
  Scenario: Existing ideas move into an ideas space
    Given ideas in product spaces before ideas became a space type
    When ProWiki is upgraded
    Then the ideas move to a new space "Ideas" (key IDEAS) with their comments, history, links and attachments
    And its members are the members of the spaces the ideas came from, each with their highest role
    And an idea's old key, such as PROD-12, still opens it under its new key
    And product spaces no longer have an Idea type

  @IDEA-002
  Scenario Outline: Scoring models
    Given a space admin set the idea type's scoring model to "<model>"
    When I fill in the inputs on an idea
    Then the score is <formula> and updates at once
    Examples:
      | model          | formula                                        |
      | RICE           | Reach x Impact x Confidence / Effort           |
      | ICE            | Impact x Confidence x Ease                     |
      | Value / effort | Value / Effort                                 |
      | Weighted       | the sum of each criterion times its weight     |

  @IDEA-003
  Scenario: Missing inputs
    Given an idea with an empty or zero effort under RICE
    Then no score is shown instead of an error or infinity

  @IDEA-004
  Scenario: Screening questions
    Then an idea shows the screening checklist:
      "Processes personal data?", "Affects security?" and "In regulatory scope (NIS2, DORA, AI Act...)?"

  @IDEA-005
  Scenario: Screening creates follow-up work
    Given answering yes to "Processes personal data?" is set to create a DPIA task
    When I answer yes
    Then a DPIA task is created and linked to the idea

  @IDEA-006
  Scenario: Approval needs screening
    When I move an idea to Approved while screening questions are unanswered
    Then the move is refused and the missing answers are named

  @IDEA-007
  Scenario: Promote an idea
    Given the idea is approved (or the workflow has no approval step)
    When I click Promote and choose a product space and epic (or another type)
    Then a new item of that type is created in that space
    And the idea links to it, shows "Promoted to", and moves to Promoted
    And the idea keeps its comments and history
    And I can only promote into spaces where I can create items

  @IDEA-008
  Scenario Outline: Portfolio views in a space
    When I open Ideas in an ideas space's navigation and choose "<view>"
    Then I see the space's ideas as <result>
    Examples:
      | view   | result                                                   |
      | Ranked | highest score first, with the inputs behind each score   |
      | Matrix | plotted on the two fields the scoring model names        |
      | Funnel | counts per stage of the discovery workflow               |
```
