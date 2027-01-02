# Worktrees and changes

**English** · [Español](es/worktrees.md)

Each session can work in the project folder or in its own **git worktree** (a separate branch and
folder), so several agents can work on the same repo in parallel without stepping on each other.

Everything goes through the `git` CLI (with timeouts; never libgit2). Read-only queries use
`GIT_OPTIONAL_LOCKS=0`, so they never take `index.lock` while the agent is using git in the same
folder.

## Several agents in one project

Sessions in **the same folder** share everything git keeps per folder: the current branch, the
uncommitted changes and the index. What one agent edits or commits, the others see; if one switches
branch, stashes or commits, it takes the others' half-done work with it. The **±N** in the sidebar
and the Changes tab show that folder, so every session there shows the same files.

For agents working in parallel, give each one its own **worktree**. That is what panal does by
default (`git.default_mode: worktree`, since 0.7.0): a new agent starts on its own branch and
folder, and a plain **Shell** starts in the project folder. **Same folder** is still one click away
in the **+** menu.

- In a git repository, when an agent (not exited or suspended) is already working in the project
  folder, the **+** menu picks **New worktree** for the next agent and says which session is there;
  you can still pick **Same folder**. **⌘N** and splitting a pane (⌘D) do the same. The suggestion
  isn't remembered as the project's mode. A plain **Shell** neither counts nor gets the suggestion:
  a terminal next to an agent in its folder is fine.
- A session that does share the folder says so: the Changes tab shows *Shared folder* with the
  other agents, and so does the **±N** tooltip. **Move to a worktree** there continues it in a
  worktree of its own (see below).
- `panal spawn` without `--worktree` prints a note on stderr when the new session shares the
  folder (stdout is still just the id).

Each worktree's work comes back with **Merge into the base** or **Create pull request** (below).

### Continue with another agent

A running process can't change folders, so a session is never "moved": its work is **continued** by
a new session. **⇢** on a session's row (or **Move to a worktree** in a shared folder's Changes tab)
opens *Continue with another agent*:

- **Continue in:** a new session, or **an existing session** of the project that takes the work
  over (preselected when another agent works in the same folder): it gets the summary as a message
  from you (see [messages.md](messages.md)), and nothing new starts.
- **Agent** (new session): any installed one, the same included.
- **Where** (new session): the same folder or worktree, or **a new worktree** on a new branch from the session's
  current commit (its commits come along; uncommitted changes stay where they are). In a shared
  folder the new worktree is preselected.
- **Summary:** drafted from the session (the prompts you typed, for Claude Code; its folder and
  branch, uncommitted files and commits; the end of its terminal), with secrets removed. Edit it
  before continuing.

The new session gets the summary as its first prompt (Claude Code, codex) or, for other agents, a
line typed at its prompt pointing to it as a file (`~/.panal/handoffs/<sessionId>.md`). It keeps
the old session's name. The old session closes, so two agents don't edit the same files, unless you
tick *Keep this session open*. Once closed, it folds under the session that continues it in the
sidebar (**⇠ name** on that row shows it), and a session stopped by panal reads *stopped*, not a
red exit code. From the CLI:
`panal handoff [--worktree] [--keep] [--note FILE|-] <sessionId> <profile>`,
`panal handoff --into <sessionId> <sessionId>` (an existing session), `--print` shows the summary.

## Session modes

