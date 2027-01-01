# Roles

*[Español](es/roles.md)*

A **role** is an agent with a fixed task that panal sets to work by itself at one moment of a pull
request's life: the CI failed, the pull request was opened, the reviewer approved it, it was
merged. You write the roles of a project in its repository's `.panal.yaml`; panal watches the
project's pull requests (as the [automatic reviewer](worktrees.md#automatic-reviews) does)
and gives each role its task when its moment comes.

Roles work with the agents you already use (a profile: your Claude, Codex, opencode… plan, no API
key), push to the pull request's branch themselves, and go through the same [flow
gates](worktrees.md#blocking-merges-without-the-reviewers-approval) as everyone: nothing they push is merged before the
reviewer approves it.

## Writing them

```yaml
# .panal.yaml, at the repository's root
version: 1
roles:
  - name: ci-fixer
    on: ci-failed
    task: |
      Read the log of the check that failed (gh run view --log-failed), fix the cause, run the
      checks again and push to the pull request's branch.
  - name: changelog
    on: pr-opened
    agent: claude
    task: Add this pull request's entry to CHANGELOG.md (Unreleased) if it has none, and push.
    attempts: 1
```

- **`name`**: how you and panal call it (letters, digits, `-`; unique in the file).
- **`on`**: its moment, one of:
  - `ci-failed`: a check of the pull request's latest commit failed (panal's own `panal/review`
    does not count: a review asking for changes goes to the session or to the
    [fixer](worktrees.md#fixing-pull-requests-no-session-works-on));
  - `pr-opened`: the pull request is open (ready or draft) and the role has not run on it;
  - `review-approved`: panal's reviewer approved the latest commit;
  - `pr-merged`: the pull request was merged (the role works on the base branch's new commit, in a
    worktree of its own, and its changes go to a new branch and pull request).
- **`task`**: what it must do, in your words. panal adds what it knows: the pull request (number,
  title, link, branch, base), the failed checks' names for `ci-failed`, and how to finish (below).
- **`agent`** (optional): the profile that runs it. By default, the agent of the pull request's
  session; without one, the reviewer's agent.
- **`attempts`** (optional, default 2, at most 5): how many times the role may run on one pull
  request. The moment counts once per commit: the CI failing again on the same commit does not
  start it twice.

A `.panal.yaml` without `roles` has none; an invalid role (unknown `on`, no `task`, a repeated
`name`) is left out and shown as such in Settings, the others work.

## Trust

A repository can carry any role, and a role runs an agent that pushes: so panal runs a project's
roles only once you trusted them, like the worktree `setup` command. **Settings → Agents → Roles**
shows each project's roles and **Trust**; from the CLI `panal role trust <project>`. Any change to
the roles in `.panal.yaml` (a task, a new role) asks again; until then they wait, and Settings
shows them as *not trusted*.

## Where it works

When a role's moment comes on a pull request:

- **The pull request's session is live** (the agent that worked on it is open): the task reaches
  that session as a [message](messages.md), from panal, and the session does it. No second agent is
  started on the same branch: git keeps a branch in one work tree, and two agents would push over
  each other.
- **No live session works on it**: panal starts the role's agent in the pull request's worktree (or
  a new one on its branch), named after the role (`ci-fixer #42`). In the sidebar it hangs under
  the session whose pull request it is, with its own mark, like the reviewer. It is panal's
  session, not a bot's: it takes none of the places auto-approved bots have.
- `pr-merged` always starts its own session (the branch is gone).
- Only panal's own pull requests (a branch of one of its sessions or worktrees, or one its reviewer
  looked at), never one from a fork; one role at a time on a pull request (the next waits until the
  role's session is done). A task sent as a message needs messages on (Settings → Messages).

## Finishing, and the rule for next time

The task ends with:

```sh
panal role done --summary "<what it did>" [--learning "<a rule so this does not happen again>"]... [--topic git|code]
```

- The summary is kept in the role's history (Settings, and `panal role list <project>`) and, when
  the role ran as its own session, panal closes that session.
- A **learning** is a general rule for every agent of the project ("run `gofmt -l .` before every
  push"), the lesson of the failure rather than its fix. It goes to the project's
  [learnings](worktrees.md#learnings), as the reviewer's do: with approval by default (you accept,
  edit or reject it in Settings or with `panal learnings`), then every new session of the project
  receives it. `--topic` says what it is about (git: branches, commits, pushes; code: how the code
  is written and checked), shown next to it.

## Giving up

After its `attempts` on one pull request, a role stops there if its moment is still there and not
handled (the CI fails at a commit it did not fix, or its last try failed). A try fails when its
agent could not start, or ended without `panal role done` (its session exited or was closed, or the
session a message went to is gone, the pull request closed first, or 6 hours passed without a report;
its own push moving the head does not end it). A role that did its task is
not giving up because its moment stays (a `pr-opened` pull request is still open). Then panal tells
you, the pull request is listed in **Needs me** as one to fix (*ci-fixer
gave up*; its mark in the sidebar says so too) and Settings shows the runs with their summaries. It
starts again on that pull request only if you clear it (**Retry ci-fixer** in Needs me, or `panal
role retry <project> <number> <role>`).

## From the CLI

```sh
panal role list [--json] <project>          # the roles, whether trusted, and their recent runs
panal role trust <project>                  # trust the roles now in .panal.yaml
panal role retry <project> <number> <role>  # run again where it gave up
panal role done --summary TEXT [--learning TEXT]... [--topic git|code]   # a role's last step
```
