# panal and your agent harness

An agent is a model plus its **harness**: the instructions it reads (`AGENTS.md`, `CLAUDE.md`),
its tools and MCP servers, hooks, permissions, and the checks that tell it when it got something
wrong. Claude Code, codex, opencode, Gemini CLI, Cursor and the rest each bring their own harness.

panal isn't another harness, and it doesn't replace yours. It runs the harnesses you already use
**side by side**, each in its own place, and adds what a single agent CLI doesn't have: several
agents on one project at once, an isolated environment for each, a way for them to talk to each
other, and your review before anything is merged. Your agents' own configuration is left alone:
everything panal adds is passed per invocation.

| part of the harness | what panal adds | details |
|---|---|---|
| the agent | any CLI: a catalog of known agents, plus your own profiles | [configuration.md](configuration.md#agents-catalog-and-detection) |
| state and attention | hooks for Claude Code, codex, opencode, Gemini CLI and Cursor; terminal signals for the rest | [attention-and-activity.md](attention-and-activity.md) |
| instructions | standing instructions by topic, handed to the five agents above | [configuration.md](configuration.md#standing-instructions-for-the-agents) |
| tools | panal's MCP server (peers, messages, wait, status, past sessions) and a Chrome of its own per session | [mcp.md](mcp.md), [configuration.md](configuration.md#browser-for-agents) |
| environment | a git worktree per session, files copied and a setup command run in it, a port per session | [worktrees.md](worktrees.md) |
| several agents | messages between sessions, continuing a session's work with another agent | [messages.md](messages.md), [worktrees.md](worktrees.md#continue-with-another-agent) |
| review | the diff with notes on its lines sent to the agent, the pull request's checks and comments sent too; another agent reviewing each pull request, by hand or by itself, and its learnings kept as instructions | [worktrees.md](worktrees.md#notes-for-the-agent), [worktrees.md](worktrees.md#review-by-another-agent) |
| memory | past sessions kept and searchable, by you and by the agents | [configuration.md](configuration.md#past-sessions) |

## Instructions for every agent

Many repositories end up with instructions for more than one agent. Two places, for two kinds of
rules:

- **The repository's `AGENTS.md` (or `CLAUDE.md`)**: the rules your team shares (how to build,
  test and lint, conventions). Commit it; every agent that reads it gets the same text in every
  worktree, since a worktree is a checkout of the repository.
- **panal's standing instructions** (**Settings → Instructions**): your own rules, outside the
  repository ("never force-push", "use pnpm"). Each topic loads always or on demand, in every project or
  only some, and reaches Claude Code, codex, opencode, Gemini CLI and Cursor through each one's own
  integration. **Settings → Instructions** shows the exact text a session receives.

Keep both short and specific: a rule that came from a mistake an agent actually made is worth more
than a long list.

## One environment per agent

Two agents in one folder edit the same files, and two dev servers want the same port. A worktree
session gets its own checkout on its own branch, and a `.panal.yaml` at the root of the repository
prepares it:

```yaml
worktree:
  copy: [.env, .env.local]   # from the main folder
  setup: npm install         # runs in the new worktree before the agent starts
ports:
  base: 3000                 # each session gets its own port from here
  env: [PORT]                # set to that port, besides PANAL_PORT
```

`setup` runs only once you trusted it, in the session's terminal, inside the new worktree, so it
can also prepare per-worktree resources: see
[A database per worktree](worktrees.md#a-database-per-worktree) and
[Setting up new worktrees](worktrees.md#setting-up-new-worktrees). Each session also gets its own
Chrome (`PANAL_BROWSER_URL`), so an agent testing a web app never touches yours.

## Feedback for the agent

An agent works best when it hears about its mistakes. In panal:

- notes you leave on lines of its diff go to it as one message, with the file, line and code;
- a pull request's failing checks and review comments can be sent to it from **Changes**;
- another session (a second agent reviewing the work, for example) can message it directly;
- a reviewer agent can review its pull request ([by hand or on every push](worktrees.md#review-by-another-agent)),
  send it the changes to make, and propose learnings that, once kept, every new session of the
  project receives ([Learnings](worktrees.md#learnings)).

Checks that run on every change (tests, linters, type checks) belong in your agent's harness: its
hooks, or the instructions that tell it which commands to run. panal starts the agent with its own
hooks intact.

## What panal doesn't do

- It doesn't sandbox the agent: an agent runs as you, with your permissions, in its folder. Use
  your agent's own permission modes or sandbox (panal shows Claude Code's permission mode on the
  session).
- It doesn't choose models or route prompts: each agent CLI talks to its own provider.
- It never edits your agents' configuration files.
