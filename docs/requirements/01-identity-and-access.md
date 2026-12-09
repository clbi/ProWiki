# Identity and access

Covers sign-in, sessions, global roles, users, groups, provisioning and API
tokens. See ADR [0003](../adr/0003-oidc-authentication.md) and
[0004](../adr/0004-permission-model.md).

## Sign-in with OIDC (Entra ID, Keycloak and other providers)

```gherkin
Feature: Sign in through an OIDC identity provider
  As an employee
  I want to sign in with my organisation account
  So that I do not need a separate password for ProWiki

  @AUTH-001
  Scenario: Sign-in buttons follow the configured providers
    Given the providers "Microsoft" (Entra ID) and "Keycloak" are configured
    When I open ProWiki without a session
    Then I see a sign-in button for each configured provider
    And I see the email and password form only if local accounts are on

  @AUTH-002
  Scenario: Authorization code flow with PKCE
    Given I click the sign-in button of a provider
    When the provider redirects back with an authorization code
    Then ProWiki exchanges the code using PKCE
    And validates the ID token issuer, audience and signature
    And creates a browser session for me

  @AUTH-003
  Scenario: Just-in-time user creation
    Given no ProWiki user exists for my identity
    When I sign in through a provider for the first time
    Then a user is created with my name and email
    And the user gets the "role of new users" from system settings

  @AUTH-004
  Scenario: Link an existing user by verified email only
    Given a ProWiki user with my email exists and has no other provider identity
    And the provider marks my email as verified (or trusts emails, default only for Entra ID)
    When I sign in through that provider for the first time
    Then my provider identity is linked to the existing user

  @AUTH-005
  Scenario: Refuse linking an unverified email
    Given a ProWiki user with my email exists
    And the provider does not mark my email as verified and is not trusted
    When I sign in through that provider
    Then I am not linked to or signed in as the existing user

  @AUTH-006
  Scenario: Group claims set sign-in group memberships
    Given group mappings map the IdP group "sec-team" to the ProWiki group "Security"
    When a user with "sec-team" in the groups claim signs in
    Then the user is a sign-in member of "Security"
    And sign-in memberships of unmapped or removed groups are removed at that sign-in

  @AUTH-007
  Scenario: Bootstrap superadmin from the environment
    Given PROWIKI_BOOTSTRAP_ADMIN_EMAIL is set to my email
    And the identity provider verifies my email
    When I sign in for the first time
    Then I get the superadmin role

  @AUTH-008
  Scenario: Providers from the environment are read-only in the app
    Given a provider is configured with PROWIKI_OIDC_* variables
    When a superadmin opens System settings > Sign-in
    Then that provider is shown as read-only
    And the superadmin can add other providers beside it, with the client secret stored encrypted

  @AUTH-009
  Scenario: Entra guests are not trusted by email
    Given an Entra ID provider that trusts emails
    And I sign in as a guest of the tenant (an idp claim, acct 1 or #EXT# in my user principal name)
    And the token has no xms_edov claim
    When I sign in for the first time
    Then my email counts as unverified, so I am not linked to an existing user with that address
    And with xms_edov true my email counts as verified, and with xms_edov false it never does
```

## Local accounts

