# Agent skills for ProWiki users

`prowiki/` is an [Agent Skill](https://agentskills.io) that teaches an AI assistant how to use
ProWiki through its MCP server: spaces, pages, items, workflows, the query language, risks,
controls, the annual wheel, test management and the CRM. It needs the MCP server connected
(see [docs/mcp.md](../docs/mcp.md)); the skill only explains how to use its tools well.

## GitHub Copilot

Copy the `prowiki` folder (with `SKILL.md` and `references/`) to one of:

| Where | Who gets it |
|---|---|
| `~/.copilot/skills/prowiki/` | You, in every project (VS Code, Copilot CLI) |
| `.github/skills/prowiki/` in a repository | Everyone working in that repository, including Copilot coding agent |

```sh
mkdir -p ~/.copilot/skills && cp -r skills/prowiki ~/.copilot/skills/
```

VS Code lists it under **Chat: Open Customizations** > **Skills**. Copilot loads it by itself when a
question is about ProWiki, and you can also call it with `/prowiki` in chat.

## Claude and other clients

The same folder works as a skill in Claude Code (`~/.claude/skills/prowiki/`), Codex
(`~/.agents/skills/prowiki/`) and other clients that support Agent Skills. In the Claude apps, zip
the `prowiki` folder and upload it as a custom skill.

## Microsoft 365 Copilot

Declarative agents do not load skill folders. Paste the body of `SKILL.md` (everything below the
front matter, about 7,500 characters, under the 8,000 limit) into the agent's instructions, and keep the MCP plugin from
[guide/m365-copilot.md](../docs/guide/m365-copilot.md).
