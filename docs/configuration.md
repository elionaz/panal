# Configuration

**English** · [Español](es/configuration.md)

## Paths

| | default | with `PANAL_HOME=/x` |
|---|---|---|
| daemon socket, pid and log | `~/.panal/{d.sock,d.pid,daemon.log}` | `/x/…` |
| profiles, projects and settings | `~/.config/panal/{profiles.yaml,projects.json,settings.yaml}` | `/x/…` |
| standing instructions for the agents (one file per topic) | `~/.config/panal/instructions/<topic>.md` | `/x/instructions/…` |
| each session's own browser profile | `~/.panal/browsers/<sessionId>/` | `/x/browsers/…` |
| generated hook files | `~/.panal/hooks/` | `/x/hooks/` |
| session worktrees | `~/.panal/worktrees/<project>-<projectId>/<sessionId>/` (or `git.worktree_dir`) | `/x/worktrees/…` |
| worktree registry | `~/.panal/worktrees.json` | `/x/worktrees.json` |
| sessions to restore and their scrollback | `~/.panal/sessions.json`, `~/.panal/scrollback/<id>.log` | `/x/…` |
| messages between sessions | `~/.panal/messages.json` | `/x/messages.json` |
| pull request reviews and the learnings reviewers proposed | `~/.panal/{reviews.json,learnings.json}` | `/x/…` |
| each agent's newest plan usage | `~/.panal/usage-plans.json` | `/x/usage-plans.json` |
| past sessions | `~/.panal/history/<id>.{json,txt}` | `/x/history/…` |

- Directories are created with `0700` permissions and the socket with `0600`.
- On macOS a unix socket path is limited to about 104 bytes: if you use `PANAL_HOME`, keep it
  short (`/tmp/agt`, not a long temporary folder under `/var/folders/…`).
- `profiles.yaml` and `settings.yaml` are optional. When the app (or an RPC) saves them, the write
  is atomic and leaves the previous version in `<file>.bak`.

## Agents: catalog and detection

panal ships a catalog of known agent CLIs. An agent counts as **installed** if its binary is
found in the daemon's `PATH` or in your login shell's (`$SHELL -l -i -c`); that lookup is cached for
5 minutes. `panal profiles scan` or the rescan button in **Settings → Agents** refreshes it.

**Installing from the app**: a catalog agent that isn't installed has an **Install** button in
**Settings → Agents**. It shows the exact command first (several are `curl … | bash`), then runs it in
a new terminal session of the current project, in your login shell, so you see its output and can
type a password if it asks; the shell stays open afterwards. A successful install rescans the agents.
Only the catalog's own commands are run (the first one of each hint; the alternatives are shown as
text), never a value from `profiles.yaml`.