- **Same folder** (`same`, the default): the agent works in the project folder.
- **New worktree** (`worktree`): `git worktree add -b <branch> <folder> <base>`.
  - **Branch**: `agent/<profile>-<first 4 characters of the session id>` by default. The name is
    sanitized (spaces and invalid characters → `-`, no `..`, no `.lock`…) and, if it already exists,
    gets `-2`, `-3`… appended.
  - **Base**: the project's current branch by default (or `main`/`master` if `HEAD` is detached).
    It can be any branch or commit.
  - **Folder**: `<worktrees>/<project>-<projectId>/<sessionId>/`, where `<worktrees>` is
    `~/.panal/worktrees` (or `git.worktree_dir`) and `<project>` is the project name, lowercased
    and sanitized. Worktrees are **never** created inside the project.
  - It's allowed even if the main folder has changes: the worktree starts from the base's commit.
  - If the project is a subfolder of the repo, the session starts in that same subfolder of the
    worktree.
  - Clear errors if the project isn't a git repo (in the app the option is disabled, with the
    reason), if the repo has no commits yet or if the base doesn't exist.
- **Reopening a worktree** (`--in-worktree <id>` in the CLI, *open a shell here* in the app): a new
  session in an existing panal worktree.

A worktree's id is the id of the session that created it.

Hook integrations work the same way in a worktree: Claude Code gets `--settings` with an absolute
path and nothing is written to the worktree or the project. Claude Code may ask you to trust the new
folder the first time.

## Setting up new worktrees

A new worktree only has what git tracks, so an agent's first run often fails: no `.env`, no
`node_modules`. A **`.panal.yaml`** at the root of the repository (commit it to share it) says
what every new worktree gets:

```yaml
worktree:
  copy: [.env, .env.local, config/local.json]   # from the main folder; simple globs allowed
  setup: npm install                             # runs in the new worktree before the agent
  teardown: sh scripts/drop-worktree-db.sh       # runs in a worktree right before panal removes it
```

- **`copy`**: files or folders, relative to the repository root, copied from the main folder right
  after `git worktree add`, keeping their paths. Nothing is overwritten (a file git already put
  there stays), missing entries are skipped, and nothing may point outside the repository
  (absolute paths, `..`, `.git` and symlinks that leave it are refused). On macOS files are
  cloned (APFS), so even a large folder costs almost nothing.
- **`setup`**: a shell command run in the session's terminal, in your login shell, before the
  agent starts; you see its output there. If it fails, the terminal says so and waits: **Enter**
  starts the agent anyway, **Ctrl-C** ends the session.
- **Trust**: a repository can carry any command, so panal runs a `setup` only once you trusted
  it. The first time (and whenever the command changes) the app shows it and asks: **Trust and
  create**, **Create without setup** or cancel. From the CLI: `panal spawn --worktree
  --trust-setup` or `--no-setup` (without either, the spawn fails with `setup_untrusted` and the
  command). What you trusted is kept per repository in `~/.panal/trust.json` (only a hash of
  the command).
- **Only new worktrees**: resuming a session or reopening a worktree runs nothing again.
- **`teardown`**: setup's counterpart, a shell command run in the worktree (the same folder setup
  ran in) right before panal removes it: **Remove worktree**, **Remove merged** and
  `panal worktree rm`. It drops what setup made outside the folder (a database, containers). It
  runs without a terminal, in your login shell, for at most a minute, once nothing keeps the
  worktree from being removed (a removal refused because work would be lost runs nothing). If it
  fails, the worktree is removed anyway and you're told how it failed (exit code and the end of
  its output). It gets `PANAL_WORKTREE_ID`, `PANAL_WORKTREE` (the folder) and `PANAL_BRANCH`.
  Make it safe to run twice (`dropdb --if-exists`): it also runs for worktrees whose setup never
  ran. It's trusted like `setup`, per exact command: the remove confirmation shows it with a
  checkbox (**Trust and run first**, unticked until you trusted it); from the CLI,
  `--trust-teardown` or `--no-teardown` (without either, an untrusted one fails with
  `teardown_untrusted`; `--dry-run` shows it). When `.panal.yaml` can't be read, removing needs
  `--no-teardown` (the app picks it and says so). Worktrees panal removes on its own (a session
  that failed to start, reviewers, roles) skip it, as they skip `setup`.
- **`node_modules`**: let `setup` install it (`npm install`, `pnpm i`…) rather than copying it:
  branches can have different dependencies, and a shared folder would mix them.
