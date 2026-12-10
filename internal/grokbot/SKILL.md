---
name: panal
description: >-
  Delegate coding work to the user's own agents (Claude Code, Codex,
  opencode…) running in panal on their Mac, and check on those sessions.
  Use when the user asks for work in one of their local projects, to start
  or check an agent, or what their agents are doing.
---
# panal

panal runs the user's coding agents on their Mac, with their own plans
(Claude Max, ChatGPT/Codex, opencode…). Run these commands with your
local tools **on the user's Mac**, not in your cloud computer.

## See what there is

- `panal project list --json`: the projects (`id`, `name`, `path`).
- `panal profiles --json`: the agents. Use those with `"installed": true`
  and `"enabled": true`; never `shell`.
- `panal ls --json`: the sessions: `id`, `projectId`, `profileId`,
  `state` (`running`, `waiting_input`, `idle`, `exited`), `attentionKind`
  and `attentionMessage` (why it needs the user), `activity`, `branch`.

## Start an agent with a task

```sh
panal spawn --worktree --json --prompt "<the task>" <project> <agent>
```

- Prefer `--worktree`: the agent gets its own branch and leaves the
  user's checkout alone.
- **The user approves every launch in panal.** The command waits (up to
  10 minutes) and says `waiting for the user to approve it in panal…`:
  tell the user to approve it. If they reject it or it expires, don't
  retry unless they ask. In a project the user set to approve Grok Bot,
  a `--worktree` launch starts at once (up to 3 of your sessions running
  there; past that it waits for the user again).
- Write the task as a full brief: the goal, where to look, constraints,
  how to check the result. Long tasks: `--prompt-file -` with the text on
  stdin.
- It prints the new session (`id`, `branch`, `worktreePath`).

## Follow it

- `panal wait <id> --timeout 30m`: until it ends its turn or needs the
  user; then `panal ls --json` for its state.
- `panal tail -n 60 <id>`: the end of its terminal (its answer, or what it
  asks).
- `panal diff --stat <id>`, `panal diff <id>`: its changes.
- When it waits for input (a permission or a question), tell the user:
  they answer it in panal. You can't type into sessions.

## What stays with the user

Closing sessions, messaging them, merging, pushing, pull requests,
removing worktrees and settings are the user's: panal refuses them from
you (`bot_forbidden`). Tell the user what to do instead.

When it is done, report what the agent did, its branch, the `diff
--stat`, and anything it is waiting for.
