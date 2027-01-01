# CLI reference

**English** · [Español](es/cli.md)

```sh
go build -o panal ./cmd/panal
panal help            # also -h / --help
panal version         # also --version: "panal 0.1.0 (abc1234)"; "dev" for local builds
```

A single binary acts as the CLI, the daemon (`panal daemon`) and the callback for agent hooks
(`panal notify`). The app's executable (`panal.app/Contents/MacOS/panal`) also implements
`daemon`, `notify` and `version`, so the app doesn't depend on the CLI. Release builds also ship the
CLI inside the app at `panal.app/Contents/Helpers/panal` (Homebrew links it onto the `PATH`).

General rules:

- Any command that talks to the daemon **starts it if it isn't running** (detached, with its output
  in `daemon.log`), except `stop`, `notify` and commands run inside a session that only have
  `$PANAL_SOCK` (see [Which daemon a command uses](#which-daemon-a-command-uses)).
- Flags can go before or after the arguments (`panal diff abc123 --stat`) and accept one or two
  dashes (`-force` / `--force`).
- Wherever a project is expected you can use its id or its name.
- Project and session ids are 8 hex characters. A worktree's id is the id of the session that
  created it.
- On failure, the command prints `panal: <error>` and exits with 1.
- CLI output and daemon error messages are in English, regardless of `ui.language` (see
  [configuration.md](configuration.md#language)).

## Daemon

### `panal daemon [--detach] [--idle D]`

Runs the daemon in the foreground (logging to stderr) until it gets SIGTERM/SIGINT or a shutdown
request.

| flag | |
|---|---|
| `--detach` | starts it in the background (logging to `daemon.log`) and returns once the socket responds; if it's already running, says so and exits with 0 |
| `--idle D` | idle timeout for the heuristic (a Go duration: `3s`, `1500ms`…); 3 s by default. A profile can override it with `idle_seconds` |

### `panal stop [--force]`

Asks the daemon to shut down and waits (up to 10 s) for the socket to disappear; prints
`daemon stopped`. It never starts a daemon.

- Without `--force` it **refuses** (exits with 1) if there are sessions that haven't finished: the
  error lists them (`<id> (<profile>)`) and suggests `--force`. `exited` sessions don't count.
- `--force` kills the live sessions and shuts the daemon down. They are not lost: the next daemon
  restores them as `suspended` (see [`resume`](#panal-resume-sessionid--all)). `suspended`
  sessions don't count as live either.

The check is done by the daemon itself, so it also protects against scripts and older clients. Every
request (accepted or refused) is logged in `daemon.log` along with the process that made it (see
[architecture.md](architecture.md#security-and-shutdown)).

## Projects

| command | |
|---|---|
| `panal project add <dir> [--name N]` | registers a folder (relative paths are resolved from your current directory). Prints `<id>  <name>  <path>`. The name defaults to the folder name. If the folder is already registered, returns the existing project |
| `panal project clone <owner/repo\|url> [dir] [--name N]` | clones a repository into `<dir>/<repository name>` (`dir` defaults to the current directory) and registers it. `owner/repo` is a GitHub repository; any git URL works (https, ssh, `git@host:path`). git never prompts: it uses your saved credentials or ssh keys, and fails instead of asking. The destination must not exist or must be empty. Prints `<id>  <name>  <path>` |
| `panal project new <name> [dir] [--github [--public]]` | makes `<dir>/<name>` (`dir` defaults to the current directory) a new git repository on `main` with a README and a first commit, and registers it. `--github` also creates the repository on GitHub with `gh` (private unless `--public`), adds it as `origin` and pushes; if that fails, the local project stays and the error says why. Prints `<id>  <name>  <path>` |
| `panal project list [--json]` (or `ls`) | `ID NAME PATH ADDED` table (`--json`: the projects as JSON) |
| `panal project rm <id>` (or `remove`) | removes the project from the list (doesn't delete any files) |
| `panal project set <id\|name> [--name N] [--color C\|auto] [--icon E\|none] [--messages auto\|manual\|default] [--auto-approve-bots on\|off] [--review auto\|off\|default] [--review-agent P\|session\|default] [--review-model M\|agent\|default] [--review-rounds N\|default] [--review-merge on\|off\|default] [--learnings approve\|auto\|off\|default] [--review-fix off\|ask\|auto\|default] [--review-fix-agent P\|author\|default] [--review-block on\|off\|default]` | renames the project or changes its sidebar badge. Colors: `blue`, `teal`, `green`, `amber`, `orange`, `red`, `pink`, `purple`; `auto` picks one from the project id. `--icon` puts an emoji in place of the initials; `none` brings the initials back. `--messages auto\|manual\|default` sets how messages between its sessions travel (see [messages.md](messages.md#automatic-or-manual-per-project)). `--auto-approve-bots on` lets Grok Bot start agents in new worktrees of the project without asking (see [configuration.md](configuration.md#grok-bot)). `--review auto` has another agent (`--review-agent`, default the session's own; `--review-model`, default the agent's own) review each open pull request of its sessions and again after each push, up to `--review-rounds` (default 3); `--review-merge on` merges one the reviewer approved once its checks pass; `--review-fix` says what happens to the changes asked for on a pull request no session works on (see [worktrees.md](worktrees.md#fixing-pull-requests-no-session-works-on)); `--review-block on` merges only what the reviewer approved and sets its `panal/review` commit status (see [worktrees.md](worktrees.md#blocking-merges-without-the-reviewers-approval)); `default` puts a reviewer setting back to the general one (see [worktrees.md](worktrees.md#automatic-reviews)). Open windows update at once. Prints `<id>  <name>  <color>  <icon>  messages <mode>  bots ask\|auto-approve  review …` |

## Profiles (agents)

| command | |
|---|---|
| `panal profiles [--json]` (or `profiles list` / `ls`) | effective profiles (catalog + `profiles.yaml`), in menu order (`--json`: as JSON) |
| `panal profiles scan` | re-reads the login shell's `PATH`, detects installed agents again and lists them |
| `panal models [--refresh] [--json] <profile>` | the models the agent offers, asked to the agent itself (`id` and name; kept 10 minutes, `--refresh` asks again); an agent without a list takes any name. See [configuration.md](configuration.md#models) |

Columns: `ID NAME ENABLED INSTALLED SOURCE STATUS CMD`. `INSTALLED` is the executable's path, `-` if
it wasn't found, or `error: …` if the `profiles.yaml` entry is invalid. `SOURCE` is `catalog`,
`override` (a catalog agent with your changes) or `custom`. See
[configuration.md](configuration.md).

## Sessions

### `panal spawn [flags] <project> <profile>`

Launches a session and prints its id. In worktree mode it prints `<id>  <branch>  <folder>`.

| flag | |
|---|---|
| `--cols C`, `--rows R` | initial size (defaults to your terminal's, or 80×24) |
| `--worktree` | creates a new git worktree with its own branch |
| `--branch B` | branch for `--worktree` (defaults to `agent/<profile>-<first 4 of the id>`) |
| `--base X` | base branch or commit for `--worktree` (defaults to the project's current branch) |
| `--in-worktree ID` | launches the session in an existing panal worktree (e.g. an orphan) |
| `--trust-setup` | trusts and runs the repository's worktree setup (`.panal.yaml`) |
| `--no-setup` | creates the worktree without running its setup (files are still copied) |
| `--prompt TEXT` | the agent's first task. Claude Code and codex get it as their first prompt; other agents are told, once they wait for input, to read it from a file. Not for shells |
| `--prompt-file F` | the same, read from a file (`-`: stdin) |
| `--model M` | the agent's model (`panal models <profile>` lists them; default: the agent's own); kept when the session is resumed |
| `--json` | prints the new session as JSON |

`--branch`, `--base`, `--trust-setup` and `--no-setup` require `--worktree`. A setup that isn't
trusted yet makes `--worktree` fail with `setup_untrusted` (see
[worktrees.md](worktrees.md#setting-up-new-worktrees)). Fails if the profile doesn't exist, has an error or its
command isn't installed (the message includes the catalog's install hint). See
[worktrees.md](worktrees.md).

Run by Grok Bot, the session doesn't start until you approve it (see
[Grok Bot](configuration.md#grok-bot)): the command waits up to 10 minutes and says so on stderr.

### `panal ls [--json]`

`--json`: the sessions as JSON (what the app gets). Otherwise a table with `ID NAME PROJECT PROFILE STATE ATTENTION PID SIZE AGE TURN GIT ACTIVITY CWD`:

- `NAME`: the name given with `rename` (or in the app), `-` if none.
- `STATE`: `running`, `waiting_input`, `idle`, `exited(<code>)` or `suspended[<mode>]` (restored
  after a daemon restart; `<mode>` is how `resume` would restart it: `agent`, `args` or `fresh`,
  followed by `!<errorCode>` if the last resume failed).
- `ATTENTION`: `permission`, `question`, `done`, `error` or `-`; with `*` if not seen yet.
- `TURN`: timer for the current turn (`4m12s`) or duration of the last one (`=6m0s`).
- `GIT`: branch, `±N` changed files and `↑N` commits ahead of the base.
- `ACTIVITY`: `[hook|output] <activity line>`, with `(state N%)` if there's progress and a
  `STALLED` prefix if the turn looks stalled.

### `panal tail [-n N] <sessionId>`

The last `N` lines (8 by default, 200 max) of the output as plain text, without ANSI sequences.

### `panal attach <sessionId>`

Connects your terminal to the session: it first repaints the scrollback and then follows live.
Window size changes are forwarded. **Ctrl-\\** detaches; the session keeps running. On a
`suspended` session it shows the saved scrollback and waits; if the session is resumed meanwhile it
ends with `[daemon: session resumed; reattach]` (run `attach` again).

### `panal kill <sessionId>`

Terminates the session (SIGHUP + SIGTERM to the process group, SIGKILL after 2 s) and prints
`<id> <state>`. On a session that has already exited, it **removes it from the list**; on a
`suspended` one it discards it. It never deletes the session's worktree. A killed session is not
restored after a daemon restart.

### `panal rename <sessionId> <name>`

Gives the session a display name (shown in the app's sidebar, pane headers, overview and
notifications, which read `<project> · <name>`) and prints `<id> <name>`. The remaining words are
joined with spaces (`panal rename ab12 api server`); use `--` before a name that starts with
`-`. `--reset` (or renaming to an empty name in the app) goes back to the profile's name. Names are
trimmed and capped at 80 characters, and survive daemon restarts and resumes (RPC `session.rename`).

### `panal resume <sessionId>|--all`

Respawns `suspended` sessions (restored after a daemon restart) in the same folder or worktree,
with their saved scrollback followed by a `── session restored · <time> ──` line. Claude Code and
codex continue the same conversation (`--resume <session_id>` / `codex resume <thread-id>`), other
profiles use their `resume_args` if they have any, and a shell comes back with nothing running.
Prints `<id> <state> pid <pid>`; with `--all`, failures go to stderr (`<id>: <error>`) and the exit
status is 1. See [architecture.md](architecture.md#persistence-and-resume).

### `panal discard <sessionId>|--all`

Forgets `suspended` sessions: they leave the list and their record and saved scrollback are deleted
(their worktree, if any, stays as an orphan). An agent session discarded this way is kept in the
[history](#panal-history---project-p--n-n-words) first.

### `panal history [--project P] [-n N] [words…]`

Searches the ended agent sessions (see [configuration.md](configuration.md#past-sessions)): every
word must appear somewhere in the session (its name, agent, project, branches, prompts or terminal
text), case-insensitive. Without words it lists the latest. Prints one row per session (id, end,
project, agent, name, branch) and the matching lines under it. `-n` caps the rows (default 20).

- `panal history show [--text] <id>`: the session's details and prompts; `--text` also prints its
  terminal text.
- `panal history resume <id>`: a new session that continues the agent's conversation in the same
  folder (Claude Code `--resume`, `codex resume`). It needs the agent's conversation id (agents
  with hooks report it), the project and the folder.
- `panal history rm <id>`: deletes it from the history.

### `panal ack <sessionId>`

Marks the session's attention as seen (same as selecting it in the app).

### `panal usage [--refresh]`

What the agents reported of their usage: each account's plan limits (Claude's 5-hour and weekly
windows, with when they start over; kept after the agent's last session is gone) and each
session's context and cost. `--refresh` reads codex's files again first, like ⟳ in the sidebar. See
[configuration.md](configuration.md#usage-and-plan-limits).

### `panal config export [-o FILE]` · `panal config import [--mode merge|replace] [--path <project>=<dir>]... [--dry-run] [--yes] FILE`

Carries the configuration to another computer: settings, agents, instructions, projects and the
reviewer's learnings (no sessions, history or credentials). `export` writes the JSON file (stdout
without `-o`). `import` shows what each part would add, change and remove and where each project
was found (same remote, same folder under `~`, or the folder given with `--path`, by the project's
name or id in the file), asks merge (the default) or replace on a terminal, and applies after a
backup. `--dry-run` only shows; `--yes` applies without asking (needed without a terminal). See
[configuration.md](configuration.md#moving-your-configuration-to-another-computer).

### `panal hermes connect|disconnect|status`

Adds panal's hooks to Hermes Agent's `config.yaml` (`connect`; again to update them), removes them
(`disconnect`) or says whether they are there (`status`). Same as **Settings → Agents → Hermes
Agent**; see [configuration.md](configuration.md#hermes-agent).

### `panal launch [list] [--json]`, `panal launch approve|reject <id>`

The sessions Grok Bot asked for that wait for your approval (`ID FROM PROJECT AGENT WHERE EXPIRES
TASK`), and the answer to one of them. The app asks the same in a dialog. See
[configuration.md](configuration.md#grok-bot).

### `panal grokbot skill`, `panal grokbot install-prompt`

`skill` prints the skill that teaches Grok Bot to use panal; `install-prompt`, what to tell Grok Bot
once so it saves that skill. Neither needs the daemon.

## Messages

Messages between the sessions of a project; see [messages.md](messages.md).

| command | |
|---|---|
| `panal msg peers [--session ID]` | the other sessions of this project (outside a session: of `--session`'s) |
| `panal msg send [--project ID] <to> <text…>` | to a session id, a name or `all`; text `-` reads stdin |
| `panal msg read` | your new messages (inside a session only); marks them delivered |
| `panal msg list [--pending] [--session ID \| --project ID]` | message history (a session sees only its own) |
| `panal wait <sessionId> [--timeout 30m]` | until the session is idle, waiting for input or exited; exit status 2 on timeout |
| `panal instructions [<project>]` | the standing instructions a session of the project receives at start (inside a session: its project; none: the all-project topics); see [configuration.md](configuration.md#standing-instructions-for-the-agents) |
| `panal instructions list [<project>]` | the instruction topics: name, title, load, projects, active, size |
| `panal instructions show <topic>` | one topic's text (what an agent runs for an on-demand topic) |
| `panal handoff [--worktree] [--keep] [--note FILE\|-] <sessionId> <profile>` | continue a session's work with another agent (or the same one in a new worktree): a drafted summary (or `--note`) as its first prompt; the session closes unless `--keep`. `--into <sessionId>` hands it to a live session instead; `--print <sessionId>` shows the summary. See [worktrees.md](worktrees.md#continue-with-another-agent) |
| `panal review start [--agent P] [--model M] <sessionId>` | another agent (`--agent`, default the session's own; `--model`, default the agent's own) reviews the session's open pull request in a new worktree; see [worktrees.md](worktrees.md#review-by-another-agent) |
| `panal review submit --verdict approve\|changes --summary TEXT\|--summary-file F [--finding T]... [--learning T]...` | the reviewer's verdict (only inside a reviewer session): posted on the pull request, findings sent to the session that worked on it |
| `panal review list [--json] [project]` | the latest reviews: PR, round, state, commit, agent |
| `panal review require <project>` | makes `panal/review` a required check of the project's default branch on GitHub (added to its protection, keeping the other checks), so GitHub refuses merging what the reviewer has not approved, from anywhere. The branch must be protected already; needs admin access. See [worktrees.md](worktrees.md#blocking-merges-without-the-reviewers-approval) |
| `panal review fix [--agent P] <project> <number>` | a new session makes the changes the latest review of a pull request no session works on asked for, on its branch, and pushes them |
| `panal review defaults [--auto on\|off] [--agent P\|session] [--model M\|default] [--rounds N] [--merge on\|off] [--learnings approve\|auto\|off] [--fix off\|ask\|auto] [--fix-agent P\|author] [--block on\|off]` | shows or changes the reviewer's general settings (`settings.yaml` `review:`), which every project follows unless it sets its own |
| `panal role list [--json] <project>` | the project's roles (its `.panal.yaml`), whether trusted, and their recent runs; see [roles.md](roles.md) |
| `panal role trust <project>` | trust the roles now in the project's `.panal.yaml` (they run; any change asks again) |
| `panal role retry <project> <number> <role>` | a role runs again on a pull request where it gave up |
| `panal role done --summary TEXT [--learning TEXT]... [--topic git\|code]` | a role's last step, inside the session doing it: its summary and the rules for next time |
| `panal learnings [list] [--all] [--json] [project]` | the learnings reviewers proposed: pending ones (`--all`: every state); see [worktrees.md](worktrees.md#learnings) |
| `panal learnings accept [--text T] <id>`, `reject <id>`, `rm <id>` | keep one (with other words), reject it, or remove a kept one; the project's *Learnings from reviews* topic follows |
| `panal browser [open\|url\|close\|status\|mcp] [--session ID]` | the session's own Chrome (inside a session: its own). `open` (default) starts it and prints its DevTools URL; `url` only prints it; `close` stops it; `status` shows the settings and the Chrome and `npx` found; `mcp` runs the browser MCP server bound to it (what Claude Code and codex get). See [configuration.md](configuration.md#browser-for-agents) |
| `panal mcp [--sock S]` | panal's MCP server on stdio, bound to the session it runs in: `peers`, `msg_send`, `msg_read`, `wait`, `session_status`, `history_search`, `history_get` (what agent sessions get). See [mcp.md](mcp.md) |

## Git

| command | |
|---|---|
| `panal diff [--stat] <sessionId\|worktreeId>` | unified diff of the session (worktree: against its base; same folder: against `HEAD`). With `--stat`, a per-file summary, commits ahead and totals |
| `panal worktrees <project>` | the project's panal worktrees: `ID BRANCH BASE STATE GIT SESSIONS PATH`, with `STATE` = `live`, `exited` or `orphan` |
| `panal worktree rm [--force] [--delete-branch] [--dry-run] [--trust-teardown\|--no-teardown] <id>` (or `remove`) | removes a worktree, running the repository's `worktree.teardown` in it first once trusted ([worktrees.md](worktrees.md#setting-up-new-worktrees)). `--dry-run` only reports what would be lost and the teardown |
| `panal worktree rm --merged [--dry-run] [--trust-teardown\|--no-teardown] <projectId\|name>` | removes the project's orphaned worktrees already merged and clean, with their branches (teardown first in each); never forces. `--dry-run` lists them |
| `panal worktree merge <id>` | `git merge --no-ff` of its branch into the main folder |
| `panal worktree pr [--no-open] <id>` | pushes its branch (`git push -u`, never forced) and prints the page to create the pull request into the base (GitHub / GitLab), opening it unless `--no-open`. Other hosts: push only |
| `panal worktree open [--finder] <id>` | opens the worktree in the editor (`git.editor`) or, with `--finder`, in Finder |

The safety rules for `rm`, `merge` and `pr` are in [worktrees.md](worktrees.md#actions).

## `panal notify`

Agent hooks use it, but you (or a script) can also call it **inside a session**. It never starts
the daemon and has a 3 s timeout.

```sh
panal notify --kind permission --message "Delete node_modules?"
panal notify --activity "Running migrations"
panal notify --state idle
```

| flag | |
|---|---|
| `--session ID` | session (defaults to `$PANAL_SESSION`, which the daemon injects into every session) |
| `--state S` | `running`, `waiting_input` or `idle` (aliases: `waiting`, `done`) |
| `--kind K` | `permission`, `question`, `done` or `error`; without `--state`, it implies one (`permission`/`question` → `waiting_input`, `done`/`error` → `idle`) |
| `--message M` | notification text |
| `--activity A` | activity line; without `--state` it only updates that |
| `--sock PATH` | daemon socket (defaults to the one given by the rule below) |
| `--from-hook claude\|codex` | reads a hook payload: Claude Code's from stdin, codex's as the last argument |
| `--statusline` | Claude Code's status line: reports the usage on stdin and runs your own status line command with it (see [configuration.md](configuration.md#usage-and-plan-limits)) |

With `--from-hook` it prints nothing and **always** exits with 0 (2 s timeout, payload up to 1 MiB):
it never blocks or breaks the agent. Outside a panal session (no `--session` and no
`$PANAL_SESSION`) it does nothing. `--statusline` prints only what your status line prints and
always exits with 0.

## Environment variables

| variable | |
|---|---|
| `PANAL_HOME` | a single directory that replaces both `~/.panal` and `~/.config/panal` (useful for testing) |
| `PANAL_NOTIFY` | `off` disables every desktop notification of the app and the daemon (native and fallback), whatever `settings.yaml` says. Set it, with `PANAL_HOME`, for any test or demo instance |
| `PANAL_SESSION` | session id; the daemon injects it into every session and `notify` uses it by default |
| `PANAL_SOCK` | daemon socket; injected into every session. Ignored if `PANAL_HOME` is set |

### Which daemon a command uses

1. If `PANAL_HOME` is set, it **always wins**: `$PANAL_HOME/d.sock` is used.
2. Otherwise, `$PANAL_SOCK` (inside a session). In that case the CLI never starts another daemon.
3. If neither is set, `~/.panal/d.sock`.

So `PANAL_HOME=/tmp/x panal stop` run from inside a session goes to `/tmp/x` and not to the
daemon hosting the session. See [architecture.md](architecture.md#session-environment).