| id | agent | command | status | hooks | notes |
|---|---|---|---|---|---|
| `claude` | Claude Code | `claude` | `hooks` | `claude` | |
| `codex` | Codex CLI | `codex` | `heuristic` | `codex` | `notify` only reports the end of a turn, so "working" is decided by the heuristic |
| `opencode` | opencode | `opencode` | `hooks` | `opencode` | a plugin reports every turn (start, end, failure), approvals and questions; needs opencode 2 |
| `gemini` | Gemini CLI | `gemini` | `heuristic` | `gemini` | no hook for a failed or cancelled turn, so the heuristic brings those back to idle |
| `cursor-agent` | Cursor CLI | `cursor-agent` | `heuristic` | `cursor` | the CLI runs no turn-end hook from plugins; attention patterns `Run this command\?` and `Skip & tell the agent what to do instead` (its approval menus) |
| `copilot` | GitHub Copilot CLI | `copilot` | `heuristic` | | |
| `aider` | Aider | `aider` | `heuristic` | | attention pattern `\(Y\)es/\(N\)o` |
| `amp` | Amp | `amp` | `heuristic` | | |
| `goose` | goose | `goose session` | `heuristic` | | |
| `qwen` | Qwen Code | `qwen` | `heuristic` | | |
| `crush` | Crush | `crush` | `heuristic` | | |
| `kiro` | Kiro CLI | `kiro-cli chat` | `heuristic` | | binary name not verified |
| `hermes` | Hermes Agent | `hermes --cli` | `hooks` | `hermes` | once you connect it ([Hermes Agent](#hermes-agent)), its hooks report every turn, approvals, questions and context; until then the heuristic and the attention pattern `\[o\]nce\s+\|\s+\[s\]ession`. Resume by session id (`--resume <id>`), else `-c` (latest session in that directory). Only launches when `hermes` is installed and the profile is enabled; `args` / `resume_args` are overridable |
| `shell` | Shell | `$SHELL` (or `/bin/sh`) | `heuristic` | | always available |

- **status** (`status`): `hooks` = state is decided by explicit events (hooks / `notify`) and the
  heuristic is only used until the first event; `heuristic` = output → working, a few seconds
  without output → idle. See [attention-and-activity.md](attention-and-activity.md).
- **hooks** (`setup_hooks`): the integration panal sets up when launching the agent.
- Agents that aren't installed (or are disabled) don't appear in the **+** menu or on ⌘N; they do
  appear in **Settings**, with the install command and a link.

## `profiles.yaml`

A `version` key (the [file format](compatibility.md#file-formats)) and a `profiles:` list (files
from before 0.4.0 are just the list, and are still read). Each entry has a required, unique `id` and is **layered over** the catalog:

| field | |
|---|---|
| `id` | identifier (letters, digits, `.`, `_`, `-`) |
| `name` | display name |
| `extends` | id of the profile it inherits from (custom profiles only) |
| `enabled` | `false` hides it from the menus; `true` by default (not inherited) |
| `order` | explicit position (lowest first); without it, the position in the list counts |
| `cmd` | command; `$VARIABLES` are expanded |
| `args` | list of arguments |
| `env` | `KEY: value` map (values also expand `$VARIABLES`) |
| `status` | `hooks` or `heuristic` |
| `setup_hooks` | `claude`, `codex`, `gemini`, `opencode`, `cursor`, `hermes` or `none` |
| `idle_seconds` | seconds without output before going idle (overrides the daemon's value, 3 s) |
| `attention_patterns` | regular expressions (Go syntax) over recent output with ANSI stripped; a match marks the session as waiting for your reply |
| `resume_args` | arguments appended (after `args`) when a session of this profile is resumed after a daemon restart and there is no agent session id to resume; e.g. `["--continue"]`. The catalog sets it for opencode and Cursor CLI (`--continue`) and Hermes (`-c`): the project's last session. claude, codex, gemini, opencode, Cursor CLI and Hermes resume by id (with their integration) and only use it as a fallback. Not shown in the app's editor (saving from the app keeps it) |
| `model_flag` | the flag that passes a chosen model, e.g. `--model` or `-m` (`none`: the agent takes no model). The catalog sets it for Claude Code, Gemini CLI, Cursor CLI, Copilot CLI, Aider and Qwen Code (`--model`) and codex and Hermes (`-m`); opencode gets the model in its inline config instead. Without it, no model can be chosen. Not shown in the app's editor (saving from the app keeps it) |
| `models_cmd` | arguments to `cmd` that print the agent's models, one per line as `id` or `id - Name` (headers and lines with spaces are skipped); e.g. `[models]`. The catalog uses `opencode models` and `cursor-agent models`, codex's own models cache (`$CODEX_HOME/models_cache.json`) and Claude Code's aliases (`fable`, `opus`, `sonnet`, `haiku`). Without a list the model is typed. Not shown in the app's editor |

### Models

The model picker (a new session's **+** → agent → *Model*, and the pull request reviewer) asks the
agent itself for its models when it opens, run directly (no shell) with a 10-second limit, and
keeps the answer 10 minutes (↻, or `panal models --refresh <profile>`, asks again). New models
show up without updating panal. The first option is always the agent's default: no flag at all. A
model is one argument: it can't start with `-`, hold spaces or control characters, or be longer
than 200 characters. The chosen model goes on the command line after `args` (`--model sonnet`)
and is asked for again when the session is resumed.

### Merge rules

- **Entry with a catalog agent's id**: changes only the fields you set; the rest (including
  `setup_hooks`) is inherited. An empty or omitted field inherits; `setup_hooks: none` disables the
  integration; `args: []` clears the inherited arguments. A catalog entry can't use `extends`.
- **New id without `extends`**: a custom profile; `cmd` is required.
- **New id with `extends: <id>`**: a variant. It inherits everything from the already-resolved
  parent (your changes included) and its own fields are applied on top; `args`, `env` and
  `attention_patterns` **replace** the parent's (they aren't merged). A variant's default name is
  its id.
- **Order**: file entries first, by `order` or by position; then the catalog agents the file
  doesn't mention, in catalog order. The first enabled, installed one is what ⌘N launches. An entry
  with just `- id: x` pins a catalog agent's position.
- **Errors**: an error in one entry (invalid regex, unknown or cyclic `extends`, missing `cmd`,
  unknown `setup_hooks`…) only disables that entry; it shows up in `panal profiles` and in
  **Settings**. Structural errors (invalid YAML, empty or duplicate id) invalidate the whole file:
  commands that read it fail until you fix it.

```yaml
version: 1
profiles:
  - id: claude-yolo           # variant
    name: Claude (no permissions)
    extends: claude
    args: ["--dangerously-skip-permissions"]
  - id: claude
    env: {CLAUDE_CODE_USE_BEDROCK: "1"}
  - id: gemini
    enabled: false
  - id: mine                  # custom profile
    cmd: $HOME/bin/my-agent
    args: []
    env: {}
    status: heuristic         # hooks | heuristic
    setup_hooks: none         # claude | codex | gemini | opencode | cursor | hermes | none
    idle_seconds: 3
    attention_patterns:
      - '\(y/n\)'
```

### Editing from the app

**Settings → Agents** (⌘,, the ⚙ in the sidebar or the **panal** app menu) lets you enable and
disable agents, reorder them (drag or ▲▼), edit them (name, command, arguments, `KEY=value`
environment, status mode, hook integration, idle seconds and attention patterns), duplicate one as a
variant, add a custom agent, delete custom profiles, reset modified catalog agents and rescan.

When the app saves (RPC `profile.save`, `profile.delete`, `profile.reorder`), the file is rewritten
in **canonical form**: one entry per profile in menu order, only with the fields that differ from
what's inherited (unchanged catalog agents become `- id: x`) and without `order`. **Comments are not
preserved.** The file is re-read on every `spawn` and every listing, so you can also edit it by
hand.

## `settings.yaml`

Every key is optional; missing ones take the default value.

| key | default | |
|---|---|---|
| `ui.language` | `auto` | app language: `auto`, `en` or `es` (see [Language](#language)) |
| `ui.appearance` | `system` | the app's colors (sidebar, title bars, Settings): `system` follows macOS light/dark, or `dark` / `light`. Terminals keep their own `terminal.theme` |
| `ui.suggest_commands` | `true` | the shell commands of an agent's last reply, above its terminal, to paste into a shell session (see [attention-and-activity.md](attention-and-activity.md#commands-to-run)) |
| `terminal.font_family` | `"SF Mono", Menlo, Monaco, monospace` | a CSS font-family list; the first installed font is used. Empty: the default |
| `terminal.font_size` | `13` | points, clamped to 8–32. ⌘= / ⌘- / ⌘⌥0 change it (and save it) from anywhere in the app |
| `terminal.line_height` | `1.15` | a multiple of the font size, 1.0–2.0 |
| `terminal.cursor_style` | `block` | `block`, `bar` or `underline` |
| `terminal.theme` | `bright-lights` | built-in palette, each named after an album. Dark: `bright-lights` (*Turn On the Bright Lights*), `room-on-fire` (*Room on Fire*), `is-this-it` (*Is This It*), `funeral` (*Funeral*), `silent-alarm` (*Silent Alarm*), `z` (*Z*). Light: `it-still-moves` (*It Still Moves*), `alphabetical` (*Alphabetical*), `hot-fuss` (*Hot Fuss*). Retired names still work and pick the closest palette: `panal-dark` → `bright-lights`, `panal-light` → `alphabetical`, `solarized-dark` → `z`, `solarized-light` → `hot-fuss`, `dracula` → `funeral`, `gruvbox-dark` → `is-this-it`, `nord` → `silent-alarm`. Unknown names fall back to `bright-lights` |
| `notify.enabled` | `true` | notifications (from the app and the daemon) |
| `notify.sound` | `true` | sound, only for approvals and questions |
| `notify.notify_on_approval` | `true` | notify when an agent asks for an approval |
| `notify.notify_on_question` | `true` | notify when an agent asks you something |
| `notify.notify_on_done` | `true` | notify when an agent finishes its turn |
| `notify.notify_on_error` | `true` | notify when a turn fails |
| `notify.notify_on_stall` | `true` | low-key notice when a turn looks stalled |
| `notify.fallback` | `none` | when native notifications can't be used (no `.app` bundle, no permission): `none` doesn't show them (`daemon.log` says why, once) and `osascript` sends them through AppleScript, which macOS shows as *Script Editor* (clicking opens Script Editor, not panal). `PANAL_NOTIFY=off` in the environment disables all notifications regardless. See [attention-and-activity.md](attention-and-activity.md#while-the-app-is-closed) |
| `activity.stall_seconds` | `180` | seconds without output or events before marking "stalled?"; `0` disables it |
| `git.editor` | `""` | for "Open in editor": a command on the `PATH` (`code`, `cursor -n`, `zed`), an absolute path or the name of a macOS app (`Visual Studio Code`, `Cursor.app`). Empty: `code` if it's on the `PATH`, otherwise Finder |
| `git.worktree_dir` | `""` | where to create worktrees (absolute path or `~/…`). Empty: `~/.panal/worktrees` (or `$PANAL_HOME/worktrees`) |
| `git.default_mode` | `worktree` | `worktree` or `same`: where the **+** menu (and ⌘N) starts a new agent in a project where you haven't chosen yet. Shells always start in the project folder. Before 0.7.0 the default was `same`; a file that says `same` keeps it |
| `sessions.restore` | `ask` | what a starting daemon does with the sessions that were live when the previous one stopped: `ask` (keep them `suspended` until you resume or discard them), `always` (resume them right away) or `never` (discard them). See [architecture.md](architecture.md#persistence-and-resume) |
| `messages.enabled` | `true` | messages between the sessions of a project (`panal msg`): when off, sending is refused and agent hooks hand nothing over. See [messages.md](messages.md) |
| `messages.auto_deliver` | `true` | the messages mode of projects that haven't chosen one (each project switches with the ⇄ / ⏸ button in the sidebar or `panal project set --messages`): `true` is automatic (a message reaches its session as soon as it can take it, waking it when idle, never over text typed without sending, at most 5 times per session until you act on it again and 20 per project every 10 minutes), `false` is manual (messages wait for you to deliver them). See [messages.md](messages.md#automatic-or-manual-per-project) |
| `browser.enabled` | `true` | each session gets its own isolated Chrome; see [Browser for agents](#browser-for-agents) |
| `mcp.enabled` | `true` | agent sessions get panal's MCP server (peers, messages, wait, status, history); see [mcp.md](mcp.md) |
| `browser.headless` | `true` | run those browsers without a window (you watch them in the session's **Browser** tab) |
| `browser.path` | `""` | a Chrome-compatible executable; empty: Google Chrome, Chromium, Microsoft Edge or Brave, whichever is installed |
| `history.enabled` | `true` | keep ended agent sessions, searchable; see [Past sessions](#past-sessions) |
| `history.keep` | `300` | how many ended sessions are kept (1–5000); the oldest go first |
| `usage.enabled` | `true` | Claude Code sessions report their context, cost and plan limits through a status line panal adds (yours still runs), and codex sessions their plan limits; see [Usage and plan limits](#usage-and-plan-limits) |
| `usage.context_guard` | `off` | what panal does when a session's context passes `usage.context_threshold`: `off`, `warn` (a notification) or `compact` (`/compact` into a Claude Code session once its turn ends); see [Looking after the context](#looking-after-the-context) |
| `usage.context_threshold` | `75` | how full a session's context gets (percent, 30 to 95) before the context guard acts |
| `review.auto` | `false` | another agent reviews each open pull request of the agent sessions by itself, and again after each push; see [worktrees.md](worktrees.md#automatic-reviews) |
| `review.agent` | `""` | the reviewer's profile; empty: the session's own agent |
| `review.model` | `""` | the reviewer agent's model ([models](#models)); empty: the agent's default. It goes with `review.agent`: a project with an agent of its own uses that agent's default unless it sets a model too |
| `review.rounds` | `3` | automatic reviews per pull request (1–10) |
| `review.merge` | `false` | merge a pull request the reviewer approved once its checks pass |
| `review.learnings` | `approve` | the lessons reviewers propose: `approve` (you decide), `auto` (kept at once) or `off` |
| `review.fix` | `off` | changes asked for on a pull request no session works on: `off`, `ask` (a Fix button) or `auto` (a new session makes them; see [worktrees.md](worktrees.md#fixing-pull-requests-no-session-works-on)) |
| `review.fix_agent` | `""` | the profile that makes them; empty: the agent that worked on the pull request |
| `review.block` | `false` | the verdict is a commit status (`panal/review`) and panal merges only what the reviewer approved at the latest commit (see [worktrees.md](worktrees.md#blocking-merges-without-the-reviewers-approval)) |

```yaml
version: 1
ui:
  language: auto
  appearance: system
  suggest_commands: true
notify:
  enabled: true
  sound: true
  notify_on_approval: true
  notify_on_question: true
  notify_on_done: true
  notify_on_error: true
  notify_on_stall: true
  fallback: none
activity:
  stall_seconds: 180
git:
  editor: ""
  worktree_dir: ""
  default_mode: worktree
sessions:
  restore: ask
messages:
  enabled: true
  auto_deliver: true
terminal:
  font_family: '"SF Mono", Menlo, Monaco, monospace'
  font_size: 13
  line_height: 1.15
  cursor_style: block
  theme: bright-lights
```

When it's read:

- `notify.*` is re-read on every notification (in the app and in the daemon).
- `activity.stall_seconds` is read when each session is launched: it affects new sessions.
- `git.worktree_dir` is read when each worktree is created (and when listing a project's worktrees).
- `git.editor` is read on every "Open in editor".
- `sessions.restore` is read when the daemon starts.
- `messages.enabled` is read on every message sent and every hook that could deliver one;
  `messages.auto_deliver` whenever a message arrives or a session goes idle.
- `ui.appearance` and `terminal.*` are read by the app when it loads (and when Settings opens);
  changes made in the app apply at once to every open terminal. A hand edit applies on the next
  reload of the window.

**Settings → Notifications** edits the `notify.*` keys and `activity.stall_seconds` (RPC
`settings.save`). Saving edits the file in place: unknown keys and comments **are preserved**, and
fields a client doesn't send keep their value. If the file can't be parsed, the defaults are used
(and this is logged); saving replaces it.

**Settings → Git** edits `git.editor`, `git.worktree_dir` and `git.default_mode`. **Settings →
General** edits `ui.language`, `sessions.restore`, `messages.enabled`, `messages.auto_deliver`, `browser.enabled`, `browser.headless`, `mcp.enabled`, `usage.enabled`, `usage.context_guard`, `usage.context_threshold` and `history.enabled` (saved right away). **Settings →
Appearance** edits `ui.appearance` and `terminal.*`, with a live preview; changes apply to the open
terminals at once and are saved right away.

### Language

`ui.language` sets the app language:

- `auto` (default): the first of English/Spanish found in the macOS preferred languages, then in
  `LC_ALL` / `LC_MESSAGES` / `LANG` (`C`/`POSIX` are skipped); otherwise English;
- `en`: English;
- `es`: Spanish.

You can pick it in **Settings → General**; it localizes the app UI, its menu and notifications. CLI
output and daemon/RPC error messages are always in English; user-facing refusals carry stable error
codes so the app can show them in its language. Any other value is treated as `auto`.


### Hermes Agent

Hermes only reads hooks from its own `config.yaml` (`$HERMES_HOME/config.yaml`, by default
`~/.hermes/config.yaml`), so unlike the other agents its integration is not set up per launch: you
connect it once, in **Settings → Agents → Hermes Agent → Connect to panal** or with
`panal hermes connect`. That adds an entry to six of Hermes's hook events (`pre_llm_call`,
`pre_tool_call`, `post_api_request`, `on_human_input_request`, `on_human_input_resolved`,
`on_session_end`), each running `<panal> notify --from-hook hermes`, and panal's variables to
`terminal.client_env_passthrough`:

```yaml
terminal:
  client_env_passthrough: [PANAL_SESSION, PANAL_SESSION_PROOF, PANAL_SOCK, PANAL_HOME]
hooks:
  pre_tool_call:
    - command: "/Applications/panal.app/Contents/MacOS/panal notify --from-hook hermes"
      timeout: 5
```

- Only those lines change: your own hooks and the rest of the file (comments, blank lines) stay as
  they are. The first change to an existing file leaves a copy next to it,
  `config.yaml.panal-backup`.
- Hermes runs all its sessions in one background process (its gateway), started by the first one.
  Its hooks run there, so they can't tell which panal session they belong to by their environment:
  panal finds the session from the payload's Hermes session id, through the folder Hermes recorded
  for it in its `state.db` (read with the `sqlite3` command, read-only), and remembers the id.
  Without `sqlite3` only resumed sessions (whose id panal already knows) report. A Hermes session
  outside panal matches none and its hooks change nothing.
- The tools Hermes runs (its terminal) also run in the gateway. `client_env_passthrough` hands them
  the session's `PANAL_SESSION` and `PANAL_SESSION_PROOF`, a secret per session that proves to the
  daemon that a `panal msg send` from a Hermes tool comes from that session (see
  [Messages › Security](messages.md#security)).
- Hermes asks you to approve each hook the first time it sees it (in `hermes --cli`) and remembers
  it in `shell-hooks-allowlist.json`. panal never approves them for you.
- If panal moves (another path for the app), the hooks point to the old one: the agent's row in
  Settings says they are out of date (**Update**), `panal hermes status` too.
- **Disconnect** (or `panal hermes disconnect`) removes panal's entries, the event lists they leave
  empty and panal's names in `client_env_passthrough`.
- Connected with panal 1.4, Settings shows the hooks as out of date: **Update** adds the
  `client_env_passthrough` names.
- Only the default profile's file: a Hermes profile (`hermes -p <name>`) reads its own
  `config.yaml`, which panal leaves alone.

Connected, a Hermes session shows when it works, what tool it runs, when it waits for an approval,
a `clarify` question or a sudo password, when the turn ends (done, interrupted or failed), its model
and its context. Its session id lets a restart resume it with `--resume <id>`. Hermes doesn't get
the standing instructions nor panal's MCP server.

### Grok Bot

Grok Bot runs commands on your Mac with its local tools, so it can drive panal's CLI: see your
projects, agents and sessions, and hand coding work to your own agents (Claude Code, codex,
opencode…), which use your own plans.

**Setting it up, once:** in **Settings → Agents → Grok Bot**, *Copy the instruction* and send it to
Grok Bot. It runs `panal grokbot skill` and saves the output as a personal skill in its store (it
syncs to every machine it runs on). *Show the skill* shows what it learns. Nothing is written to
Grok Bot's files.

**What it can do:** panal knows a request comes from Grok Bot when the `panal` command runs under
its app (`Grok Bot`, `Grok Bot Helper`). From there it may:

- read: `panal project list|profiles|ls --json`, `tail`, `diff`, `wait`, `history`;
- ask for an agent with a task: `panal spawn --worktree --prompt "…" <project> <agent>`. **Nothing
  starts until you approve it**: the app shows who asks, the agent, the project, where (folder or
  new worktree) and the task, with a notification if the window isn't in front. Without an answer
  the request expires in 10 minutes. `panal launch` lists and answers them from a terminal. Grok Bot
  can't trust a repository's worktree setup, and can't start shells. In the projects you tick under
  **Settings → Agents → Grok Bot → Approve by itself in** (or `panal project set <project>
  --auto-approve-bots on`), a launch in a **new worktree** starts without asking, up to 3 of Grok
  Bot's sessions running in that project; past that, or in the project folder, it asks as usual.
  panal tells you each time with a notification. Grok Bot can't change this setting;
- nothing else: closing sessions, messages, merges, pushes, pull requests, worktrees and settings are
  refused (`bot_forbidden`).

Sessions it started show a **Grok Bot** tag in the sidebar. This check keeps Grok Bot to what you
allow; it is not a security boundary against software already running as you.

## Standing instructions for the agents

**Settings → Instructions** holds instructions that panal hands the agents it launches when each
session starts, organized in topics: security, architecture, data management, git, or any other.
Use them for your own rules ("never force-push", "use pnpm", "for browser tests use the panal
browser, not my Chrome"); instructions your team shares belong in the repository's `AGENTS.md` /
`CLAUDE.md`.

Each topic is a Markdown file in `~/.config/panal/instructions/<topic>.md`, private (`0600`) and
outside the repository, with a front matter you can also edit by hand:

```markdown
---
title: Git
description: Branches, commits, pull requests and merges
load: on_demand      # or always
projects: all        # or [<projectId>, …]
enabled: true
order: 40
---

- Work on a feature branch, never on main.
- Never force-push.
```

A file without front matter loads always, in every project.

- **Load.** An `always` topic goes in full into the session at start. An `on_demand` topic only
  shows its name and description there; the agent runs `panal instructions show <topic>` to read
  it when the work touches it (like a skill), so long topics don't take context in every session.
- **Projects.** A topic applies to every project or only to the ones it lists (in the app: *only
  some*); projects removed since are ignored.
- **Limits.** 16 KiB per topic; at most 32 KiB of `always` text per session (past that, the
  remaining topics are listed to read on demand). The tab shows the size of what a session gets
  and warns past 8 KiB.
- **Preview.** The tab shows the exact text a session of a project receives;
  `panal instructions [<project>]` prints it too, `panal instructions list` lists the topics.
- **Claude Code** (`setup_hooks: claude`) gets them in its `SessionStart` hook, so again after
  `/clear`, a resume or a compaction; also with `messages.enabled: false`.
- **codex** (`setup_hooks: codex`) gets them as `-c developer_instructions=…` for that invocation.
  If your `~/.codex/config.toml` (or `$CODEX_HOME/config.toml`) sets `developer_instructions`
  itself, panal leaves it alone and codex sessions don't get these (the tab says so).
- **Gemini CLI** (`setup_hooks: gemini`) gets them in its `SessionStart` hook (start, resume,
  `/clear`), in folders Gemini trusts.
- **opencode** (`setup_hooks: opencode`) gets them as an instructions file
  (`hooks/instructions/<project>.md`) listed in its per-session configuration.
- **Cursor CLI** (`setup_hooks: cursor`) gets them in its `sessionStart` hook, when a chat starts
  (a resumed chat already has them).
- Other agents have no way to receive them without editing their files, which panal never does;
  the tab lists them.

Changes apply to sessions started after saving.

**Learnings from reviews.** A project whose reviewer proposes learnings gets a topic panal keeps
itself, `learnings-<projectId>` (*Learnings from reviews*): `always`, only for that project, made of
the learnings you accepted. Manage its lines in **Settings → Agents → Pull request reviewer** or with
`panal learnings` (see [Learnings](worktrees.md#learnings)), not by editing the file: panal rewrites
it when they change. Turning it off or moving it here is kept.

## Past sessions

When an agent session ends (it exits, you stop it, or you discard it while suspended), panal keeps
it in `~/.panal/history/` (`<id>.json` and `<id>.txt`, readable only by you):

- its name, agent, model, project, folder, branches and when it started and ended;
- the prompts you typed, for agents with a readable transcript (Claude Code today);
- its terminal text as plain text (colors and cursor movement removed), the last 512 KB.

Before anything is written, what looks like a secret (API keys, tokens, private keys,
`password=…`) is replaced with `[redacted]`. Shells are not kept, nor are sessions a stopping
daemon suspends (they aren't over). `history.keep` (300) is how many are kept: the oldest go
first. `history.enabled: false` stops keeping new ones (the existing ones stay until you delete
them or the folder).

The clock in the sidebar (⌘⇧F; Linux: Ctrl+Shift+H) opens **Past sessions**: search as you type
(every word must appear in the session), in the current project or in all of them, read a session
with its prompts and text, **Resume** it or **Delete** it. **Resume** opens a new session of the
same agent in the same folder that continues its conversation (`claude --resume <id>`,
`codex resume <id>`); it's offered when the agent reported its conversation id and the project,
profile and folder still exist. From the CLI: [`panal history`](cli.md#panal-history---project-p--n-n-words).

## Browser for agents

Agents test web apps, open pages and take screenshots. Left alone they drive your own Chrome: they
move and resize its window, open tabs among yours and see your logins. panal gives each session
**its own Chrome** instead:

- its own profile in `~/.panal/browsers/<sessionId>/` (none of your tabs, cookies, extensions or
  logins), a fixed page size (1280×800) and its own DevTools port on `127.0.0.1`, from 9222;
- it **opens only when the agent needs it** and closes when the session exits; the profile is
  deleted when the session is removed (logins made there last as long as the session);
- **Claude Code** and **codex** sessions get it as browser tools: the
  [`chrome-devtools-mcp`](https://github.com/ChromeDevTools/chrome-devtools-mcp) MCP server (run
  with `npx`, pinned to one version, usage statistics and CrUX lookups off), added for that
  invocation only (`--mcp-config` / `-c mcp_servers…`): their own configuration is left alone. It
  launches the session's Chrome on its first tool call;
- every session gets `PANAL_BROWSER_URL` (`http://127.0.0.1:<port>`), and `panal browser`
  starts that Chrome and prints the URL, for any agent or tool (Playwright's `connectOverCDP`,
  Puppeteer's `connect({browserURL})`);
- the instructions handed to Claude Code and codex (see
  [Standing instructions](#standing-instructions-for-the-agents)) tell them to use it and never your
  Chrome;
- a 🌐 in the session's row shows its browser is open; click it to copy the URL, ⌥-click to close it;
- while it's open, the session's **Browser** tab shows it live: its tabs (the one the agent last opened or
  navigated is shown; click another to watch it), the page's address and a button to close it. It only
  shows: the agent drives the browser, your clicks don't reach the page.

It needs a Chrome-compatible browser (Google Chrome, Chromium, Microsoft Edge, Brave or
`browser.path`) and, for the browser tools, Node.js (`npx`); **Settings → General** shows what was
found. Turn it off with `browser.enabled: false`; by default it runs without a window (you watch it in the Browser tab); `browser.headless: false` also gives it its own window.

An agent that uses a browser extension (such as Claude in Chrome) still reaches your Chrome through
it: panal cannot stop that, it only gives the agent a better browser and tells it to use it.

## Usage and plan limits

Claude Code hands its status line command the session's cost, how full its context is and, on the
Pro and Max plans, how much of the plan's **5-hour** and **weekly** windows is used and when each
starts over. panal reads that, so you see it without running `/usage`:

- the bottom of the sidebar shows one line, `Used` and then each agent's mark with how much of its
  plan is used, for example `✳ 59%  ⌀ 63%`: of its two windows, the one closest to its limit, amber
  from 75 %, red from 90 %. Hover an agent for both windows and when each starts over, and `Used`
  for what the open sessions cost so far (`Sessions: $58.24 (estimated)`). It comes from the newest
  report of that agent, kept by the daemon (`usage-plans.json`) after its last session is gone and
  across restarts; a window that already started over is no longer shown. **⟳** reads it again:
  codex's from its files (no model is asked, no quota spent); Claude's comes with its sessions'
  status line, so it shows the last one reported;
- each session's row shows `◔ 42% · $12.30`: how full its context is and its cost so far
  (estimated by Claude Code at list price, not what your plan charges);
- `panal usage` prints the same: each account's limits and each session's context and cost
  (`--refresh`: like ⟳).

How it works: a session panal starts gets a status line (`<panal> notify --statusline`, in the
same `--settings` as the hooks) that reports the usage to the daemon and then **runs your own
status line command** with the same input, so what you see in Claude Code doesn't change. Yours is
taken from the session's project (`.claude/settings.local.json`, `.claude/settings.json`) or from
`~/.claude/settings.json` (`$CLAUDE_CONFIG_DIR`); the `padding` and `refreshInterval` of the one in
`~/.claude/settings.json` are carried over. Nothing is sent anywhere else and no model is called. Claude Code runs the status line
after each reply, so the numbers update as the session works. The last ones are kept with the
session (`sessions.json`), so after a daemon restart they show again before the next report; a
session resumed without its conversation keeps only the plan windows.

**codex** reports its plan limits too (on ChatGPT plans): when a turn ends, its notify hook reads
the newest `token_count` event in the conversation's file
(`$CODEX_HOME/sessions/…/rollout-…-<thread>.jsonl`, `~/.codex` by default) and panal shows them as
`Codex 5h … wk …` (the shorter window, 5 hours, and the longer, weekly). A plan with other windows
shows their length: the free plan has a single 30-day one, `Codex 30d …`. A codex session that
starts (or is resumed) shows the account's limits right away, from the newest of those files of the
last week, whichever conversation wrote it. codex hands over no cost or context this way, so its
sessions show no `ctx`.

**opencode** reports what its sessions cost: panal's plugin adds up the cost of each step
(`session.step.ended`, its subagents' included), as opencode prices it for the provider and model,
and the session's row shows it (`$0.42`). opencode has no plan limits to show, so it has no bars,
only its cost (in its row and in the sessions' total), and only with a model that charges. After a
daemon restart the row keeps the last cost until the resumed session's first step, which starts the
count over.

**Hermes Agent** (connected) reports how full its context is after each request to the model
(`post_api_request`: the request's input tokens over the model's context length), shown as the
session's `ctx`. Hermes hands its hooks no cost.

Not measured: other agents (Gemini CLI, Cursor and the rest don't write this anywhere panal can
read), and usage outside panal's sessions only shows up once a session reports again.
Turn it off with `usage.enabled: false` (or in **Settings → General**); it applies to sessions
started afterwards.

### Looking after the context

A long conversation fills the agent's context window, and an agent near the limit works worse;
Claude Code compacts it by itself only close to the limit, often in the middle of the work.
**Settings → General → Look after each session's context** (`usage.context_guard`) acts earlier,
when a session's context passes `usage.context_threshold` (75% unless set):

- `warn`: a notification, once each time the context passes the threshold (in the window: no
  badge, no sound).
- `compact`: panal types `/compact` (with what to keep: the task, the decisions and why, the
  current state, what is left) into a **Claude Code** session once its turn ends. It holds back
  the way automatic message delivery does: only idle at its prompt, never while it waits for an
  approval or an answer, never over text you have typed and not sent, never right after typing,
  and after the messages waiting for the session. Once per crossing: the context has to fall
  below the threshold again first. Agents panal can't compact (Hermes) get the notification
  instead.

Whatever compacted it (panal, `/compact` or Claude's own compaction), a Claude conversation gets
back, with its standing instructions, **what panal knows of the session**: the task as you first
asked it and your latest prompt, its folder and branch (uncommitted files, commits ahead), and
its pull request with panal's review (the changes asked for, or the approval). This needs no
setting.

## Moving your configuration to another computer

To set up panal the same way on two computers, export the configuration to a file on one and
import it on the other: **Settings → Export / import**, or from the terminal:

```sh
panal config export -o panal-config.json      # without -o: to stdout
panal config import panal-config.json         # shows what changes, asks merge or replace, applies
```

Carry the file however you like (AirDrop, a synced folder, a USB stick). It is JSON
(`version: 1`). panal's own credentials stay out of it, but your agents' entries go as they are,
`env` and `args` included: **if you put an API key or a token there, it is in the file in clear
text**, so treat the file as you would that key (don't commit it or share it).

### What goes in the file

| in the file | not in the file |
|---|---|
| `settings.yaml`, except what belongs to the machine: `browser.path`, and `git.worktree_dir` unless it starts with `~` | sessions, their scrollback, worktrees, past sessions, messages between sessions |
| your `profiles.yaml` entries (not the catalog: each computer detects its own agents) | `trust.json`, `session.key`, plan usage (`usage-plans.json`), pull request reviews |
| the standing instructions (`instructions/*.md`, with their order and the projects they apply to) | Grok Bot and Hermes Agent: their setup and credentials stay on each computer |
| each project's name, color, icon, messages mode and reviewer settings, its place in the list, its `origin` remote and its folder relative to your home | |
| the reviewer's learnings (pending, approved and rejected), per project | |

Paths under your home are written as `~/…`, so they work when the other computer's user has
another name.

### How projects are found on the other computer

Projects are folders, and the same repository can live in another folder on the other computer.
For each project in the file, in this order:

1. the folder you picked for it (**Choose folder…** in the import window, or
   `--path <name|id>=<folder>`);
2. a project already in panal whose `origin` remote is the same repository (`https`, `ssh` and
   `git@host:` URLs of one repository count as the same);
3. the same folder relative to your home (`~/Dev/app`), if it is a git repository with that
   remote: it is added to panal;
4. otherwise it is listed as **not found**, and its settings and learnings are not applied. Pick
   its folder and import again, or clone it first.

Each project has its own id on each computer. Import translates the file's ids into this
computer's, so the instructions limited to some projects and the learnings land on the right
ones. An instruction limited to some projects keeps those found; one limited only to projects not
found is imported turned off.

### Merge or replace

Before applying anything, import shows what each part would add, change and remove, and asks how
to apply the file:

- **Merge** (the default): what the file has replaces the same thing here (setting by setting,
  agent by agent, instruction by instruction, learning by learning); what only this computer has
  stays.
- **Replace**: settings, agents, instructions and the learnings of the projects found become
  exactly the file's. What belongs to this machine (`browser.path`, a `git.worktree_dir` outside
  `~`) stays.

Neither removes projects from the list: projects only this computer has stay, and removing one is
up to you.

`panal config import` asks merge or replace on a terminal; `--mode merge|replace` answers it,
`--dry-run` only shows the changes, and `--yes` applies without asking.

### Backup

Before writing, import copies `settings.yaml`, `profiles.yaml`, `projects.json`, `instructions/`
and `learnings.json` to `~/.config/panal/backups/import-<date>/` (with `PANAL_HOME=/x`:
`/x/backups/…`). To go back, quit panal and copy them back. Open windows pick up an import at once.
