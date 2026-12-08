# Customer support

See [Customer support](../guide/support.md).

## Mailboxes

```gherkin
Feature: Support mailboxes
  As a support lead
  I want email to the support address to become tickets
  So that agents answer from ProWiki

  @SUP-001
  Scenario: New support space
    When I create a space of type Support
    Then it has a Ticket type, the Support workflow (New, Open, Waiting on customer, Resolved, Closed),
      an FAQ with two example articles and a Reply guidelines page

  @SUP-002
  Scenario Outline: Connect a mailbox
    Given PROWIKI_SECRET_KEY is set and I am a space admin
    When I connect a mailbox with "<kind>" under Space settings > Mailboxes
    Then ProWiki signs in to check the settings before saving
    And passwords and client secrets are stored encrypted
    Examples:
      | kind                                                    |
      | IMAP and SMTP                                           |
      | Exchange Online (Microsoft Graph, Mail.ReadWrite and Mail.Send) |

  @SUP-003
  Scenario: Only new mail
    Given I connected the mailbox at 10:00
    Then only mail that arrives after 10:00 becomes tickets

  @SUP-004
  Scenario: Polling
    Then ProWiki checks each mailbox every minute
    And "Check for mail now" reads it at once
    And mailboxes of archived spaces are paused
```

## Tickets and replies

```gherkin
Feature: Tickets

  @SUP-020
  Scenario: New email becomes a ticket
    When a customer writes to the support address
    Then a ticket is created with the requester's name and email
    And the email's attachments are saved on the ticket

  @SUP-021
  Scenario: Answers join the ticket
    When the customer answers
    Then the email is added to the ticket's conversation, found by reply headers
      or by the ticket key in the subject, such as "[SUP-12]"

  @SUP-022
  Scenario: Conversation view
    When I open a ticket
    Then I see the conversation oldest first, with quoted text folded away

  @SUP-023
  Scenario: Reply from the ticket
    When I write a reply and send it
    Then it goes from the mailbox to the requester and those the customer copied
    And it has the mailbox signature, is threaded under the customer's email, and has the ticket key in the subject

  @SUP-024
  Scenario: Reply and set status
    When I use "and set status"
    Then the ticket moves to the chosen status, by default Waiting on customer

  @SUP-025
  Scenario: Customer answer reopens
    Given a ticket is Waiting on customer or Resolved
    When the customer answers
    Then the ticket opens again and its watchers and assignee are told

  @SUP-026
  Scenario: Automatic replies do not reopen
    When an out-of-office or other automatic reply arrives
    Then it is shown on the ticket but does not reopen it
```

## Knowledge and AI drafts

```gherkin
Feature: FAQ and suggested answers

  @SUP-040
  Scenario: FAQ articles
    Then any page in the space with the label "faq" is an FAQ article
    And FAQ in the space menu lists and searches them

  @SUP-041
  Scenario: Suggested answers
    When I open a ticket
    Then Suggested answers lists FAQ articles and answered tickets that match the question
    And Insert puts one into my reply

  @SUP-042
  Scenario: Save as FAQ
    Given an answered ticket
    When I click Save as FAQ
    Then an FAQ page is created from the question and the reply

  @SUP-043
  Scenario: Draft with AI
    Given the AI assistant is on and the space allows AI
    When I click Draft with AI, optionally with instructions such as "offer a call"
    Then a reply is drafted from the conversation, matching FAQ articles, earlier answers
      and pages labelled "support-guidelines"
    And nothing is sent until I review and send it

  @SUP-044
  Scenario: No AI draft when AI is off
    Given AI is off globally or for the space
    Then Draft with AI is not offered
```