- **Without the file**: when a repository has no `.panal.yaml` and git ignores `.env*` files at
  its root, the app offers to copy them into the new worktree, once or by writing a first
  `.panal.yaml` with them (`panal spawn` prints a note instead).

## Ports per session

Two agents that start a dev server both want port 3000. Every session gets **`PANAL_PORT`**, a
port of its own: the lowest one from 3000 that no other session of the project holds and nothing
listens on. A session keeps its ports when it is resumed.

When the repository's `.panal.yaml` asks for ports, each one it names is a port of its own, set
in `NAME_PORT` (or the variables you list), and the sidebar and title bar show them (`:3001 +1`;
click to copy `localhost:3001`, hover for all of them):

```yaml
ports:
  web: 3000                                   # WEB_PORT=3000, 3001, … one per session
  api: {base: 4000, env: [API_PORT, VITE_API_PORT]}
```

- Each name takes the lowest port from its base that no other session of the project holds (under
  any name) and nothing listens on. `PANAL_PORT` is the first one.
- Names: lowercase letters, digits, `-` and `_`, starting with a letter (`dev-db` → `DEV_DB_PORT`);
  up to 10 ports.
- The short form is one port without a name, set in `PORT` by default:

  ```yaml
  ports:
    base: 3000            # first port tried
    env: [PORT]           # variables set to the port (default PORT)
  ```

Next.js, Express, Rails, Flask and most servers read `PORT`. **Vite doesn't**: start it with
`vite --port $WEB_PORT` (in your `dev` script), or read `process.env.VITE_PORT` in `vite.config`
and list it (`web: {base: 5173, env: [PORT, VITE_PORT]}`). Without `ports`, only `PANAL_PORT` is
set, so nothing changes for servers that expect their usual port.

## A database per worktree

A port keeps two dev servers apart, but both still talk to the same local database: one agent's
migration or test data lands under the other. panal doesn't manage databases; `setup` can give
each worktree its own. It runs in the new worktree (each one's folder has its own name, its id),
after the files in `copy` are there. For PostgreSQL, a small script in the repository:

```sh
#!/bin/sh
# scripts/worktree-db.sh: a database of its own for this worktree
set -e
db="myapp_$(basename "$PWD")"
createdb "$db" 2>/dev/null || true            # already there: keep it
grep -v '^DATABASE_URL=' .env.local > .env.local.new 2>/dev/null || true
echo "DATABASE_URL=postgres://localhost/$db" >> .env.local.new
mv .env.local.new .env.local
npm run db:migrate                            # your migrations (and seed)
```

```yaml
worktree:
  copy: [.env.local]
  setup: npm install && sh scripts/worktree-db.sh
```

- Name the database after the worktree's folder, not after `PANAL_PORT`: a port is given again
  to a later session once the first one ends, a folder isn't.
- **SQLite** needs nothing of this when its path is relative to the repository: each worktree has
  its own file. With **Docker Compose**, `COMPOSE_PROJECT_NAME=myapp_$(basename "$PWD")` gives
  each worktree its own containers and volumes.
- **Drop it when the worktree goes**, with `teardown` (it runs in the same folder, so the name
  matches):

  ```yaml
  worktree:
    copy: [.env.local]
    setup: npm install && sh scripts/worktree-db.sh
    teardown: dropdb --if-exists "myapp_$(basename "$PWD")"
  ```

  With Docker Compose: `teardown: COMPOSE_PROJECT_NAME=myapp_$(basename "$PWD") docker compose down -v`.
  Databases of worktrees removed before you added it stay: `psql -l` lists them.

## Lifecycle

- **Killing a session never deletes its worktree.** The registry (`worktrees.json`) survives daemon
  restarts.
- Worktree states (`panal worktrees <project>`):
  - `live`: a live session is using it;
  - `exited`: only used by sessions that have exited but are still in the list, or that are
    `suspended` after a daemon restart (resuming one reopens it in this worktree);
  - `orphan`: no session in the daemon uses it (you removed or discarded them, or they had
    already exited before the daemon restarted).
- When listing a project's worktrees, the daemon forgets the ones that no longer exist on disk (and
  runs `git worktree prune`) and **adopts** worktrees git knows about inside that project's
  worktrees folder that the registry doesn't have (for example, if `worktrees.json` was lost).