```gherkin
Feature: Sign in with email and password
  As an organisation without an identity provider
  I want local accounts
  So that people can sign in with email and password

  @AUTH-020
  Scenario: Local accounts are on by default without OIDC
    Given no OIDC provider is configured and PROWIKI_LOCAL_ACCOUNTS is unset
    When I open ProWiki
    Then I see the email and password sign-in form

  @AUTH-021
  Scenario: Bootstrap admin set-password link
    Given local accounts are on and the bootstrap admin has no password
    When ProWiki starts
    Then it logs a one-time set-password link valid for 24 hours
    And the link is not logged again once the admin has a password

  @AUTH-022
  Scenario: Invite a user
    Given I am an admin and local accounts are on
    When I invite "anna@example.com"
    Then a user is created and a one-time invite link valid for 7 days is made
    And the link is emailed if SMTP is configured, otherwise shown for me to copy

  @AUTH-023
  Scenario: Set a password from a link
    Given I open a valid invite or reset link
    When I choose a password that meets the rules
    Then my password is stored as an Argon2id hash
    And the link can no longer be used
    And I am signed in

  @AUTH-024
  Scenario Outline: Password rules
    When I choose the password "<password>"
    Then it is <result>
    Examples:
      | password                    | result                                 |
      | short                       | rejected: at least 12 characters       |
      | my own email address        | rejected: must not be your email       |
      | twelve-blank-spaces         | rejected if blank after trimming       |
      | a 257 character password    | rejected: at most 256 characters       |
      | correct horse battery       | accepted                               |

  @AUTH-025
  Scenario: Forgot password
    Given email is configured
    When I request a reset for my email
    Then a reset link valid for 1 hour is sent if the account exists
    And the response does not reveal whether the account exists
    And earlier unused links for me stop working

  @AUTH-026
  Scenario: Rate limit failed sign-ins
    Given 10 failed sign-ins for one email, or 50 from one IP address, in the last 15 minutes
    When another sign-in is attempted for that email or from that address
    Then it is refused with "too many failed attempts; try again later"

  @AUTH-027
  Scenario: Change my password
    Given I am signed in with a local password
    When I change it, giving the current password
    Then the new password is stored
    And my other sessions are signed out while the current one stays

  @AUTH-028
  Scenario: SSO users cannot add a password
    Given I sign in through an identity provider
    Then I cannot add a local password to my account
    So that the provider's rules (such as MFA) still apply

  @AUTH-029
  Scenario: Lockout guard
    Given no identity provider is configured
    When a superadmin tries to turn off email and password sign-in
    Then the change is refused
```

## Sessions and security headers

```gherkin
Feature: Browser sessions

  @AUTH-040
  Scenario: Sessions stored in Postgres with a configurable length
    Given the session length setting is 12 hours
    When I sign in
    Then my session expires after 12 hours

  @AUTH-041
  Scenario: Sign out
    When I sign out
    Then my session is deleted and later requests with its cookie are unauthenticated

  @AUTH-042
  Scenario: Disabled users are signed out at once
    Given I am signed in
    When an admin disables my user
    Then my next request is refused and all my sessions and tokens stop working

  @AUTH-043
  Scenario: State-changing requests are protected against CSRF
    Given a request with a session cookie that changes data
    When it does not pass the CSRF check (JSON content type / same origin)
    Then it is refused
```

## Global roles

```gherkin
Feature: Global roles
  Roles are superadmin > admin > member > guest.

  @AUTH-060
  Scenario Outline: What each global role can do
    Given I have the global role "<role>"
    Then I <can>
    Examples:
      | role       | can                                                                          |
      | superadmin | do everything an admin can, plus system settings, AI and MCP settings, AI runs, SCIM tokens, Graph sync and CRM access |
      | admin      | manage every space, users and groups, frameworks and the risk matrix         |
      | member     | create spaces (when "members can create spaces" is on) and use spaces I am a member of |
      | guest      | see only spaces I am added to, and not use the incident report form          |

  @AUTH-061
  Scenario: Admins cannot grant or change superadmin
    Given I am an admin but not a superadmin
    When I try to give someone the superadmin role, or change or reset a superadmin
    Then the change is refused

  @AUTH-062
  Scenario: Change a user's role
    Given I am an admin
    When I change a member to guest under Administration > Users
    Then the user's global role is guest
    And the change is in the audit log with before and after

  @AUTH-063
  Scenario: Users list
    Given I am an admin
    When I open Administration > Users
    Then I see every user with how they sign in and when they last signed in
```

## Groups, Graph sync and SCIM

