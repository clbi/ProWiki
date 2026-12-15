# AI assistant and MCP

See [AI assistant and MCP](../guide/ai.md), [Connecting AI assistants](../mcp.md)
and ADR [0007](../adr/0007-ai-and-mcp.md).

## AI settings and providers

```gherkin
Feature: Bring your own model
  As a superadmin
  I want to connect the assistant to our own model
  So that nothing is sent to an AI model we have not chosen

  @AI-001
  Scenario: Off until turned on
    Given AI has not been turned on
    Then nothing is sent to any AI model and no Assistant panel is shown

  @AI-002
  Scenario Outline: Providers
    Given I am a superadmin on AI settings
    When I choose "<provider>"
    Then I set <settings>
    Examples:
      | provider                         | settings                                                          |
      | AWS Bedrock                      | region and model; credentials from the server's AWS credential chain |
      | Claude API (Anthropic)           | model (default Claude Opus 5.5) and an optional gateway URL       |
      | Azure OpenAI                     | resource endpoint and deployment name                             |
      | OpenAI or OpenAI-compatible      | model and an optional server URL (vLLM, Ollama, LiteLLM)          |

  @AI-003
  Scenario: Keys are never shown
    Then API keys come from the environment or are saved encrypted on AI settings
    And the page shows only whether a key is set

  @AI-004
  Scenario: Tool use required
    Then the configured model must support tool use
    And Claude's reasoning blocks are kept in the conversation so tool use works with thinking on
```

## In-app assistant

```gherkin
Feature: In-app assistant

  @AI-020
  Scenario: Ask a question
    Given the assistant is on
    When I ask "Which stories in Payments are blocked?"
    Then the assistant searches and reads pages, items, risks and controls I can see and answers
    And it knows which page or item I am looking at

  @AI-021
  Scenario: Acts as me
    Then the assistant uses the same tools as the MCP server, as the signed-in user, with exactly my permissions

  @AI-022
  Scenario: Write actions are proposals
    When the assistant wants to create a bug and assign it to Bo
    Then I see a proposal to approve or decline
    And nothing changes until I approve

  @AI-023
  Scenario: Auto-apply chosen actions
    Given a superadmin allowed "create item" without asking
    When the assistant creates an item
    Then it is applied without a proposal
    And only create item, update item, move item and add comment can be auto-applied

  @AI-024
  Scenario: Audit and run log
    When the assistant changes something
    Then the audit log records it with source "ai"
    And every request is logged with user, question, tools used, status and tokens
    And superadmins see Recent assistant runs

  @AI-025
  Scenario: Spaces opted out
    Given a space has "Allow AI in this space" off
    Then the assistant cannot see or change anything in it, for any user
```

## MCP server

```gherkin
Feature: MCP server
  As a developer using Copilot, Claude or another MCP client
  I want to query and update ProWiki from my tools

  @MCP-001
  Scenario: Streamable HTTP endpoint
    Then ProWiki serves MCP over Streamable HTTP at /mcp

  @MCP-002
  Scenario: Turn MCP on and off
    Given I am a superadmin
    When I turn the MCP server off under AI settings > MCP server
    Then /mcp refuses all clients

  @MCP-003
  Scenario: Who may write
    Given write tools are limited to members of the group "MCP writers"
    When a user outside that group connects
    Then they get only the read tools
    And the grant never adds to their space and page permissions

  @MCP-004
  Scenario: Write tools off
    When a superadmin turns off the tools that change data
    Then every client gets only the read tools

  @MCP-005
  Scenario: Read-only access
    Given a read-only API token or an OAuth sign-in with only "mcp:read"
    Then only the read tools are offered

  @MCP-006
  Scenario Outline: Tools
    Then the tool "<tool>" is offered, as a <kind> tool
    Examples:
      | tool                  | kind  |
      | list_spaces           | read  |
      | search                | read  |
      | get_page              | read  |
      | get_item              | read  |
      | query_items           | read  |
      | count_items           | read  |
      | list_risks            | read  |
      | get_risk_matrix       | read  |
      | list_controls         | read  |
      | get_control           | read  |
      | list_frameworks       | read  |
      | search_requirements   | read  |
      | get_soa               | read  |
      | compliance_overview   | read  |
      | list_pending_approvals| read  |
      | get_annual_wheel      | read  |
      | list_recurrences      | read  |
      | list_test_cases       | read  |
      | get_test_case         | read  |
      | list_test_cycles      | read  |
      | get_test_cycle        | read  |
      | get_test_coverage     | read  |
      | create_item           | write |
      | update_item           | write |
      | transition_item       | write |
      | add_comment           | write |
      | link_items            | write |
      | create_page           | write |
      | update_page           | write |
      | assess_risk           | write |
      | decide_risk_acceptance| write |
      | create_control        | write |
      | update_control        | write |
      | link_control          | write |
      | set_applicability     | write |
      | decide_page_approval  | write |
      | create_recurrence     | write |
      | save_test_steps       | write |
      | add_to_test_cycle     | write |
      | record_test_result    | write |
      | add_test_defect       | write |

  @MCP-007
  Scenario: Pages needing approval
    When update_page changes a page that needs approval
    Then a draft is created instead of a published version

  @MCP-008
  Scenario: Resources
    Then the resources prowiki://spaces, prowiki://pages/{id} and prowiki://items/{key} are available

  @MCP-009
  Scenario: Same rules and audit as the REST API
    Then MCP tools call the same handlers as the web UI
    And every change is in the audit log with source "mcp"
```