## Changes (diff)

- **Worktree**: `git diff <merge-base with the base>` (committed and uncommitted changes, in a
  single list) plus untracked, non-ignored files, and the commits ahead (`git log <base>..HEAD`, at
  most 200). If the base branch disappears, the base commit saved when the worktree was created is
  used.
- **The base is kept current**: when the local base branch is behind its upstream (`origin/main`:
  pull requests merged on the host and never pulled) and the branch already has those commits, it
  is compared with the upstream instead, so they don't count as the branch's changes. The daemon
  fetches that upstream branch in the background (`git fetch <remote> <base>`, at most every 5
  minutes per repository, never prompting for credentials: offline or without a credential it just
  doesn't). A branch whose pull request was **squash- or rebase-merged** (its files are already the
  same in the base) shows no commits or changes, only what's left uncommitted.
- **Same folder**: `git diff HEAD` plus untracked files (against the empty tree if the repo has no
  commits).
- Per file: path, previous path (renames), status `A`/`M`/`D`/`R`/`C`/`T`/`U`, `+`/`−` lines, whether
  it's binary (no content) and its patch.
- Limits: **2 MB** of patch in total (remaining files are listed without content and the diff is
  marked `truncated`); untracked files over 1 MB, or beyond the first 300, don't include content
  either.
- Each session's **summary** (`git`: `files`, `uncommitted`, `ahead`) is recomputed lazily (on going
  idle, waiting or exited, and when the diff is requested), at most once every 3 s per session and
  never on every chunk of output. Changes are published with the `session.git` event.

## Actions

- **Merge into the base** (`panal worktree merge <id>`): `git merge --no-ff` of the branch in the
  repo's **main folder**. Only if:
  - the main folder is on the base branch;
  - it has no changes to tracked files (untracked files don't block it; there's no automatic
    stash);
  - the base isn't behind its upstream (pull it first: a merge into a stale base makes a merge
    commit the remote never gets);
  - the branch has commits the base doesn't have.

  On conflicts it runs `git merge --abort` and reports which files clashed. Uncommitted changes in
  the worktree aren't part of the merge (you're told how many were left out). In the app, a
  successful merge then offers to remove the worktree and its branch (the usual remove
  confirmation, with *delete the branch* already ticked). So does a pull request of the branch
  merged on the host, from the app or elsewhere (once per worktree and branch while the app
  runs).