```gherkin
Feature: Groups
  Groups give many people a role in a space at once and are used in restrictions.

  @AUTH-080
  Scenario: Manage local groups
    Given I am an admin
    When I create the group "HR" and add members
    Then "HR" can be given a space role and be used in page, item, item type and field restrictions

  @AUTH-081
  Scenario: Graph sync updates Entra group members hourly
    Given Graph sync is on for the Entra provider and an Entra group is mapped
    When the hourly sync runs (or a superadmin clicks "Sync now")
    Then the sign-in members of the mapped ProWiki group match the transitive members in Entra
    And members added in ProWiki or by SCIM are not changed
    And a group Graph cannot return is left as it is

  @AUTH-082
  Scenario: Graph fills in groups when the token has too many
    Given Graph sync is on and a user's ID token leaves out the groups claim because of the group limit
    When the user signs in
    Then ProWiki reads the user's groups from Graph instead

  @AUTH-083
  Scenario: SCIM provisioning creates and disables users
    Given a superadmin created a SCIM token and Entra provisions to /scim/v2
    When Entra creates a user
    Then a ProWiki user exists before their first sign-in, matched by email if one exists
    When Entra sets the user inactive or removes them from the app
    Then the user is disabled and signed out and their history stays

  @AUTH-084
  Scenario: SCIM groups
    When Entra provisions the group "Security"
    Then it takes over the ProWiki group with the same name
    And its members are marked "provisioned", apart from members added in ProWiki
    When Entra removes the group from the app
    Then its provisioned members are removed but the group and its space roles stay

  @AUTH-085
  Scenario: SCIM changes are audited
    When SCIM changes a user or group
    Then the audit log records it with source "scim"

  @AUTH-104
  Scenario: SCIM cannot take over a superadmin
    When SCIM tries to change a superadmin's email address, set them inactive or remove them
    Then the request is refused with 403 "mutability" and the superadmin is unchanged
    And another superadmin can still make that change in ProWiki
    When SCIM changes another user's email address
    Then that user is signed out and their unused invite and reset links stop working
```

## API tokens

```gherkin
Feature: Personal API tokens

  @AUTH-100
  Scenario: Create a token
    Given I am signed in
    When I create an API token named "CI" under API tokens
    Then I see the secret once, starting with "pwt_"
    And only a hash of the secret is stored

  @AUTH-101
  Scenario: Token acts as its creator
    Given a token created by me
    When a request sends "Authorization: Bearer pwt_..."
    Then the request has exactly my permissions

  @AUTH-102
  Scenario: Read-only token
    Given my token is read-only
    When it is used for a request that changes data
    Then the request is refused

  @AUTH-103
  Scenario: Expiry and revocation
    Given a token with an expiry date, or that I revoked
    When it is used after expiry or revocation
    Then the request is unauthenticated
    And the token list shows when each token was last used
```

## Access overview

```gherkin
Feature: Access overview for admins
  Admins and superadmins see who has access to what, and can look up one
  user's effective access and where it comes from. The overview only reads;
  roles and restrictions are changed where they live.

  @AUTH-105
  Scenario: Access per space
    Given I am an admin or superadmin
    When I open Access under Administration
    Then I see every space, archived ones included, with the users and groups granted admin, editor and viewer
    And the groups denied the space
    And how many pages, items, item types and fields are restricted in it
    And I can expand a space to see each restriction and who it lets in

  @AUTH-106
  Scenario: Access of one user
    Given I am an admin or superadmin
    When I search for a user under Access, By user, or choose "View access" on the Users page
    Then I see their global role, status and groups
    And for every space they are granted or denied: their effective role and each grant behind it, directly or through a group
    And which group denial or archived state limits the role
    And which restricted pages, items, item types and fields they can and cannot reach

  @AUTH-107
  Scenario: Only admins see the overview
    Given I am a member or guest
    When I request the access overview
    Then the request is refused
```
