# Changelog

All notable changes to panal are documented in this file. The format is based on
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). Since 1.0.0, what
[docs/compatibility.md](docs/compatibility.md) lists only changes in a backward-compatible way
within a major version; before it, minor releases could include breaking changes.

## [Unreleased]

## [1.18.0] - 2027-01-01

### Added

- **Commands to run** ([docs/attention-and-activity.md](docs/attention-and-activity.md#commands-to-run)):
  the shell commands in a Claude Code or codex reply show above its terminal at the end of the
  turn. **Paste in shell** types one at the prompt of a shell in the same folder (an idle one, or
  a new one in the agent's worktree) without pressing Enter: you read it and run it. Risky ones
  (`rm -rf`, `sudo`, `git push --force`…) are shown in amber. Text selected in any agent's
  terminal goes the same way (the corner button, or ⌘⇧Enter). `ui.suggest_commands: false` turns
  the strip off. `session.list` now tells whether a shell is running a command (`busy`) or has
  unsent text at its prompt (`draft`).

## [1.17.0] - 2027-01-01

### Added

- **Named ports** in `.panal.yaml` ([docs/worktrees.md](docs/worktrees.md#ports-per-session)):
  `ports: {web: 3000, api: {base: 4000, env: [API_PORT, VITE_API_PORT]}}` gives every session a
  port of its own for each name (`WEB_PORT`, `API_PORT`…), so two agents no longer fight over the
  API or Storybook port either, only the web one. The sidebar shows the first (`:3001 +1`, hover
  for all of them) and the title bar all of them; a resumed session keeps them. The short form
  (`ports: {base, env}`) works as before.
- **`worktree.teardown`** in `.panal.yaml`: a command run in a worktree right before panal removes
  it (**Remove worktree**, **Remove merged**, `panal worktree rm`), to drop the database or the
  containers its `setup` made. Trusted like `setup`: the remove confirmation shows it with a
  checkbox, the CLI takes `--trust-teardown` / `--no-teardown`. If it fails the worktree is removed
  anyway and you're told how it failed.

## [1.16.1] - 2027-01-01

### Fixed

- After a daemon restart (an update), the sessions panal had closed on its own (reviewers, and role
  sessions) no longer come back as suspended sessions that cannot be resumed ("the worktree … no
  longer exists"). A session removed right after it exited kept its record, so every restart
  brought it back; its history was not archived either. Ones already left behind are discarded at
  startup.
- While the app restarts the daemon, the banner counts the sessions it is resuming ("Restarting…
  12 of 27 sessions resumed"), and the sidebar's "sessions from the previous run" notice no longer
  lists them. Sessions whose resume failed get their own notice, with the reason and **Discard
  all** only; **Resume all** no longer retries them, and failures name the sessions.

## [1.16.0] - 2027-01-01

### Added

- **Roles** ([docs/roles.md](docs/roles.md)): agents with a fixed task that panal sets to work by
  itself at a moment of a pull request (`ci-failed`, `pr-opened`, `review-approved`, `pr-merged`),
  written in the repository's `.panal.yaml`:
  - they run only once you trust them (Settings → Agents → Roles, or `panal role trust`); any
    change asks again;
  - the task goes to the pull request's live session as a message, or to a session panal starts for
    the role, which pushes to the pull request's branch and hangs under its session in the sidebar;
  - each ends with `panal role done`, whose `--learning` rules (the lesson, so it does not happen
    again) go to the project's learnings, with approval by default;
  - after its attempts on a pull request (2 by default) a role gives up: the pull request is listed
    in Needs me with **Retry**.

## [1.15.0] - 2026-12-31

### Added

- **Flow gates**, so nothing is merged or released ahead of panal's reviewer:
  - a pull request the reviewer is at, or will be (the project reviews automatically and there is
    no review at its commit yet), shows `⧗ review` in the sidebar and is no longer listed as ready
    in **Needs me**;
  - the reviewer's settings list the projects reviewed automatically whose merges are not blocked,
    with a **Block merges in …** button;
  - **Require on GitHub** (`panal review require <project>`) makes `panal/review` a required check
    of the default branch, so GitHub refuses the merge from anywhere (its page, `gh`, an agent);
  - `scripts/tag-release.sh` refuses to tag while a pull request merged since the previous tag has
    panal's review pending or asking for changes (`-f` tags anyway).

### Changed

- Sessions panal starts by itself for a pull request (its reviewer, and the agent that makes the
  changes a review asked for) hang in the sidebar under the session whose pull request it is, with
  a magnifier (or a wrench) in place of the status dot and a dimmer name. They take no ⌘1–9 place
  and are not counted with the project's sessions.

## [1.14.0] - 2026-12-30

### Changed

- Each session's row in the sidebar shows its agent's mark (Claude Code, opencode, Codex, Gemini
  CLI; other agents their initial) in place of the model's name, with the agent and its model in
  the tooltip. The timer moved to the row's first line and the context reads `◔ 29%`, so the
  branch has room to show whole.
- Projects read as headers in the sidebar (a soft band and a rule between them), and their
  sessions hang from a line in the project's color.

### Added

- A **Projects** header above the sidebar's list with a button that collapses or expands every
  project. Which projects are collapsed is remembered across restarts.
- **Export / import the configuration** to set up panal the same way on another computer
  (**Settings → Export / import**, `panal config export|import`): settings (without what belongs to
  the machine), agents, instructions, projects and the reviewer's learnings in one JSON file.
  Projects are found by their git remote (or the same folder under `~`, or a folder you pick) and
  their ids translated; import previews the changes, asks merge (default) or replace, and backs up
  the files first.

## [1.13.0] - 2026-12-23

### Added

- **Needs me**: a sidebar row (with how many things wait) that lists across projects what is your
  turn: agents asking for an approval or an answer or with a finished turn not seen yet, panal's
  pull requests with red checks, conflicts or changes asked for (with **Fix**), and those ready to
  merge. Each session with a pull request shows its stage in the sidebar (`PR #12`, `✗ to fix`,
  `✓ ready`, `merged`).
- The app is told when an open pull request's checks, conflicts, commit or review change, not only
  when their number does, and projects with an open pull request of panal's stay refreshed every 2
  minutes with no live session. The sidebar's pull request counts show from the start.

### Fixed

- Re-running a release whose last step failed (an expired Homebrew tap token) no longer stops at
  "release already exists": it keeps the published assets and updates the cask with the zip that
  was published.

## [1.12.0] - 2026-12-22

### Added

- **Overview: only active**: a toggle that keeps the sessions that need you (an approval, a
  question, a finished turn not seen yet) or are working, and hides the idle, suspended and exited
  ones; remembered.
- **Look after each session's context**: *Settings → General* (`usage.context_guard`,
  `usage.context_threshold`, 75% unless set). `warn` notifies once each time a session's context
  passes the threshold; `compact` types `/compact` into a Claude Code session once its turn ends
  (never while it works, over unsent text or before its waiting messages), well before Claude's
  own compaction near the limit; other agents get the notification.
- **A compacted Claude conversation gets back what panal knows of the session**: its task (first
  and latest prompt), folder and branch, pull request and panal's review, with its standing
  instructions, whatever compacted it.

### Changed

- **The agents' usage is one line at the foot of the sidebar**: `Used`, each agent's mark and how
  much of its plan is used (the window closest to its limit; hover for both and when they start
  over, and on `Used` for the sessions' cost), and **⟳** to read it again (codex's from its files,
  no quota spent). An agent's plan usage stays after its last session is gone and across daemon
  restarts (`usage-plans.json`); `panal usage` shows it too, and takes `--refresh`.

### Fixed

- `panal stop` could print a connection error instead of stopping cleanly when no session was
  running: the daemon now answers before it stops.

## [1.11.0] - 2026-12-15

### Added

- **Block merges without the reviewer's approval**: *Block merge* in Settings → Agents → Pull
  request reviewer (general, or per project; `panal review defaults --block on`). Each review sets
  the `panal/review` status on the pull request's commit (pending, success or failure), which
  branch protection can require so the host blocks the merge too; and panal does not merge a pull
  request the reviewer has not approved at its latest commit unless you choose *Merge anyway*.

- **Fix pull requests no session works on**: when the reviewer asks for changes on a pull request
  whose session ended, or that someone opened outside panal, a new agent session can make them on
  the pull request's own branch and push them, and then stays as its session for the next rounds.
  *Fix* in Settings → Agents → Pull request reviewer (general, or per project): off, ask (a
  *Fix…* button in the project's pull requests) or automatic; *Fixed by* picks the agent. Also
  `panal review fix <project> <number>`.

- **Choose each agent's model**: the reviewer (General row and each project in Settings → Agents →
  Pull request reviewer, and the reviewer at the top of a project's pull requests) and a new
  session (**+** → agent → *Model*) can run any model the agent offers, or the agent's default.
  panal asks each agent for its models when you open the list (`opencode models`, `cursor-agent
  models`, codex's own models cache; Claude Code's `fable`, `opus`, `sonnet` and `haiku` aliases
  always name the latest of each family), so new models show up by themselves; ↻ asks again. An
  agent without a list (Copilot CLI, Hermes…) takes a typed name. The model is kept when the
  session is resumed, shows in the session's row and in the reviewer's comment ("Claude Code ·
  opus"). CLI: `panal models <profile>`, `panal spawn --model`, `panal review start --model`,
  `panal review defaults --model`, `panal project set --review-model`. Custom agents set
  `model_flag` and `models_cmd` in `profiles.yaml`.

- **Pull requests of a folder of repositories**: when a project's folder is not a git repository
  but holds some in its direct subfolders (say `ios/`, `android/`, `api/`), its pull requests panel
  shows those of all of them together, each labelled with its folder, and the sidebar counts them
  all; one that cannot be listed (no remote, another host) says so without hiding the rest. The
  reviewer and merge when approved stay with the project's own repository: those pull requests get
  no **Review…** yet.

## [1.10.0] - 2026-12-13

### Added

- **Pull requests of the project**: a PR button with the number of open ones in each project's
  header in the sidebar opens every open pull request of the repository, whoever opened it, with
  checks, review, the reviewer's verdict and the panal session that works on it, plus the latest
  merged or closed. At the top, the project's reviewer: what it is doing, its agent and rounds,
  quick switches and the learnings waiting for you. **Review…** works on any of them (not forks);
  one no session works on only gets the comment.

- **General reviewer settings that every project inherits**: the *General* row in Settings →
  Agents → Pull request reviewer (or `panal review defaults`, `review:` in `settings.yaml`) sets
  automatic reviews, the reviewer agent, rounds, merge when approved and learnings for every
  project; each project can change any of them on its own and go back with ↺ (or `panal project
  set --review… default`).

### Changed

- **The overview shows every project's active sessions**: the ▦ button in the sidebar header (and
  ⌘0) now shows the sessions still alive in all your projects, each card naming its project,
  instead of only the current project's. A project's own ▦ button still shows just that project.

## [1.9.0] - 2026-12-12

### Added

- **Review a pull request with another agent**: *Review…* next to an open pull request (or
  `panal review start <session>`) opens a reviewer session, with the agent you pick among your
  own, in a new worktree at the pull request's latest commit. It reports with `panal review
  submit`; panal posts the verdict as a comment on the pull request, sends the changes it asks for
  to the session that worked on the branch, then closes the reviewer and removes its worktree.
  Changes shows the latest verdict (*approved by the reviewer*, *changes asked*), and each new
  review of the same pull request is a new round that knows what the earlier ones asked for.

- **Automatic pull request reviews**, per project (Settings → Agents → Pull request reviewer, or
  `panal project set <project> --review auto`): each open pull request of the project's agent
  sessions is reviewed by itself, with the reviewer agent you pick, and again after each push, up
  to a number of rounds (3 by default). **Merge when approved** (`--review-merge on`) merges a pull
  request once the reviewer approved its latest commit and its checks pass, naming that commit so
  the host refuses it if something was pushed since. panal notifies when a review ends, when the
  rounds are used up and when it merges.

- **Learnings from reviews**: a reviewer can propose rules for every agent of the project
  (`panal review submit --learning`). Per project they wait for your approval (the default), are
  kept at once, or are not asked for (`panal project set --learnings approve|auto|off`, or the
  *Learnings* column in Settings → Agents → Pull request reviewer). Accept, edit, reject or remove
  them in Settings or with `panal learnings`; the accepted ones become the project's *Learnings
  from reviews* instructions topic, which every new session of the project receives.

## [1.8.0] - 2026-12-10

### Added

- **Start a new project from panal**: **+ Project → New project** makes a folder with a git
  repository (on `main`, with a README and a first commit, so worktrees work right away) where you
  choose, and can also create its GitHub repository with `gh` (private unless you tick public),
  set it as `origin` and push. If GitHub refuses, the local project stays and panal tells you
  why. Also `panal project new <name> [dir] [--github [--public]]`.

### Fixed

- The sidebar no longer slides sideways: a session whose second line (model, context, cost,
  timer) was too wide for a narrow sidebar let a trackpad swipe shift the whole list, hiding the
  start of every name. The line now shortens its parts (with an ellipsis) to fit.

## [1.7.0] - 2026-12-10

### Added

- **Start a project by cloning a repository**: **+ Project** now offers to open a folder or to
  clone a repository (GitHub's `owner/repo` or any git URL) into the folder you choose, by default
  next to your latest project. Also `panal project clone <owner/repo|url> [dir]`. git uses your
  saved credentials or ssh keys and never stops to ask.

## [1.6.0] - 2026-12-10

### Added

- **Grok Bot can start agents without asking, in the projects you choose**: tick them under
  **Settings → Agents → Grok Bot → Approve by itself in** (or `panal project set <project>
  --auto-approve-bots on`). Only launches in a new worktree start by themselves, up to 3 of Grok
  Bot's sessions running in the project (past that it asks again), and panal notifies you of each
  one. Grok Bot can't change the setting.

## [1.5.0] - 2026-12-09

### Added

- **Grok Bot can hand work to your agents**: it runs the panal CLI on your Mac to see your
  projects, agents and sessions, and asks to start an agent with a task (`panal spawn --prompt`),
  which uses your own plan. Nothing starts until you approve it in the app (or with
  `panal launch approve`); otherwise Grok Bot can only read: closing sessions, messages, merges,
  pushes and settings stay yours. Set it up once from **Settings → Agents → Grok Bot**, which gives
  the instruction that has Grok Bot save panal's skill. Its sessions carry a **Grok Bot** tag.
- **`panal spawn --prompt`** (or `--prompt-file`) gives a new session its first task, and `--json`
  on `ls`, `profiles`, `project list` and `spawn` prints what scripts need.

### Fixed

- **Hermes Agent sessions get their own hooks**: Hermes runs every session in one background
  process (its gateway), so its hooks carried the panal session of whichever one started it, or
  none. panal now finds the session from Hermes' session id (through the folder Hermes recorded for
  it in its `state.db`), so each Hermes session shows its own state, model and context, and a Hermes
  session outside panal changes nothing.
- **A message from a Hermes session comes from that session**, not from the user: connecting Hermes
  now also lists panal's variables in `terminal.client_env_passthrough`, and each session gets a
  `PANAL_SESSION_PROOF` that lets a process outside its process tree (a tool Hermes runs in its
  gateway) prove it acts for it. Connected with 1.4, Settings shows Hermes as out of date:
  **Update** adds them.
- **Connecting Hermes keeps `config.yaml` as it was**: only the `hooks:` block and the
  `client_env_passthrough` line change (before, the whole file was written back, without its blank
  lines and with some comments moved); disconnecting restores it byte for byte.

## [1.4.1] - 2026-12-07

### Changed

- **Usage survives a daemon restart**: each session's last reported usage (plan windows, cost,
  context) is kept in `sessions.json`, so the sidebar bars and the rows show it again right away
  instead of after the next report. A session resumed without its conversation keeps only the plan
  windows.
- **codex shows its plan limits from the start**: a codex session that starts or is resumed reads
  the account's newest limits from codex's rollout files of the last week, instead of waiting for
  its first turn to end.

## [1.4.0] - 2026-12-05

### Added

- Hermes Agent integration: **Settings → Agents → Hermes Agent → Connect to panal** (or
  `panal hermes connect`) adds panal's hooks to `~/.hermes/config.yaml`, keeping your own entries
  and a backup of the file. Hermes sessions then show when they work and on what tool, when they wait
  for an approval, a question or a sudo password, when the turn ends, their model and their context
  (`ctx`), and resume by session id after a restart. Outside panal the hooks do nothing; Hermes asks
  you to approve each one once. **Disconnect** removes them.

## [1.3.0] - 2026-12-05

### Added

- **opencode sessions report their cost**: panal's opencode plugin adds up what each step costs
  (subagents included) and the session's row shows it, counted in the sidebar's total. opencode has
  no plan limits to show.

## [1.2.0] - 2026-12-05

Your agents' plans at a glance, and one click (two, to be sure) to close a project's sessions.

### Added

- **Close all sessions of a project**: ⏻ on the project's row (on hover) lists the sessions it will
  end, marking the ones working or waiting for you and those with uncommitted changes, then asks
  again (**Yes, close N sessions**; Enter and Esc cancel). Worktrees stay, and the conversations
  can be picked up again from History.

### Changed

- **Plan usage as bars**: the bottom of the sidebar shows a small bar per window of each agent's
  plan (amber from 75 %, red from 90 %), and below them what the open sessions cost so far
  (estimated, at list price). Each session's row shows its cost next to its context
  (`ctx 42% · $12.30`) instead of only on hover.

## [1.1.0] - 2026-12-05

How much of your agents' plans is left, without leaving panal.

### Added

- **Usage and plan limits for Claude Code.** The bottom of the sidebar shows how much of the plan's
  5-hour and weekly windows is used (amber from 75 %, red from 90 %, with when each starts over on
  hover), each session's row its context (`ctx 42%`, its cost on hover), and `panal usage` prints
  both. Claude Code sessions get a status line from panal that reports this and then runs your own
  status line, so what Claude Code shows doesn't change. `usage.enabled` (**Settings → General**)
  turns it off. See
  [Usage and plan limits](https://github.com/elionaz/panal/blob/main/docs/configuration.md#usage-and-plan-limits).
- **codex's plan limits** too: when a codex turn ends, panal reads the plan's windows from the
  conversation's rollout file and shows them as `Codex 5h … wk …`; a plan with other windows shows
  their length (the free plan's single 30-day one: `Codex 30d …`).

## [1.0.0] - 2026-11-28

panal 1.0: run Claude Code, codex, Gemini CLI, opencode, Cursor and any other agent CLI side by
side, grouped by project, each in its own git worktree, and take a task from a new worktree to a
merged pull request in one window. panal has been built with panal itself since 0.2.

### Stable from now on

What [docs/compatibility.md](https://github.com/elionaz/panal/blob/main/docs/compatibility.md) lists keeps working through 1.x: the CLI
commands and flags, the environment variables (`PANAL_HOME`, `PANAL_SESSION`, `PANAL_PORT`,
`PANAL_BROWSER_URL`…), `profiles.yaml`, `settings.yaml`, `.panal.yaml` and the instruction topic
files, the hook command installed in agents, the MCP tools and their arguments, and what lets an
agenterm install keep working. Changes to them come with a new major version.

### What 1.0 brings together

- **Sessions that outlive the app**: a daemon owns real terminals; they come back after a daemon
  restart and Claude Code and codex continue the same conversation.
- **Attention**: hooks for Claude Code, codex, Gemini CLI, opencode and Cursor, terminal signals
  for the rest; a notification when an agent needs you.
- **One task, start to finish**: a worktree per session (`.panal.yaml` copies files, runs a trusted
  setup and gives each session its own port), Changes with the diff and notes for the agent, pull
  requests on GitHub and GitLab with their checks and comments, merge and cleanup.
- **Agents working together**: messages between sessions, continuing a session with another agent,
  panal's MCP tools, standing instructions by topic, past sessions to search and resume.
- **A browser per session** for agents that test web apps, watched live in the Browser tab.
- **macOS and Linux**: a signed and notarized universal macOS app with in-app updates, and an
  experimental Linux app (AppImage and .deb).

No changes since 0.16.1 other than documentation:
[panal and your agent harness](https://github.com/elionaz/panal/blob/main/docs/harness.md) and
[a database per worktree](https://github.com/elionaz/panal/blob/main/docs/worktrees.md#a-database-per-worktree).

## [0.16.1] - 2026-11-26

### Fixed

- The unified diff in Changes (≡) showed each line's code below its `+` / `−` sign and wrapped it at
  half the width, in the middle of words: the code now follows the sign on the same row, uses the
  whole width and wraps between words when it can.
- A session that fails to start (a worktree in a folder without git, a missing agent…) is now in
  the daemon log (`session spawn failed`, with the project, agent, mode and error), not only in the
  error the app shows.
- Changes offers to remove the worktree and its branch also when the branch's pull request was
  merged on GitHub or GitLab, not only when it was merged from the app.
- Removing a worktree whose pull request was squash- or rebase-merged on the host no longer asks
  to force it (or skips it in `panal worktree rm --merged`) when the local base branch hasn't been
  pulled since: its commits are checked against the base's upstream too, as Changes already did.

## [0.16.0] - 2026-11-23

### Added

- **Feedback for the agent from Changes.** Click a line number of a live agent session's diff to
  leave a note on that line (shift-click for a range); **Send to &lt;session&gt;** sends every note as one
  message, with each place and the code quoted. In the pull request block, *Ask &lt;session&gt; to fix
  them* sends the failing checks, and the comments can be sent one by one or all at once. See
  [Notes for the agent](docs/worktrees.md#notes-for-the-agent).

- **The session's browser, inside panal.** While a session's own Chrome is open, its new
  **Browser** tab shows it live: its tabs (the one the agent last opened or navigated; click another
  to watch it), the page's address and a button to close it. It only shows: the agent keeps driving
  the browser. See [docs/configuration.md](docs/configuration.md#browser-for-agents).

### Changed

- **The agents' browsers run without a window by default** (`browser.headless: true`), now that
  the Browser tab shows them: no more Chrome windows popping up over your work. Turn it off in
  Settings → General to get the window back. A `browser.headless` you saved before is kept.

### Fixed

- **A shell no longer gets stuck on "question" from its own beeps.** A bell that comes right after
  a key or an automatic terminal report (not Enter) is the program beeping at it, not asking for
  you. The common case: after vim, focus reports stayed on, so each time you entered or left the
  terminal zsh beeped at them and the session went back to "question". A bell after Enter, or on
  its own later, still asks for attention.

## [0.15.1] - 2026-11-21

### Changed

- **What 1.0 will keep stable is written down.** [docs/compatibility.md](docs/compatibility.md) now
  also covers a repository's `.panal.yaml`, the instruction topic files, `PANAL_PORT` and
  `PANAL_BROWSER_URL`, the MCP tools (names, arguments and structured fields) and the agenterm
  compatibility (kept for all of 1.x). Past-session entries now say their format version, like the
  other files: a newer panal's entry is left alone instead of being misread or pruned.

### Fixed

- **The MCP servers work in the app.** With panal.app running the daemon, agent sessions got
  `panal` and `panal-browser` MCP servers that closed right away ("Connection closed"): they ran
  the app's own executable, which only runs the daemon and hooks. They now run the CLI bundled in
  the app (`Contents/Helpers/panal`). The same applied to the profile rescan after installing an
  agent from Settings.

- **The conversation closes when you pick something else.** Clicking a session, a project, the
  overview or a worktree in the sidebar now closes the project's conversation (before, only its ×
  did). **Settings opens on General**, its first tab; "Choose agents…" still opens on Agents.

- **A session's pull requests show up in a second, the open ones first.** Changes asked the host
  once per branch the session worked on (about 10 s for a long-running session, and until then only
  the current branch's PR showed). It now lists them in one go (on GitHub, two calls) and says so
  while it looks. The open ones come first, with a count; the merged or closed ones fold below.

## [0.15.0] - 2026-11-20

### Added

- **panal tools for agents (MCP).** Agent sessions get panal's own MCP server, `panal`: `peers`,
  `msg_send`, `msg_read`, `wait`, `session_status`, `history_search` and `history_get`, so agents
  coordinate and look things up without running `panal` commands. It only reads and messages. Claude
  Code, codex, Gemini CLI, opencode and Cursor CLI get it for that session only (their own
  configuration is left alone); anything else can run `panal mcp`. Off with `mcp.enabled: false`
  (**Settings → General**). See [docs/mcp.md](docs/mcp.md).

### Fixed

- Adding a project shows it right away, with its buttons to start a session. Before, the session
  that was open stayed on screen.

## [0.14.0] - 2026-11-20

### Added

- **Messages between agents, open and visible.** Each project picks how its sessions' messages
  travel, with the **⇄** (automatic) / **⏸** (manual) button by its name (or
  `panal project set --messages auto|manual|default`):
  - *automatic*: any message reaches its session as soon as it can take it and wakes it when idle.
    Heads-ups count too; before, only your messages and replies did;
  - *manual*: messages are held until you deliver them, per session or all at once.

  **💬** opens the project's conversation: every message in order, each session in its own color,
  marked *waiting for you*, *on its way* or *delivered*, where you can deliver, filter and write.
  When a session writes to another, both rows in the sidebar show it for a few seconds
  (`→ fake-b: …`, `← fake-a: …`). Projects that don't choose follow `messages.auto_deliver`.

- **Past sessions, searchable.** When an agent session ends, panal keeps its name, agent, model,
  branches, the prompts you typed (Claude Code) and its terminal text as plain text, with secrets
  masked, in `~/.panal/history/`. The clock in the sidebar (⌘⇧F; Linux: Ctrl+Shift+H) searches them
  as you type, in the project or in all of them, shows one with its prompts and text, and
  **Resume** continues its conversation in a new session in the same folder. CLI:
  `panal history [words…]`, `history show|resume|rm <id>`. Settings: `history.enabled`,
  `history.keep` (300). Shells are not kept.
- **Remove merged worktrees.** Orphaned worktrees whose branch is already in its base (merged,
  squash- or rebase-merged on the host) and that have nothing uncommitted are marked
  *merged · can be removed* and listed first, and **Remove merged (N)** removes them all with
  their branches in one go. From the command line: `panal worktree rm --merged <project>`. It
  never forces: one with uncommitted changes or a newer commit is kept, with the reason.
- **Hooks for Gemini CLI, opencode and Cursor CLI.** Their sessions now report what they do
  through the agent's own hooks instead of only terminal-output guessing, set up per session without
  touching their configuration or the project (`setup_hooks: gemini`, `opencode`, `cursor`):
  - **Gemini CLI**: working, approvals ("Shell: rm -rf build"), end of turn with its reply, the
    activity line, the model, resume by session id, the standing instructions and messages from
    other sessions (like Claude Code). Through a generated system-settings file
    (`GEMINI_CLI_SYSTEM_SETTINGS_PATH`); only in folders Gemini trusts.
  - **opencode** (2 or later): a generated plugin reports each turn's start and end, failures with
    the error, approvals, questions, the activity line and the model; resume by session id; the
    standing instructions as an instructions file. Sessions run `opencode --standalone` so the
    plugin is theirs alone.
  - **Cursor CLI**: the activity line, the model, resume by chat id and the standing instructions,
    through a plugin loaded with `--plugin-dir`. Cursor doesn't run a plugin's end-of-turn hook
    yet, so working/idle stay heuristic.

### Fixed

- **`panal` is on the PATH after updating from agenterm.** The old Homebrew cask linked only the
  `agenterm` command; at launch the app now adds a `panal` link next to any `agenterm` link into
  its bundle (in `/opt/homebrew/bin`, `/usr/local/bin`, `~/.local/bin` and `~/bin`), and never
  replaces an existing `panal`.
- **Changes drop to zero as soon as the pull request is merged.** When the host reports a worktree's
  pull request as merged and the local base doesn't show it yet, panal fetches the base right away
  (it used to wait up to the next periodic fetch, every 5 minutes and only on activity), and a branch
  started from a base that was never pulled is recognized as merged too. A base whose configured
  upstream is not `origin` is now fetched as well.
- **Deleting a squash-merged branch no longer asks to force.** Removing a worktree with its branch
  counted the commits of a pull request merged with squash or rebase as unmerged; now commits whose
  changes the base already has don't count.

## [0.13.1] - 2026-11-20

### Fixed

- **The app is panal in the Dock and Finder after updating from agenterm.** In-app updates keep the
  bundle's path, so installs stayed `/Applications/agenterm.app`, and macOS shows a bundle's file
  name. At launch the app now renames itself to `panal.app` (unless one is already there) and
  reopens; the CLI symlinks pointing into the old bundle (Homebrew's `agenterm` and `panal`) are
  retargeted, and the background service is restarted from the new place like after an update
  (sessions are suspended and resumed).

## [0.13.0] - 2026-11-20

### Changed

- **agenterm is now panal.** Another project already used the name. The CLI is `panal` (`agenterm`
  still works for a while, with a notice), the app is panal.app, the per-repository file is
  `.panal.yaml` (an `.agenterm.yaml` is still read) and the variables are `PANAL_*` (`AGENTERM_*`
  still work). On its first start the daemon moves `~/.agenterm` and `~/.config/agenterm` to
  `~/.panal` and `~/.config/panal`, leaving links at the old paths, so sessions, messages, worktrees
  and settings carry over. In-app updates keep working (the bundle id stays `com.elionaz.agenterm`).
  Homebrew: `brew install --cask elionaz/tap/panal`.

### Added

- **A Linux app (experimental).** Each release has an AppImage and a .deb for amd64 and arm64
  (WebKitGTK 4.1 from the system). Shortcuts use Ctrl+Shift where macOS uses ⌘ (Ctrl+letter stays
  the shell's; split down is Ctrl+Shift+E, moving a session Ctrl+Shift+PgUp/PgDn; Ctrl+Shift+C/V copy
  and paste, Ctrl-click opens links), and labels show the Linux keys. Notifications go through the
  desktop's notification service (D-Bus), from the app (a click opens the session) and from the
  daemon; the app checks for new versions and links to the download. CI now tests and packages on
  Ubuntu too.
- **Continue with another agent.** **⇢** on a session's row hands its work to a new session (any
  agent, the same one included) in the same folder or a new worktree from its current commit, with
  a summary you can edit: the prompts you typed (Claude Code), its branch, uncommitted files and
  commits, and the end of its terminal, secrets removed. Claude Code and codex get it as their first
  prompt. Or hand it to **an existing session** (preselected when another agent works in the
  same folder), which gets it as a message from you. The old session closes unless you keep it, and
  folds under the one that continues it in the sidebar (**⇠ name**). `panal handoff` does the
  same.
- **Stopped, not failed.** A session panal ended (stop, close, continue) reads *stopped* in grey
  instead of a red `exit 129`.
- **Move to a worktree** in the *Shared folder* notice of the Changes tab: the same, preset to the
  session's agent and a new worktree, so two agents stop editing the same folder.

### Fixed

- **Deliver no longer types over your unsent text.** The Messages tab's *Deliver* / *Remind again*
  refused nothing when the session's prompt had text typed and not sent: the "new messages" line
  joined it and its Enter sent both. It now says so and waits (automatic delivery already did).
- **Cursor CLI sessions keep their chat across a daemon restart** (an update, for example): they
  come back with `cursor-agent --continue` instead of a fresh chat.
- **The daemon log says who closed a session** (`session kill requested`, with the requesting
  process and, when another session asked, its id). Before, a closed session only showed its exit
  code, which looks the same as the agent quitting on a hangup.

## [0.12.0] - 2026-11-19

### Added

- **A browser of its own for every session.** Agents no longer drive your Chrome: each session gets
  an isolated Chrome (own profile, 1280×800 window, own DevTools port) that opens only when the
  agent needs it and closes with the session. Claude Code and codex get it as browser tools
  (`chrome-devtools-mcp` through `npx`, added for that invocation only) and are told to use it;
  any agent can run `agenterm browser` or use `$AGENTERM_BROWSER_URL`. A 🌐 in the sidebar shows
  it's open. *Settings → General* turns it off or makes it headless (`browser.*`).

- **Install agents from Settings.** A catalog agent that isn't installed has an **Install** button:
  it shows the exact command, runs it in a new terminal session of the current project (output and
  any password prompt in view) and rescans the agents when it succeeds.

- **Standing instructions for the agents, by topic.** *Settings → Instructions* keeps one Markdown
  file per topic (suggested: security, architecture, data management, git), each for every project
  or only some. A topic loads **always** (its text at the start of each session) or **on demand**
  (the session only gets its name and description, and reads it with `agenterm instructions show
  <topic>` when it applies). Claude Code gets them through its SessionStart hook (again after
  `/clear`, a resume or a compaction), codex as `developer_instructions`; the agents' configuration
  and the repository are left alone. The tab says which agents receive them and previews what a
  session gets; `agenterm instructions [list]` prints the same.

## [0.11.0] - 2026-11-19

### Added

- **All the pull requests of a session in Changes.** A session that switches branches in its
  worktree and opens a pull request for each now sees them listed (*Pull requests of this session*:
  number, title, state, checks); click one to see its comments or merge it.

### Changed

- **Messages between sessions arrive by themselves.** Automatic delivery is now on by default
  (`messages.auto_deliver`; an explicit `false` in settings.yaml stays off), and besides Claude it
  reaches agents that report the end of their turn (codex), telling them to run `agenterm msg read`.
  When a message still waits, the Messages tab says why (unsent text in its input, a heads-up
  rather than a reply, an agent that doesn't report its turn end, delivery off…), or that it was
  already told, with **Deliver now** (or **Remind again**) at hand. The sidebar's count of messages
  waiting for a session is no longer amber: it is that session's, not something for you.

### Fixed

- **Changes showed the worktree's first branch**, not the one the session had switched to: the
  header, the pull request block, *Merge into the base* and *Create pull request* now follow the
  branch the worktree is on (the header says where it started), as do the sidebar and title bar.

## [0.10.0] - 2026-11-19

### Added

- **See what each session may do unasked.** A session launched to auto-approve
  (`--dangerously-skip-permissions`, codex `--full-auto` / `-a never`, `--yolo`, Cursor `--force`…),
  to auto-edit or in plan mode shows it as a chip in the title bar, with a ⚠ on the sidebar row for
  auto-approve; the tooltips now show the full command line.
- **New worktrees come ready to work.** An `.agenterm.yaml` at the root of the repository lists
  files to copy from the main folder (`worktree.copy`: `.env`, local config…) and a command to run
  before the agent starts (`worktree.setup`: `npm install`…), shown in the session's terminal. A
  setup runs only once you trust it (the app shows the command; `agenterm spawn --trust-setup` /
  `--no-setup`), and again only if it changes. Without the file, the app offers to copy the `.env*`
  files git ignores, once or into a new `.agenterm.yaml`.
- **A port per session.** Every session gets `AGENTERM_PORT`, its own port (the lowest free one
  from 3000 in the project, kept when resumed). With `ports.base` in `.agenterm.yaml`, `PORT` (or
  the variables in `ports.env`) is set too and the sidebar shows it, so two agents' dev servers
  don't fight over 3000.
- **Pick which notifications you get.** Settings → Notifications has one switch per kind:
  approvals, questions, finished turns, errors and "looks stalled" (`notify.notify_on_approval`,
  `notify_on_question`, `notify_on_done`, `notify_on_error`, `notify_on_stall`), all on by default,
  with a link to how each one is detected. Approvals, questions and errors could not be turned off
  on their own before.

### Changed

- **README: "How it works"** explains that the daemon owns the terminals (no tmux), that sessions
  survive closing the app and restarts, where attention comes from, and that worktrees are plain
  git. **"Works with any agent CLI"** now leads the feature list.

### Fixed

- **The daemon could hang** when the worktree list, removing a worktree in use, or `agenterm stop`
  checked which sessions were alive just as one changed state: the same two locks taken in opposite
  orders as the message calls fixed in 0.8.1. Found by CI; a stress test now covers it.

## [0.9.0] - 2026-11-18

### Changed

- **Automatic delivery wakes a session only for your messages and replies.** A heads-up from another
  agent (one nobody asked for) no longer wakes an idle Claude session: it waits for its next turn.
  Agents were spending turns on each other's FYIs, and answering them woke the sender back. The
  introduction agents get at start also tells them not to send heads-ups to idle sessions.
- **Sidebar rows in two lines, and a resizable sidebar.** The first line has the session's name,
  its changes and its unread messages; the state word shows only when it needs you (attention,
  waiting, exited, suspended), the dot says the rest, and ⌘N only on the selected row. The second
  line has the branch (without `agent/`, cut in the middle so its end stays readable), the model
  and the timer. Drag the sidebar's right edge to make it 220–420 px wide (double-click: back to
  248); the width is remembered.
- **Shells have no turn timer** ("finished in 3s" meant whatever ran last).
- **A tidier Changes view.** The toolbar keeps *Create pull request* and *Merge* in sight and moves
  *Open in editor*, *Open in Finder*, *Copy branch* and *Remove worktree* to a **⋯** menu; it wraps
  instead of running off the edge. Without a pull request there's no more "No pull request yet"
  strip. Files show their name first, with the folder below; commits fold. The diff has its own
  header with the path and the unified / side-by-side switch, starts unified when the panel is
  narrow (until you pick one), and wraps long lines in the unified view. The title bar drops the
  folder path (it's in the name's tooltip) and shows the branch short.

### Fixed

- **Claude Code's status line showed up as activity** (an oh-my-claudecode HUD, for example) after
  a restart or before the first hook: with hooks, output no longer sets the activity line.

## [0.8.1] - 2026-11-18

### Fixed

- **The daemon could hang** when a message call (`agenterm msg …`, the Messages tab, Claude's
  hooks) came in just as a session changed state. Two locks were taken in opposite orders, so
  every session froze until the daemon was killed. Present since session messages (0.6.0).
- **Changes counted work that was already merged.** A worktree was compared with the local base
  branch, so pull requests merged on the host showed up as the branch's changes until someone
  pulled `main`, and a squash-merged branch kept all its changes forever. Now the branch is
  compared with the base's upstream (`origin/main`) when the local copy is behind it, the daemon
  fetches that branch in the background (at most every 5 minutes, never prompting), and a branch
  whose files are already in the base shows no changes. **Merge into the base** refuses a base
  that is behind its upstream instead of making a merge commit the remote never gets.

## [0.8.0] - 2026-11-18

### Added

- **Agent sessions in new pull requests.** *Create pull request* in Changes can append an *Agent
  sessions* section to the description: the agents that worked on the branch, their model and,
  for Claude Code, the prompts typed in each session, with secrets (API keys, tokens, private
  keys, `password=…`) replaced by `[redacted]`. On by default, with a preview; untick it to leave
  it out. Prompts go in code blocks, so their links and @mentions don't render or notify.
- **Hermes Agent** in the catalog (`hermes --cli`). It shows up in the **+** menu only when the
  `hermes` binary is installed and the profile stays enabled. The approval line
  `[o]nce | [s]ession` marks the session as waiting. After a daemon restart, resume appends
  `-c` (the latest session in that directory). `args`, `resume_args` and `enabled: false`
  change or hide it; agenterm does not write `~/.hermes`.
- **The notification permission in Settings → Notifications**: whether macOS allows agenterm's
  notifications, with **Ask macOS**, **Open System Settings** (on agenterm's entry) and **Send a
  test notification**, which shows one right away or says why it can't.

### Fixed

- **Screenshots dragged from the floating thumbnail onto a terminal** reach Claude Code again. macOS
  hands over a temporary file and deletes it as soon as the drag ends, so the typed path no longer
  existed and Claude Code dropped the image without a word (Cursor Agent, which reads the path
  later, seemed to work). agenterm now keeps the file the moment it is dropped, in
  `~/.agenterm/drops/` (kept for a day), and types that path. Files dropped from Finder are typed
  as before.
- **A pending approval no longer clears itself when you look at it.** Opening a session that waits
  for an approval or an answer marked it as seen, so after switching tabs nothing said it was still
  stuck. It now stays flagged until you type into it or the agent moves on; finished turns and
  errors are still cleared once seen.
- **Cursor CLI's approval menus** (*Run this command?*, ending in *Skip & tell the agent what to do
  instead*) mark the session as waiting and notify; it showed as idle.
- **`agenterm msg send all` skips shells.** They never read messages by themselves, so a broadcast
  stayed in their Messages tab for good. Name a shell to write to it.
- **A notification permission granted after launch now applies without restarting the app.** The
  app checked it only at startup, so after allowing agenterm in System Settings its notifications
  were still dropped until a relaunch.

## [0.7.0] - 2026-11-18

### Added

- **The model of each session** next to its name in the sidebar, the title bar and split panes
  (*Opus 5.5*). Claude Code reports it through agenterm's hooks (the payload, or the end of the
  session's transcript), so a `/model` change shows up by the next turn; other agents show it when
  their profile's command line names it (`--model`, `-m`, `-c model=`). See
  [docs/attention-and-activity.md](docs/attention-and-activity.md#model).
- **The branch of every session in the sidebar**: worktree sessions keep their blue branch chip, and
  sessions in the project folder now show that folder's current branch in grey (it is shared with
  the other sessions there), also in the title bar.
- **Automatic delivery of messages** (Settings → General, `messages.auto_deliver`, off by default):
  a Claude session idle at its prompt is told about new messages without the **Deliver** click, so
  a reply that arrives after its turn ended doesn't wait for you. Never over text typed without
  sending, never while it waits for an approval, at most 5 times per session until you act on it
  again, and 20 per project every 10 minutes. See [docs/messages.md](docs/messages.md#automatic-delivery).

### Changed

- **New agents start in their own worktree by default** (`git.default_mode: worktree`), so agents
  working in parallel never share a branch or step on each other's changes; **Same folder** is one
  click away in the **+** menu. Shells always start in the project folder. A `settings.yaml` that
  already says `same` keeps it (change it in **Settings → Git**), and the per-project choice made
  before this version is no longer remembered. `agenterm spawn` is unchanged (`--worktree`).

## [0.6.0] - 2026-11-18

### Added

- **Project badges**: each project in the sidebar shows a small badge with its initials on a color
  picked from its id, also next to the title and in the overview of all sessions. Click the badge
  (or right-click the project) to rename the project, pick one of eight colors or put an emoji in
  place of the initials; `agenterm project set <project> --name/--color/--icon` does the same from
  the CLI. Notifications of running sessions use the new name.
- **Messages between the sessions of a project**: agents write to each other with
  `agenterm msg send <id|name|all>`, see who else is working with `agenterm msg peers` and wait for
  one with `agenterm wait <id>`. Claude Code gets its messages by itself through agenterm's hooks
  (an introduction at start, then new messages at each step, and a turn that would end goes on
  when one arrives); other agents read them with `agenterm msg read`. The new **Messages** tab
  lists a session's messages, lets you write to it and, for an agent idle at its prompt, **Deliver**
  types one fixed line asking it to read them (never the message). The sidebar shows an envelope while
  messages wait. The daemon decides who sent each message from the calling process, messages never
  leave their project, and **Settings → General** turns it off (`messages.enabled`). See
  [docs/messages.md](docs/messages.md).

## [0.5.0] - 2026-11-17

### Added

- **Pull requests on GitHub and GitLab in Changes**, for worktrees and for the branch the main
  folder is on: state, checks and review decision, the comments (line comments select their file),
  merging on the host (with the repository's methods and *delete the branch on the host*), and
  creating one with a title and description suggested from the commits. It runs through your own
  `gh` / `glab` login (agenterm stores no tokens); without it Changes says how to set it up and
  keeps the push-and-open-the-page flow.
- **Several agents in one project**: when an agent is already working in the project folder, the
  **+** menu, ⌘N and split panes pick a new worktree for the next one (each agent gets its own
  branch and changes) and say which session is there; **Same folder** is still one click away. Sessions that
  do share the folder say so in the Changes tab and the **±N** tooltip, and `agenterm spawn` prints
  a note on stderr. README and [docs/worktrees.md](docs/worktrees.md#several-agents-in-one-project)
  explain what the folder's sessions share.

### Changed

- **Choosing something in the sidebar closes Settings** (a session, a project, a new session, the
  overview), as × does, instead of leaving Settings covering it.
- **The overview has its own row** at the top of the sidebar (**Overview ⌘0**, highlighted while
  open) instead of a ▦ glyph in the title bar that sat off its line and said nothing. The project
  rows' overview button gets the same drawn icon.
- **After an update the app restarts the old daemon on its own** when no agent is in the middle of
  a turn: the sessions are suspended and resumed, conversations included. While an agent is
  working it still asks, with **Restart now**.

## [0.4.3] - 2026-11-17

### Added

- **Drop files on a terminal** to type their paths, escaped like Terminal.app does. Claude Code
  turns dropped images into attachments.

### Fixed

- Sessions resumed after a daemon restart (e.g. **Restart now**) no longer stay frozen in the
  app: their terminal kept the old screen and dropped every key, because the daemon told it the
  session had exited. The daemon now asks attached clients to reattach, and the app reattaches
  any terminal whose session came back with a new process.
- Shells no longer get junk like `11;rgb:0f0f/1414/2020` or `1R` typed at the prompt after the
  app reattaches: xterm answered terminal queries left in the replayed scrollback (by tools
  like `gh`) after input had already reopened. Input now waits until the replay is parsed.

### Changed

- The Homebrew cask declares `auto_updates true`: the app updates itself, so a plain
  `brew upgrade` leaves it alone. `brew upgrade --cask agenterm` (or `--greedy`) still upgrades it.

## [0.4.2] - 2026-11-17

### Changed

- **Homebrew installs update from the app**, like downloaded ones: the banner's **Update**
  installs and relaunches instead of copying `brew upgrade --cask agenterm` (which still works).
  Coming from 0.4.1 or earlier, run `brew upgrade --cask agenterm` one last time.

## [0.4.1] - 2026-11-16

### Added

- Five new terminal themes named after albums: *Is This It*, *Funeral*, *Silent Alarm* and *Z*
  (dark) and *Hot Fuss* (light).

### Changed

- Every terminal theme is now named after an album, and Settings shows only the album title.
  Solarized, Dracula, Gruvbox and Nord are gone; in `settings.yaml` their names keep working and
  pick the closest new palette: `solarized-dark` → `z`, `solarized-light` → `hot-fuss`,
  `dracula` → `funeral`, `gruvbox-dark` → `is-this-it`, `nord` → `silent-alarm`.

### Fixed

- In the light themes *It Still Moves* and *Alphabetical*, text in white or bright white was
  nearly invisible on the cream background. They're now readable grays, and bright black (dim
  text) is a darker gray so it still looks different from bright white.

## [0.4.0] - 2026-11-16

**Upgrade note:** 0.4.0 writes your settings, profiles and session files in a versioned format.
Going back to 0.3.x afterwards needs converting them back: see
[docs/compatibility.md](docs/compatibility.md#going-back-to-an-older-version).

### Added

- **Reorder by drag & drop**: drag projects in the sidebar, and sessions within their project
  (or move the selected one with ⌘⇧↑ / ⌘⇧↓). The order is kept by the daemon, so the CLI
  (`agenterm ls`, `project list`), ⌘1…⌘9 and restored sessions follow it.
- **Terminal themes named after indie albums**: *Turn On the Bright Lights* (Interpol, the new
  default), *Room on Fire* (The Strokes), *It Still Moves* (My Morning Jacket) and *Alphabetical*
  (Phoenix), with palettes taken from their covers; Settings shows the artist and year. They
  replace agenterm Dark and agenterm Light: `agenterm-dark` and `agenterm-light` in
  `settings.yaml` keep working as `bright-lights` and `alphabetical`.
- **Welcome screen** on first run (while there are no projects): the agent CLIs found (with
  Rescan), notification permission (**Allow notifications**, or **Open System Settings** if it was
  denied), whether the `agenterm` command is on your `PATH` (with the command to link the CLI that
  ships in the app), and **+ Add your first project**.
- README: how to **uninstall** (Homebrew and by hand), and what to check in `~/.agenterm/worktrees`
  before deleting your data.
- [docs/compatibility.md](docs/compatibility.md): what stays stable between versions (CLI,
  `AGENTERM_*` variables, configuration files, hooks) and how formats and the protocol are versioned.

### Changed

- **Versioned file formats**: `settings.yaml` and `profiles.yaml` get a `version` key
  (`profiles.yaml` becomes `version` + `profiles`), and `projects.json`, `worktrees.json` and
  `sessions.json` a `{"version": 1, …}` envelope. Older files are still read and get the version on
  their next save. A file written by a newer agenterm is refused with a clear error and never
  overwritten. **Going back to 0.3.x** after this needs converting the files back: see
  [docs/compatibility.md](docs/compatibility.md#going-back-to-an-older-version).
- The daemon reports its **protocol version** in `daemon.ping`. A command an older daemon doesn't
  know fails with a message that says to restart it, and the app says when the daemon is newer than
  itself instead of offering to restart (which would downgrade it).
- When the daemon can't start, the CLI and the app show why (for example, a file written by a newer
  agenterm) instead of only pointing at `daemon.log`.

### Fixed

- **Homebrew installs** can check for a new version from **Settings → General → Updates → Check
  now**, and check by themselves every 6 hours instead of once a day: a release published after
  you opened agenterm could go unnoticed for a day.

## [0.3.1] - 2026-11-16

### Fixed

- **⇧Enter** in the terminal inserts a new line in the agent's prompt (Claude Code, Codex…)
  instead of sending it. It sends a line feed (Ctrl-J); in a shell it still runs the command.

### Changed

- Development: the frontend has Vitest unit tests (`npm test`, run by CI), and the GitHub Actions
  workflows use actions that run on Node 24.

## [0.3.0] - 2026-11-16

### Added

- **Clickable URLs** in the terminal: ⌘-click opens a URL in the browser, both plain-text URLs
  and OSC 8 hyperlinks (`gh`, `ls --hyperlink`…). Only http and https; a plain click still selects.
- **Create pull request** for worktree sessions, in the Changes view and as
  `agenterm worktree pr [--no-open] <id>`: pushes the branch (`git push -u`, non-interactive, never
  forced) to the remote git would push to (`pushRemote`, `pushDefault`, upstream, `origin` or the
  only remote) and opens the GitHub compare page or the GitLab new merge request page. Other hosts
  get the push only. It doesn't need `gh`.
- After a successful **Merge into base**, the Changes view offers to remove the worktree and its
  branch.
- Credits in **About agenterm** (with the version) and a new *About* group in **Settings → General**
  with links to the author's GitHub profile and the repository.
- **Update banner**: when a new version is found, the window says so with **Update** (or
  **Restart to update** once it's downloaded; the daemon and its sessions keep running) and
  **Later**, which hides it for that version until it is downloaded. **Settings → General →
  Updates** shows it too. Scheduled checks use Sparkle's gentle reminders instead of popping its
  window while you work. Homebrew installs check the appcast daily and offer to copy
  `brew upgrade --cask agenterm`.

### Fixed

- Release notes in the update window: **bold**, links and `code` that wrap across lines of the
  changelog are now formatted too.

## [0.2.1] - 2026-11-16

### Fixed

- The release notes shown in the in-app update window now render Markdown links and *italics*
  (they appeared as raw `[text](url)` and `*text*`), and nothing inside `code` is formatted.

## [0.2.0] - 2026-11-16

### Added

- **In-app updates** with [Sparkle 2](https://sparkle-project.org): a daily background check,
  **Check for Updates…** in the app menu and an *Updates* section in **Settings → General**
  (version, automatic checks and downloads, "Check now"). Updates are EdDSA-signed and notarized.
  Homebrew installs keep updating with `brew upgrade --cask agenterm` (the app detects them and
  turns its updater off).
- After an update, a banner offers to **restart the background daemon** when it's still the
  previous version. The sessions running then are suspended and resumed whatever
  `sessions.restore` says (sessions already suspended stay so), the new daemon starts only once the
  old one has fully exited, and it asks first when agents are working. `daemon.ping` now reports
  the daemon's version.
- Release tooling: Sparkle is embedded and signed inside-out, and releases publish a signed
  `appcast.xml` (new optional `SPARKLE_PRIVATE_ED_KEY` secret and `SPARKLE_PUBLIC_ED_KEY`
  variable). Pre-release tags (`vX.Y.Z-suffix`) become GitHub pre-releases, not offered in-app nor
  to Homebrew, and, once in-app updates are on, a release without `appcast.xml` is not marked
  *Latest*.

### Fixed

- A second copy of the app with another bundle id, or started with its own `AGENTERM_HOME`, no
  longer hands off to the already open window and quits: the single-instance lock is now per
  bundle id and home.

## [0.1.1] - 2026-11-16

### Changed

- **No more Script Editor notifications by default.** When native notifications can't be used (the
  daemon isn't running from the `.app`, or notifications aren't allowed), they are no longer sent
  through AppleScript, which macOS attributes to Script Editor (and clicking one opened Script
  Editor). They are dropped and `daemon.log` says why, once. The new `notify.fallback: osascript`
  setting (**Settings → Notifications → Fallback via AppleScript**) brings the old behaviour back;
  the default is `none`.
- The CLI bundled in the app (`agenterm.app/Contents/Helpers/agenterm`, what the Homebrew cask puts
  on your `PATH`) now starts the daemon as the app's executable — on auto-start, with
  `agenterm daemon --detach` and in the foreground — so it gets native agenterm notifications and
  their clicks open the app. A CLI installed outside the bundle behaves as before.

### Fixed

- Test and demo instances can no longer pop up real notifications: `AGENTERM_NOTIFY=off` disables
  every desktop notification of the app and the daemon, whatever `settings.yaml` says, and
  `go test` never posts one (a daemon configured without a notifier now posts nothing instead of
  using osascript).

## [0.1.0] - 2026-11-16

First public release: a macOS desktop app (universal: Apple Silicon and Intel, macOS 13+) plus the
`agenterm` CLI and daemon.

### Added

- **Projects and sessions sidebar**: each project is a folder and each session a terminal
  (xterm.js) running an agent or a shell; sessions can be renamed (double-click or
  `agenterm rename`).
- **Agent catalog** with detection of the installed CLIs (Claude Code, codex, opencode, Gemini,
  Cursor, Copilot, aider, Amp, goose, Qwen, Crush, Kiro, shell), plus your own profiles and variants
  in `profiles.yaml`, editable from **Settings**.
- **Sessions outlive the app**: a daemon owns the PTYs and keeps the scrollback; the app and the CLI
  share it. Sessions are persisted: after a daemon restart they come back suspended with their
  scrollback and resume with one click (Claude Code and codex continue the same conversation).
- **Attention detection** (approvals, questions, finished turns, errors) through agent hooks and
  terminal signals, with native macOS notifications, a Dock badge and sidebar markers.
- **Live activity**: what each agent is doing, turn timers, a "stalled?" warning, progress bars
  (OSC 9;4) and a grid overview (⌘0).
- **Per-session git worktrees** with a **Changes** tab: diff, merge into the base branch and safe
  removal; also from the CLI (`agenterm diff`, `agenterm worktree …`).
- **Split panes** (⌘D / ⌘⇧D) with draggable dividers, kept per project.
- **Terminal search** (⌘F) and **appearance settings**: terminal themes, font, size, line height,
  cursor, and a light, dark or system app appearance.
- **English and Spanish** UI, following the macOS preferred languages or the one picked in
  **Settings → General**.
- `agenterm version` / `--version`.
- Release tooling: signed and notarized builds (when the credentials are configured), `.dmg` and
  `.zip` downloads, CLI archives for macOS and Linux, and a Homebrew cask
  (`brew install --cask elionaz/tap/agenterm`).

[Unreleased]: https://github.com/elionaz/panal/compare/v1.18.0...HEAD
[1.18.0]: https://github.com/elionaz/panal/compare/v1.17.0...v1.18.0
[1.17.0]: https://github.com/elionaz/panal/compare/v1.16.1...v1.17.0
[1.16.1]: https://github.com/elionaz/panal/compare/v1.16.0...v1.16.1
[1.16.0]: https://github.com/elionaz/panal/compare/v1.15.0...v1.16.0
[1.15.0]: https://github.com/elionaz/panal/compare/v1.14.0...v1.15.0
[1.14.0]: https://github.com/elionaz/panal/compare/v1.13.0...v1.14.0
[1.13.0]: https://github.com/elionaz/panal/compare/v1.12.0...v1.13.0
[1.12.0]: https://github.com/elionaz/panal/compare/v1.11.0...v1.12.0
[1.11.0]: https://github.com/elionaz/panal/compare/v1.10.0...v1.11.0
[1.10.0]: https://github.com/elionaz/panal/compare/v1.9.0...v1.10.0
[1.9.0]: https://github.com/elionaz/panal/compare/v1.8.0...v1.9.0
[1.8.0]: https://github.com/elionaz/panal/compare/v1.7.0...v1.8.0
[1.7.0]: https://github.com/elionaz/panal/compare/v1.6.0...v1.7.0
[1.6.0]: https://github.com/elionaz/panal/compare/v1.5.0...v1.6.0
[1.5.0]: https://github.com/elionaz/panal/compare/v1.4.1...v1.5.0
[1.4.1]: https://github.com/elionaz/panal/compare/v1.4.0...v1.4.1
[1.4.0]: https://github.com/elionaz/panal/compare/v1.3.0...v1.4.0
[1.3.0]: https://github.com/elionaz/panal/compare/v1.2.0...v1.3.0
[1.2.0]: https://github.com/elionaz/panal/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/elionaz/panal/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/elionaz/panal/compare/v0.16.1...v1.0.0
[0.16.1]: https://github.com/elionaz/panal/compare/v0.16.0...v0.16.1
[0.16.0]: https://github.com/elionaz/panal/compare/v0.15.1...v0.16.0
[0.15.1]: https://github.com/elionaz/panal/compare/v0.15.0...v0.15.1
[0.15.0]: https://github.com/elionaz/panal/compare/v0.14.0...v0.15.0
[0.14.0]: https://github.com/elionaz/panal/compare/v0.13.1...v0.14.0
[0.13.1]: https://github.com/elionaz/panal/compare/v0.13.0...v0.13.1
[0.13.0]: https://github.com/elionaz/panal/compare/v0.12.0...v0.13.0
[0.12.0]: https://github.com/elionaz/panal/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/elionaz/panal/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/elionaz/panal/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/elionaz/panal/compare/v0.8.1...v0.9.0
[0.8.1]: https://github.com/elionaz/panal/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/elionaz/panal/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/elionaz/panal/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/elionaz/panal/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/elionaz/panal/compare/v0.4.3...v0.5.0
[0.4.3]: https://github.com/elionaz/panal/compare/v0.4.2...v0.4.3
[0.4.2]: https://github.com/elionaz/panal/compare/v0.4.1...v0.4.2
[0.4.1]: https://github.com/elionaz/panal/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/elionaz/panal/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/elionaz/panal/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/elionaz/panal/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/elionaz/panal/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/elionaz/panal/compare/v0.1.1...v0.2.0
[0.1.1]: https://github.com/elionaz/panal/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/elionaz/panal/releases/tag/v0.1.0
