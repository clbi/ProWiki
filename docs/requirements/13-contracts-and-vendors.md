# Contracts and vendor management

See [Contract management](../guide/contracts.md) and [Vendor management](../guide/vendors.md).

## Contracts

```gherkin
Feature: Contract register
  As a contract owner
  I want contracts with their terms and deadlines in one register
  So that no notice deadline is missed

  @CON-001
  Scenario: New contracts space
    When I create a space of type Contracts
    Then it has a Contract type with counterparty (required), contract type, contract owner, contract number,
      value, currency, billing, signed date, start and end dates, notice period in months, automatic renewal,
      renewal term, reminder days (60 if empty), a link to the signed document and "processes personal data"
    And the Contract workflow: Draft, In review, Awaiting approval, Active, Expiring, Renewed, Terminated, Expired
    And a Task type, the pages Contract management and Contract process,
      and a yearly Contract portfolio review under Recurring work

  @CON-002
  Scenario: Approval by space admins
    Given a contract is Awaiting approval
    When an editor tries Approve
    Then it is refused
    And a space admin can Approve it to Active once counterparty and start date are filled in

  @CON-003
  Scenario: Personal data creates a DPA task
    When I answer yes to "processes personal data for us" on a contract
    Then a task for the data processing agreement is created and linked

  @CON-004
  Scenario: Register view
    When I open Contracts in the space menu
    Then I see every contract with supplier, owner, value, term and notice deadline (end date minus notice period)
    And contracts near the deadline are yellow and past it red
    And I can show open contracts, those needing a decision, or all
```

```gherkin
Feature: Contract reminders and renewal
  ProWiki checks contracts every hour.

  @CON-020
  Scenario: Enter the reminder window
    Given an active contract whose notice deadline is 60 days away and reminder days is 60
    When the hourly check runs
    Then the contract moves to Expiring
    And the contract owner, the assignee and the watchers get a reminder

  @CON-021
  Scenario: Week and deadline reminders
    Then another reminder is sent a week before the notice deadline, and one when it has passed
    And each reminder is sent only once per deadline

  @CON-022
  Scenario: Automatic renewal
    Given a contract with automatic renewal and a renewal term of 12 months
    When its end date passes
    Then the end date moves 12 months later and the contract stays Active

  @CON-023
  Scenario: Expiry
    Given a contract without automatic renewal
    When its end date passes
    Then it moves to Expired

  @CON-024
  Scenario: Later end date returns to Active
    Given an Expiring contract
    When I set a later end date that leaves the reminder window
    Then it returns to Active by itself
    And I can also Extend, Renew (when a new contract replaces it) or Terminate it

  @CON-025
  Scenario: Annual wheel
    Then notice deadlines and end dates show in the annual wheel and calendar under Contracts

  @CON-026
  Scenario: Link to suppliers
    When I link a contract to a supplier with "is contract for"
    Then the supplier shows "has contract" with the contract's status
    And the register shows the supplier next to the contract
```

## Vendor management

```gherkin
Feature: Vendor management
  As a vendor manager
  I want vendors through their whole life cycle
  So that we meet ISO 27001 A.5.19-A.5.23, GDPR art. 28, DORA and NIS2 supply chain requirements

  @VEN-001
  Scenario: New vendor management space
    When I create a space of type Vendor management
    Then it has the types Vendor, Vendor assessment, Vendor offboarding, Risk and Task
    And pages: a vendor management policy, criticality and tiering, due diligence and offboarding procedures,
      questionnaires (information security, privacy, business continuity, DORA ICT, NIS2 supply chain)
      and Registers with live views (all vendors, critical vendors, DORA register of information,
      NIS2 supply chain, processors and data transfers, vendor risks)
    And recurring work: yearly review of critical vendors, a quarterly register check,
      the DORA register of information and a yearly vendor risk review

  @VEN-002
  Scenario: Vendor lifecycle
    Then a vendor moves through Proposed, Due diligence, Active, Under review, Offboarding, Offboarded (or Rejected)

  @VEN-003
  Scenario: Approving a vendor needs key facts
    When I move a vendor to Active without criticality, a vendor owner or an assessment date
    Then the move is refused and the missing fields are named

  @VEN-004
  Scenario: Processor creates a DPA task
    When I answer yes to "Processes personal data on our behalf?"
    Then a task to sign a data processing agreement is created and linked

  @VEN-005
  Scenario: Assessment
    Given a vendor assessment is a child of the vendor
    When I complete it without an outcome or a residual risk
    Then completion is refused

  @VEN-006
  Scenario: Offboarding
    Given a vendor offboarding is a child of the vendor
    When I complete it before access is revoked, data is returned or deleted and the contract is terminated
    Then completion is refused

  @VEN-007
  Scenario: Vendor risks
    Given a risk linked to a vendor with "relates to"
    Then it shows under Vendor risks in the space menu and in the organisation risk register

  @VEN-008
  Scenario: Contracts on vendors
    Given a contract in a contracts space is linked to the vendor
    Then the vendor shows its contracts
```
