# Customer support

A **support** space turns email into tickets. Customers write to your support address; each new email
becomes a ticket, answers from the customer join the ticket's conversation, and agents reply from the
ticket. An FAQ helps agents answer, and AI can draft the reply.

## Set up

1. Create a space of type **Support**. It starts with a Ticket type and a Support workflow (New, Open,
   Waiting on customer, Resolved, Closed), an **FAQ** with two example articles and a **Reply guidelines** page.
2. In **Space settings → Mailboxes**, connect the support mailbox. ProWiki signs in to check the settings;
   only mail that arrives after that becomes tickets. The server needs `PROWIKI_SECRET_KEY`, because
   passwords and client secrets are stored encrypted.
   - **IMAP and SMTP**: any mail provider. Use an app password where two-step sign-in is on.
   - **Exchange Online (Microsoft Graph)**: register an app in Entra ID with the application permissions
     `Mail.ReadWrite` and `Mail.Send` (admin consent), and limit it to the support mailbox with an
     [application access policy](https://learn.microsoft.com/graph/auth-limit-mailbox-access).

![Mailbox settings](../images/guide/support-mailboxes.png)

ProWiki checks the mailbox every minute; **Check for mail now** reads it at once. Attachments are saved on
the ticket.

## Answer tickets

The ticket shows the conversation, oldest first, with quoted text folded away. Write the reply below it:
it goes to the requester (and those the customer copied), from the mailbox, with its signature, threaded
under the customer's email. The subject carries the ticket key, such as `[SUP-12]`, so answers find their
ticket even when a mail client drops the reply headers. **and set status** moves the ticket, by default to
*Waiting on customer*. When the customer answers, a waiting or resolved ticket opens again and its
watchers and assignee are told. Automatic replies, such as out-of-office messages, are shown but do not
reopen tickets.

**Suggested answers** lists FAQ articles and answered tickets that match the question; **Insert** puts
one into the reply.

![Suggested answers](../images/guide/support-suggestions.png)

## AI drafts

When the AI assistant is on (AI settings) and the space is open to AI, **Draft with AI** writes a reply
from the conversation, the matching FAQ articles, earlier answers to similar tickets and the **Reply
guidelines** page (any page labeled `support-guidelines`). Add instructions, such as "offer a call", to
steer it. The agent always reviews the draft before sending; nothing is sent automatically.

![AI draft](../images/guide/support-ai-draft.png)

## The FAQ

An FAQ article is any page in the space with the label `faq`. **FAQ** in the space menu lists and searches
them. On an answered ticket, **Save as FAQ** makes an article from the question and the reply.

![FAQ](../images/guide/support-faq.png)