## OAuth for MCP clients

```gherkin
Feature: Sign in MCP clients with OAuth 2.1

  @OAUTH-001
  Scenario: Discovery
    When a client calls /mcp without a token
    Then it gets 401 with WWW-Authenticate pointing at /.well-known/oauth-protected-resource/mcp
    And that document names ProWiki's /.well-known/oauth-authorization-server

  @OAUTH-002
  Scenario: Client identification
    Then a client identifies itself with a client ID metadata document (an HTTPS URL)
      or registers dynamically at /oauth/register
    And only public clients with PKCE S256 are accepted

  @OAUTH-003
  Scenario: Consent
    When I sign in from a client
    Then the consent page shows who published the app, or warns that a self-registered app is unverified
    And I choose to allow access

  @OAUTH-004
  Scenario: Tokens
    Then access tokens last one hour and only work on /mcp (resource indicator)
    And refresh tokens last 30 days and rotate on every use

  @OAUTH-005
  Scenario: Disconnect
    When I disconnect an app under API tokens > Connected apps, or the client calls /oauth/revoke
    Then its tokens stop working

  @OAUTH-006
  Scenario: Metadata documents from public addresses only
    Given PROWIKI_WEBHOOK_ALLOW_PRIVATE is false
    Then client metadata documents on private addresses are refused

  @OAUTH-007
  Scenario: Only allowed client apps
    Given the AI settings list the MCP client apps that may ask for access
    And the list starts with Claude, GitHub Copilot and VS Code, ChatGPT, Cursor and apps on the user's own computer
    When an app sends a client ID metadata document URL that is not on the list
    Then it is refused without fetching the document
    When an app registers dynamically with a redirect URI that is not on the list
    Then the registration is refused
    When an app asks for access with a redirect URI that is not on the list, even one registered earlier
    Then the consent page refuses it
    And apps that are already connected keep working until the user disconnects them

  @OAUTH-008
  Scenario: Superadmin changes the allowed client apps
    Given I am a superadmin
    When I add, change or remove an app under Settings > AI > MCP client apps
    Then a port of * matches any port and a path segment of * matches any one segment
    And hosts must match exactly, and plain http is only allowed for localhost

  @OAUTH-009
  Scenario: Microsoft Entra access tokens for Microsoft 365 Copilot
    Given a superadmin has turned on Entra access tokens with an Entra identity provider and the ProWiki API app id
    When Microsoft 365 Copilot calls /mcp with a delegated Entra token for the API app from that tenant
    And the user has signed in to ProWiki with that provider
    Then the call acts as that user, with write tools only when the token has MCP.Write
    And tokens from another tenant, for another app, without the scopes, app-only, expired or from a client app not on the allowed list are refused and logged
    And Entra tokens are refused everywhere except /mcp
```
