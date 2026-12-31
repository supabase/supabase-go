# AI Agent Skills

<!-- cSpell:ignore agentskills claude frontmatter -->

## Overview

This folder holds the repository's guidance for AI coding agents as task-scoped skills.

This document has primarily been designed for consumption by human readers, explaining the conventions and philosophies used by this repository in respect of agent instructions.

There is deliberately no repository-root `AGENTS.md` defined as discovery is the skill mechanism itself, based upon the principle of **progressive disclosure** as described at [agentskills.io](https://agentskills.io/).

A skill is a unit of context loading. Agents retain every skill's `name` and `description` at all times, only loading a skill's body when the task matches and following deeper links only when needed.
Skills are therefore defined by activation moment (the kind of work being done right now), never by subject taxonomy.
This means that a new skill is only added when a genuinely new activation moment appears in day-to-day work.

## Vendor-agnostic

Nothing in this repository's tree is named for, or shaped around, any single AI vendor.
The skill format we use is as defined by [the Agent Skills Specification](https://agentskills.io/specification).
The result is that this folder is located and scanned natively by the large majority of current coding agents, being the vendor-neutral location for skills definition.

Tools that do not read this folder natively or out-of-the-box can be adapted via local user-level configuration or with untracked local symlinks, never by committing vendor-branded files or folders to this repository. At the time of writing the notable holdout is [Claude Code](https://www.anthropic.com/product/claude-code), which looks only for its own branded filenames (e.g. `CLAUDE.md` and `.claude/skills/`).

### Workaround for Claude Code

Consider adding the following to your `~/.claude/CLAUDE.md` user-level, persistent context:

```markdown
## Agent Skills in Vendor-Neutral Repositories

Some repositories contain no Claude-branded files and no root `AGENTS.md` file.
When a repository has a `.agents/skills/` directory, read the YAML frontmatter (`name` and `description`) of every `.agents/skills/*/SKILL.md` markdown file at the start of the session, then read a skill's full body before undertaking any work its description matches, exactly as native skill discovery would behave.
```

or create a symlink:

```bash
mkdir .claude
ln -s ../.agents/skills .claude/skills
```

## Keep it DRY

Skills route and documents explain.

Canonical knowledge should live in a single place. Examples include:

| Document | For | Defining |
| -------- | --- | -------- |
| [`standard.md`](../../standard.md) | What | Our normative Go SDK standard, defining "what good looks like". |
| [`DEVELOPMENT.md`](../../DEVELOPMENT.md) | How | Building, testing conventions, naming policy and supply-chain pinning. |
| [`decisions.md`](../../decisions.md) | Why | The What+Why record of development decisions. |
| [`scripts/`](../../scripts/) | Executable Truth | What a check does is defined by running it, so it can never drift from its documentation. |

This means that:

- A skill's body must not restate what it can point to in other documents as canonical guidance.
- Skills define triggers that allow the agent to progress into the sources of canonical guidance.
- Skills should only contain what canonical guidance leaves out, meaning that skills should only repeat parts of canonical guidance document content (e.g. keywords) if that repetition helps with agent routing (i.e. skill frontmatter `description`).
- Skills are intended only to be read by AI agents. While humans need to be able to maintain skills, the sole purpose of skills (beyond routing to canonical guidance) is to contain mechanical mandates that must exist because AI agents need them spelled out.
- Canonical guidance that sits outside of this folder is intended to be read by both humans and AI agents, with priority given to readability for humans.
- When canonical guidance needs to change then the canonical source document must change, with skills changing only when the routing itself changes or an agent-specific mandate needs addition or refinement.

"Readability for humans" is a subjective concept, difficult to precisely pin down due to the fact that all humans differ in terms of their needs. However, many of us have encountered AI-authored content that is (at best) "chewy" to consume. Good content that humans enjoy reading often aligns with the principle of "less is more", including:

- avoiding "word salad"
- remaining succinct whilst simultaneously precise
- broken up appropriately, with fewer long sentences and monster paragraphs

## Writing and Changing Skills

Keep them obvious, clean and simple:

- The frontmatter `description` is the routing function in third person, stating what the skill covers and precisely when to use it, naming the files, identifiers and verbs a task would actually contain.
- Descriptions should partition cleanly - if two skills could plausibly claim the same task then something is wrong.
- Names are gerund ('ing) phrases in full words, matching this repository's naming policy.
- Bodies are short, a routing pointer table and the mandates for agents.

Ideally avoid AI-generated skills, prefer to only document the non-inferable (that is, the AI can read the source code, so don't regurgitate) and keep "progressive disclosure" in mind when writing or modifying skills.