- **Create pull request** (`panal worktree pr [--no-open] <id>`): `git push -u <remote> <branch>`
  and then opens the host's page to create the pull request into the base. It doesn't use `gh` and
  never force-pushes or pushes the base.
  - Remote: the one git would push to: `branch.<branch>.pushRemote`, else `remote.pushDefault`,
    else the branch's upstream remote, else `origin`, else the only remote. It refuses if there is
    none (or several and none of these applies).
  - Refuses if the branch has no commits the base doesn't have.
  - The push is non-interactive (`GIT_TERMINAL_PROMPT=0`, ssh in `BatchMode`): if credentials
    would be asked for, it fails with git's message instead of waiting. Credential helpers and
    `ssh-agent` keep working. Unreachable or stalled servers are given up on (ssh connect and
    keep-alive timeouts, a minimum http speed) and the whole push is limited to two minutes.
  - The page: GitHub (`https://github.com/<owner>/<repo>/compare/<base>...<branch>?expand=1`) and
    GitLab (gitlab.com and hosts whose name contains `gitlab`: *new merge request*), from http(s),
    ssh or `git@host:path` remote URLs (`ssh.github.com` and ssh aliases like `github.com-work`
    count as GitHub). Other hosts: the branch is pushed and you open the pull
    request there yourself.
  - Uncommitted changes in the worktree are not pushed (you're told how many).
- **Remove worktree** (`panal worktree rm <id>`):
  - refuses if a live session is using it;
  - without *force* it also refuses if uncommitted changes would be lost or, when also deleting the
    branch (`--delete-branch`), commits not merged into the base; the error lists what would be
    lost;
  - `--dry-run` only runs the check;
  - after removing: `git worktree prune` and, if requested, `git branch -D` (safe: unmerged commits
    were already checked against the base, unless *force* is used);
  - commits whose changes the base already has (a pull request squash- or rebase-merged on the
    host) don't count as unmerged: deleting a merged branch needs no *force*. The base's upstream
    (`origin/main`) counts too, so a local base not pulled since the merge doesn't matter.
- **Remove merged** (`panal worktree rm --merged [--dry-run] <project>`): removes, with their
  branches, every orphaned worktree whose branch is already merged into its base (by a merge, a
  squash or a rebase) and that has nothing uncommitted. It never forces: a worktree with
  uncommitted changes, or with a commit made since, is kept and listed with the reason.
- **Open in editor** (`git.editor`; `code` by default if it's on the `PATH`, otherwise Finder) and
  **Open in Finder** (`panal worktree open [--finder] <id>`).
- **Copy branch** (app only, to the clipboard).

## Notes for the agent

In a live agent session's **Changes**, click a line number of the diff to leave a note on that line
for the session's agent (shift-click another line of the same file for a range; both views work,
and removed lines are named as lines of the old version). The notes gather above the file list,
marked in the diff; **Send to &lt;session&gt;** sends them all as one message from you, with each line's
place (`file:line`) and code quoted, and the agent reads it like any other
[message](messages.md). Notes not sent yet stay while the app runs, per session; quitting the app
drops them. Shells and exited sessions don't take notes.

## Pull requests on GitHub and GitLab

The **Changes** tab shows the pull request of the branch, for worktree sessions and for sessions in
the main folder (the branch it is on; nothing on the base branch). It goes through the host's own
CLI with your login: [`gh`](https://cli.github.com) for GitHub and
[`glab`](https://gitlab.com/gitlab-org/cli) for GitLab (gitlab.com and hosts whose name contains
`gitlab`). panal stores no tokens. Without the CLI, or logged out, Changes says how to set it up
(`brew install gh`, `gh auth login`) and keeps the push-and-open-the-page flow above.

**A session that works on several branches.** An agent may switch branches inside its worktree
(`git switch -c fix/…`) and open a pull request for each. Changes follows the branch the worktree is
on now (the header says which one it started on), and *Merge into the base* and *Create pull
request* act on it. The worktree remembers every branch it was on (or pushed from), and when there
is more than one pull request, Changes lists them all, *Pull requests of this session*, with their
state and checks: click one to see it below (comments, merge on the host). A new pull request is
only offered for the branch the worktree is on.

- **State**: number, open / draft / merged / closed, checks (passing, failing with their names,
  running; GitLab: the pipeline) and the review decision. The title links to the host.
- **Comments**: conversation comments, reviews with text (approved, changes requested) and line
  comments with `file:line`, which select that file in the diff.
- **Send to the agent** (live agent sessions): *Ask &lt;session&gt; to fix them* next to failing checks
  sends a message naming them and how to look at them (`gh pr checks`, `glab ci status`); in the
  comments, *Send to &lt;session&gt;* on one comment or *Send all to &lt;session&gt;* sends them with their
  author, `file:line` and link, asking the agent to address them and push.
- **Merge on the host**: with the methods the repository allows (squash, merge commit, rebase) and
  *delete the branch on the host afterwards*. Warnings for drafts, conflicts, failing or running
  checks and merges the host may refuse; the host has the last word. Local folders and branches are
  never touched (`gh pr merge` runs without `--delete-branch`, which would check out the base in
  your folder). The merge is refused if the folder moved to another branch since the pull request
  was shown, or if it is a fork's branch of the same name (forks' pull requests are never shown as
  yours). When the host only queues it (a merge queue, GitLab's auto-merge once the pipeline
  passes), Changes says so and the branch is kept until it really merges.
- **Create pull request**: pushes the branch (never forced) and opens it into the base (the
  worktree's base, or the remote's default branch for the main folder) with an editable title and
  description suggested from the commits, optionally as a draft.
- **Add the agent sessions** (on by default, with a preview): appends an *Agent sessions* section
  to the description with the agents that worked in that folder (shells left out), their model
  and, for Claude Code, the prompts you typed in each session (read from its transcript; tool
  output, subagents and slash commands left out). Prompts go in code blocks, so links and
  @mentions in them don't render or notify anyone. What looks like a secret (API keys, tokens,
  private keys, `password=…`) is replaced with `[redacted]` — a best-effort filter: check the
  preview before creating. Untick it to leave the section out.

Everything reloads when Changes opens, with ⟳ and when the branch moves (commits, pushes); there is
no polling. The CLIs are found through the login shell's `PATH`, like the agents. The repository
is the one the branch is pushed to: in a fork setup where that is your fork, pull requests are
looked up (and opened) there. Comments are read in pages of 100, all of them.

### Review by another agent

*Review…* next to an open pull request has another agent review it, with the agents you already
use (a profile: your Claude, Codex, opencode… plan, no API key). Pick the agent (by default the
same one as the session) and panal opens a **reviewer** session in a new worktree at the pull
request's latest commit, with a first task it writes: look at the changes (`git diff
<merge-base>...HEAD`), run the checks if it wants, and report. In the sidebar it hangs under the
session whose pull request it reviews, with a magnifier in place of the dot (the agent making the
changes a review asked for, a wrench), and takes no ⌘1–9 place. The reviewer never commits, pushes
or comments itself; it ends with:

```sh
panal review submit --verdict approve|changes --summary "<what it checked and found>"   [--finding "<a change that must be made>"]... [--learning "<a rule for this project>"]...
```

panal then posts the verdict as a comment on the pull request (*✅ panal review (round N):
approved* or *✋ … changes requested*, with the findings), sends the findings to the session that
worked on the branch as a message (when messages are on; it fixes them and pushes), closes the
reviewer and removes its worktree. Changes shows the latest verdict next to the state; once new
commits arrive it is marked *older commit*. A new review of the same pull request is the next
round, and the reviewer is told what earlier rounds asked for. One review at a time per pull
request; a reviewer that ends without a verdict marks the review failed.

"Approved" is panal's own mark: GitHub does not let an account approve its own pull request, and
the sessions open them with your account. Only a session panal started as the reviewer of a
review in progress can submit its verdict. From the terminal: `panal review start [--agent P]
<sessionId>` and `panal review list [project]`.

### Pull requests of the project

The PR button in a project's header in the sidebar (with the number of open ones) opens the
project's **pull requests**: every open one of its repository, whoever opened it (its agents, you,
other people), then those merged or closed lately. Each shows its checks, the host's review, the
reviewer's latest verdict, who opened it, its branch and, when a panal session works on that
branch, a link to the session. **Review…** has one of your agents review any of them that is not
from a fork: for one no session works on, the verdict is only posted as a comment. At the top, the
project's reviewer: what it is doing (on request, automatic, reviewing #N), its agent and rounds,
switches for automatic reviews and merge when approved for this project (↺ goes back to the general
settings), and the learnings waiting for you. The list is asked of the host at most once a minute
(↻ asks again); every 2 minutes, while the project has agent sessions open, an automatic reviewer
or an open pull request of panal's (a session's or worktree's branch, or one panal reviewed), panal
asks again and tells the app when the count or what one shows (its commit, checks, conflicts, the
host's review) changes: the count in the sidebar, the
[Needs me](attention-and-activity.md#needs-me) view and each session's stage stay current. Over
the socket, `forge.project`, and `forge.needs` for panal's pull requests of every project.

A project folder that is not a git repository itself but holds some in its direct subfolders (say
`ios/`, `android/` and `api/`, each with its own remote; hidden folders and `node_modules` aside)
shows the pull requests of all of them together, newest first, each labelled with its folder, and
the sidebar counts them all. A subfolder whose pull requests cannot be listed (no remote, a host
other than GitHub or GitLab, `gh` failing) says so above the list; the others are still shown. The
reviewer works in a worktree of the project's own repository, so these pull requests have no
**Review…**, and automatic reviews and merge when approved never act on them.

### Automatic reviews

In **Settings → Agents → Pull request reviewer**, the **General** row is what every project follows,
and each project can change any column of its own (*General (…)* in a column follows the general
value; ↺ takes the project back to all of them). From the CLI: `panal review defaults --auto on
--agent claude …` sets the general ones, `panal project set <project> --review auto|off|default`
(and `--review-agent`, `--review-rounds`, `--review-merge`, `--learnings`, each with `default`) a
project's own. In `settings.yaml` they are the `review:` block (see
[configuration.md](configuration.md#settingsyaml)).

With automatic reviews on, they happen by themselves. About once a minute panal looks at the pull request of each
agent session of the project (shells and reviewers left out). An open pull request (not a draft)
whose latest commit has no review yet gets one, with the project's reviewer agent (or the
session's own), once its session is not in the middle of a turn. After the agent pushes the
changes asked for, the new commit gets the next round, up to the rounds (3 by default);
then panal tells you instead. A review that fails to start or ends without a verdict is not
retried for the same commit.

**Merge when approved** (`--review-merge on`): once the reviewer approved the pull request's latest
commit and its checks pass, panal merges it on the host with the first method the repository
allows, and deletes the branch there. The merge names the approved commit
(`gh pr merge --match-head-commit`, `glab mr merge --sha`), so the host refuses it if anything was
pushed since. With checks failing, conflicts or rules that block it, panal does not merge and
tells you. You get a notification when a review ends, when the rounds are used up and when a pull
request is merged (from the app, or from the daemon while the app is closed).

### Fixing pull requests no session works on

The changes a reviewer asks for go to the session that worked on the pull request. When there is
none any more (it ended, or someone opened the pull request outside panal), **Fix** in the
reviewer's settings says what happens: **Off** (the comment on the pull request is all), **Ask**
(a **Fix…** button next to it in the project's [pull requests](#pull-requests-of-the-project)) or
**Automatic** (at once). A new agent session, **fix #N** in the sidebar, then makes the changes on
the pull request's own branch: in the worktree its session left, or in a new one at the pull
request's latest commit (a local branch of that name is moved forward to it, never back). It
commits and pushes with `git push`, never forcing, and from then on it is the pull request's
session: the next round's changes go to it, and automatic reviews and merges follow it. **Fixed
by** picks the agent (by default the one that worked on the pull request). Pull requests from forks
are not fixed (their branch is not in the repository). From the CLI: `panal review fix <project>
<number> [--agent P]`, `panal review defaults --fix off|ask|auto --fix-agent P|author`, `panal
project set <project> --review-fix … --review-fix-agent …`.

### Blocking merges without the reviewer's approval

**Block merge** in the reviewer's settings (general, or per project; `panal review defaults
--block on`, `panal project set <project> --review-block on|off|default`) makes the verdict a gate:

- Each review sets the **`panal/review`** status on the commit it looked at: pending while it
  runs, success when the reviewer approves, failure when it asks for changes. It shows with the
  pull request's checks. To have the host refuse the merge too, from its web page or anywhere
  else: on GitHub, make `panal/review` a required check in the branch protection of the base
  branch (*Settings → Branches*, or **Require on GitHub** in the reviewer's settings / `panal review
  require <project>`, which adds it to the default branch's protection, keeping its other checks;
  the branch must be protected already and your login needs admin access); on GitLab, where it is
  an external job of the commit's pipeline,
  turn on *Settings → Merge requests → Pipelines must succeed* (it then blocks on every job of the
  pipeline, not only this one).
- panal itself does not merge a pull request the reviewer has not approved at its latest commit
  (no review yet, changes asked for, still reviewing, or commits pushed since the approval): the
  **Merge** button says why and offers **Merge anyway**. A merge it allows is pinned to the
  approved commit, so the host refuses it if something was pushed in between.

The status uses `gh`/`glab`'s own login; it needs write access to the repository.

A project reviewed automatically without **Block merge** has a gap: a pull request can be merged
(in panal, on the host's page, by an agent with `gh`) before the reviewer is done, and what it
finds arrives too late. The reviewer's settings list those projects with a **Block merges in …**
button. Meanwhile a pull request the reviewer is at, or will be (no review at its commit yet, its
session live, rounds left), shows `⧗ review` in the sidebar and is not in **Needs me**'s ready ones.

### Learnings

A reviewer can also propose **learnings**: general rules for every agent of the project ("run
`go test ./...` before pushing"), not about one pull request (`panal review submit --learning`).
Per project (**Settings → Agents → Pull request reviewer**, column *Learnings*, or `panal project
set <project> --learnings approve|auto|off`):

- **With approval** (the default): they wait in Settings below the table, where you accept them
  (as they are, or edited), reject them or later remove them; also `panal learnings` (the pending
  ones), `panal learnings accept [--text T] <id>`, `reject <id>`, `rm <id>`.
- **Automatic**: they are kept at once; you can still edit or remove them.
- **Off**: the reviewer is not asked for any.

The accepted ones make up the project's instructions topic *Learnings from reviews* (loaded
always, only for that project), so every **new** session of the project receives them like your
own [standing instructions](configuration.md#standing-instructions-for-the-agents); sessions
already running are not interrupted. You can turn the topic off in Settings → Instructions like any
other. A lesson proposed again (even one you rejected) is not asked for again, and the topic keeps
the newest that fit in 6 KB (the rest stay listed, marked as left out).

## In the app

- A project's **+** menu: after picking the agent, choose same folder or new worktree (an editable,
  pre-filled branch and a base selector defaulting to the current branch). The last choice is
  remembered per project (for agents; shells always start in the folder), and ⌘N uses it; if
  there's none, `git.default_mode` is used (`worktree` by default). Choices made before 0.7.0 are
  not remembered any more.
- Session row: a chip with the branch (without the `agent/` prefix): blue for the session's own
  worktree, grey for the project folder's current branch (shared with the other sessions there);
  then `±N` changed files. The same on the overview cards, with `↑N` commits ahead.
- **Terminal** and **Changes (N)** tabs on sessions with git: a file list on the left (status,
  `+`/`−`), commits ahead, the diff on the right with diff2html (side by side or unified), ⟳ to
  reload, a truncated-diff notice and the action bar (open in editor, open in Finder, copy branch,
  merge into &lt;base&gt;, create pull request (a confirmation with the remote, branch and base),
  and remove worktree with a confirmation that shows what would be lost, a
  checkbox to also delete the branch and another to force).
- Under each project, **orphaned worktrees** (if any): view changes, open a shell here (a new
  `shell` session in that worktree) and remove. Those already merged and clean come first, marked
  **merged · can be removed**, and the title offers **Remove merged (N)**, which asks once and
  removes them with their branches.
