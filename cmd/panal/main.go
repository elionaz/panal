// Command panal is the daemon and CLI client for panal.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/daemoncmd"
	"github.com/elionaz/panal/internal/notifycmd"
	"github.com/elionaz/panal/internal/paths"
	"github.com/elionaz/panal/internal/profile"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/settings"
	"github.com/elionaz/panal/internal/version"
)

const usage = `panal - workspace daemon for coding agents

Usage:
  panal daemon [--detach]          run the daemon (foreground unless --detach)
  panal stop [--force]             stop the daemon; refuses while sessions are alive
                                      unless --force (which kills them)
  panal project add <dir> [--name N]
  panal project clone <owner/repo|url> [dir] [--name N]
  panal project new <name> [dir] [--github [--public]]
  panal project list [--json]
  panal project rm <id>
  panal project set <id|name> [--name N] [--color C|auto] [--icon E|none]
                [--messages auto|manual|default]
                                      messages between its sessions: by themselves (auto)
                                      or delivered by you (manual)
  panal profiles [--json]          list agent profiles (catalog + profiles.yaml)
  panal profiles scan              re-detect installed agents and list them
  panal models [--refresh] [--json] <profileId>
                                      the models the agent offers, asked to the agent itself
  panal spawn [--cols C --rows R] [--worktree [--branch B] [--base X] [--trust-setup|--no-setup]
                | --in-worktree ID] [--prompt TEXT | --prompt-file F|-] [--model M] [--json]
                <projectId|name> <profileId>
                                      --worktree: new git worktree + branch for the session
                                      (set up from the repository's .panal.yaml)
                                      --prompt: the agent's first task
                                      --model: the agent's model (default: the agent's own)
  panal diff [--stat] <sessionId|worktreeId>   changes (worktree: vs its base)
  panal worktrees <projectId|name> list panal worktrees (live / exited / orphan)
  panal worktree rm [--force] [--delete-branch] [--dry-run] [--trust-teardown|--no-teardown] <id>
  panal worktree rm --merged [--dry-run] [--trust-teardown|--no-teardown] <projectId|name>
                                      remove the orphaned worktrees already merged, with
                                      their branches (never forced); .panal.yaml's
                                      worktree.teardown runs in each first, once trusted
  panal worktree merge <id>        merge its branch into the base (main folder must be
                                      clean and on the base branch)
  panal worktree pr [--no-open] <id>   push its branch and open the pull request page
                                      (GitHub / GitLab; prints the URL)
  panal worktree open [--finder] <id>
  panal ls [--json]                list sessions (with activity line and timers)
  panal tail [-n N] <sessionId>    last N lines of output as plain text (default 8)
  panal attach <sessionId>         attach (detach with Ctrl-\)
  panal kill <sessionId>           kill a session (again to forget an exited one)
  panal rename <sessionId> <name>  name a session (--reset: back to the profile's name)
  panal resume <sessionId>|--all   respawn sessions suspended by a daemon restart
                                      (agents continue their conversation when they can)
  panal discard <sessionId>|--all  forget suspended sessions (and their scrollback)
  panal history [--project P] [-n N] [words…]   search ended agent sessions
  panal history show [--text] <id> | rm <id> | resume <id>
                                      read one, delete it, or reopen its conversation
  panal notify [--session ID] [--state S] [--kind K] [--message M] [--activity A]
                                      report state/attention (from agent hooks)
  panal notify --from-hook claude|codex   read a hook payload (stdin / last arg)
  panal ack <sessionId>            mark a session's attention as seen
  panal usage [--refresh]          what the agents reported of their usage: plan limits
                                      (Claude's 5-hour and weekly windows), context and cost;
                                      --refresh reads codex's files again first
  panal hermes connect|disconnect|status
                                   add / remove panal's hooks in Hermes Agent's config.yaml
                                      (Hermes asks to approve them the first time)
  panal msg peers                  the other sessions of this project (inside a session)
  panal msg send <to> <text…>      message a session of this project (id, name or all)
  panal msg read                   your new messages from other sessions
  panal msg list [--pending]       message history
  panal wait <sessionId> [--timeout 30m]   until it is idle, waiting for input or exited
  panal instructions [<project>]   the standing instructions its sessions receive at start
                                      (inside a session: its project; none: the all-project ones)
  panal instructions list [<project>]   the instruction topics
  panal instructions show <topic>  one topic's text (for topics that load on demand)
  panal handoff [--worktree] [--keep] [--note FILE|-] <sessionId> <profile>
                                      continue a session's work with another agent (a summary as
                                      its first prompt); closes the session unless --keep
  panal handoff --into <targetId> <sessionId>   hand it to a live session instead
  panal handoff --print <sessionId>   the summary it would hand over
  panal browser [open|url|close|status|mcp] [--session ID]
                                      the session's own isolated Chrome (open: start it, print
                                      its DevTools URL; mcp: the browser MCP server bound to it)
  panal mcp                        panal's MCP server on stdio (what agent sessions get):
                                      peers, msg_send, msg_read, wait, session_status, history
  panal review start [--agent P] [--model M] <sessionId>   another agent reviews the session's pull
                                      request in a worktree of its own
  panal review submit --verdict approve|changes --summary TEXT [--finding T]... [--learning T]...
                                      a reviewer's verdict (inside its session)
  panal review list [--json] [project]   the latest reviews
  panal review fix [--agent P] <project> <number>   a new session makes the changes the
                                      reviewer asked for on a pull request no session works on
  panal review require <project>     GitHub requires panal/review to merge into the project's
                                      default branch (adds it to its protection's checks)
  panal review defaults [--auto on|off] [--agent P|session] [--model M|default] [--rounds N]
                [--merge on|off] [--learnings approve|auto|off] [--fix off|ask|auto]
                [--fix-agent P|author] [--block on|off]   the reviewer's general settings (projects follow them
                                      unless they set their own)
  panal role list [--json] <project>   the project's roles (.panal.yaml), whether trusted, their runs
  panal role trust <project>       trust the roles now in the project's .panal.yaml (they run)
  panal role retry <project> <number> <role>   run a role again on a pull request where it gave up
  panal role done --summary TEXT [--learning T]... [--topic git|code]
                                      a role's last step (inside the session doing it)
  panal learnings [list] [--all] [--json] [project]   lessons reviewers proposed (pending ones;
                                      --all: every state)
  panal learnings accept [--text T] <id> | reject <id> | rm <id>
  panal launch [list] [--json]     sessions an outside bot (Grok Bot) asked for, waiting
                                      for your approval (also in the app)
  panal launch approve|reject <id>
  panal grokbot skill              the skill that teaches Grok Bot to use panal (print)
  panal grokbot install-prompt     what to tell Grok Bot once so it saves that skill
  panal config export [-o FILE]    the configuration to carry to another computer (settings,
                                      agents, instructions, projects, learnings; stdout without -o)
  panal config import [--mode merge|replace] [--path <project>=<dir>]... [--dry-run] [--yes] FILE
                                      shows what changes, asks merge or replace, applies (with a backup)
  panal version                    print the version and commit (also --version)

Environment:
  PANAL_HOME     single dir overriding ~/.panal and ~/.config/panal
  PANAL_NOTIFY   off: no desktop notifications from the daemon (for test instances)
  PANAL_SESSION  default session for notify (set inside sessions)
  PANAL_SOCK     daemon socket (set inside sessions); ignored when PANAL_HOME is set
`

func main() {
	paths.ApplyLegacyEnv()
	warnLegacyName(os.Args[0], os.Args[1:])
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "panal:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errors.New("missing command")
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case daemoncmd.Name:
		return daemoncmd.Run(rest)
	case notifycmd.Name:
		return notifycmd.Run(rest, os.Stdin, os.Stdout, os.Stderr)
	case "help", "-h", "--help":
		fmt.Print(usage)
		return nil
	case "version", "--version":
		fmt.Println("panal", version.String())
		return nil
	case "grokbot":
		return cmdGrokBot(rest)
	}

	c, err := newClient(true)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	switch cmd {
	case "stop":
		return cmdStop(ctx, rest)
	case "project":
		return cmdProject(ctx, c, rest)
	case "models":
		return cmdModels(ctx, c, rest)
	case "profiles":
		return cmdProfiles(ctx, c, rest)
	case "spawn":
		return cmdSpawn(ctx, c, rest)
	case "ls":
		return cmdLs(ctx, c, rest)
	case "launch", "launches":
		return cmdLaunch(ctx, c, rest)
	case "usage":
		return cmdUsage(ctx, c, rest)
	case "config":
		return cmdConfig(ctx, c, rest)
	case "hermes":
		return cmdHermes(ctx, c, rest)
	case "diff":
		return cmdDiff(ctx, c, rest)
	case "history":
		return cmdHistory(ctx, c, rest)
	case "worktrees":
		if len(rest) != 1 {
			return errors.New("usage: panal worktrees <projectId|name>")
		}
		return cmdWorktrees(ctx, c, rest[0])
	case "worktree":
		return cmdWorktree(ctx, c, rest)
	case "tail":
		fs := flag.NewFlagSet("tail", flag.ContinueOnError)
		n := fs.Int("n", 8, "lines")
		if err := parseInterspersed(fs, rest); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: panal tail [-n N] <sessionId>")
		}
		lines, err := c.Tail(ctx, fs.Arg(0), *n)
		if err != nil {
			return err
		}
		for _, l := range lines {
			fmt.Println(l)
		}
		return nil
	case "attach":
		if len(rest) != 1 {
			return errors.New("usage: panal attach <sessionId>")
		}
		return attach(ctx, c, rest[0])
	case "ack":
		if len(rest) != 1 {
			return errors.New("usage: panal ack <sessionId>")
		}
		info, err := c.Ack(ctx, rest[0])
		if err != nil {
			return err
		}
		fmt.Printf("%s %s\n", info.ID, info.State)
		return nil
	case "rename":
		id, name, err := parseRename(rest)
		if err != nil {
			return err
		}
		info, err := c.Rename(ctx, id, name)
		if err != nil {
			return err
		}
		fmt.Printf("%s %s\n", info.ID, displayName(info))
		return nil
	case "resume", "discard":
		return cmdSuspended(ctx, c, cmd, rest)
	case "msg":
		return cmdMsg(ctx, c, rest)
	case "wait":
		return cmdWait(ctx, c, rest)
	case "instructions":
		return cmdInstructions(ctx, c, rest)
	case "browser":
		return cmdBrowser(ctx, c, rest)
	case "mcp":
		return cmdMcp(ctx, c, rest)
	case "handoff":
		return cmdHandoff(ctx, c, rest)
	case "review":
		return cmdReview(ctx, c, rest)
	case "learnings", "learning":
		return cmdLearnings(ctx, c, rest)
	case "role", "roles":
		return cmdRole(ctx, c, rest)
	case "kill":
		if len(rest) != 1 {
			return errors.New("usage: panal kill <sessionId>")
		}
		info, err := c.Kill(ctx, rest[0])
		if err != nil {
			return err
		}
		fmt.Printf("%s %s%s\n", info.ID, info.State, exitSuffix(info))
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("unknown command %q", cmd)
}

// newClient builds a client; with autoStart the daemon is launched on demand.
func newClient(autoStart bool) (*client.Client, error) {
	sock, fromSession, err := client.ResolveSocket()
	if err != nil {
		return nil, err
	}
	c := client.New(sock)
	// Inside a session (only $PANAL_SOCK) the daemon is the session's own:
	// never start another one.
	if autoStart && !fromSession {
		c.AutoStart = func(ctx context.Context) error {
			p, err := paths.Default()
			if err != nil {
				return err
			}
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			// The CLI inside panal.app starts the daemon as the app, so
			// it gets native notifications and their clicks.
			return client.StartDaemon(ctx, client.DaemonExecutable(exe), p)
		}
	}
	return c, nil
}

func cmdStop(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("stop", flag.ContinueOnError)
	force := fs.Bool("force", false, "also kill live sessions")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("usage: panal stop [--force]")
	}
	c, err := newClient(false)
	if err != nil {
		return err
	}
	// The daemon enforces the live-session check (and logs who asked).
	if err := c.Shutdown(ctx, *force); err != nil {
		return err
	}
	// Wait for the socket to go away so callers can rely on a clean state.
	deadline := time.Now().Add(10 * time.Second)
	for c.Ping(ctx) == nil {
		if time.Now().After(deadline) {
			return errors.New("daemon still running after shutdown request")
		}
		time.Sleep(50 * time.Millisecond)
	}
	fmt.Println("daemon stopped")
	return nil
}

func cmdProject(ctx context.Context, c *client.Client, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: panal project add|list|rm|set")
	}
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("project add", flag.ContinueOnError)
		name := fs.String("name", "", "display name (defaults to folder name)")
		if err := parseInterspersed(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New("usage: panal project add <dir> [--name N]")
		}
		// Resolve relative paths here: the daemon's cwd is not the caller's.
		dir, err := filepath.Abs(fs.Arg(0))
		if err != nil {
			return err
		}
		p, err := c.ProjectAdd(ctx, dir, *name)
		if err != nil {
			return err
		}
		fmt.Printf("%s\t%s\t%s\n", p.ID, p.Name, p.Path)
		return nil
	case "clone":
		fs := flag.NewFlagSet("project clone", flag.ContinueOnError)
		name := fs.String("name", "", "display name (defaults to the repository name)")
		if err := parseInterspersed(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 || fs.NArg() > 2 {
			return errors.New("usage: panal project clone <owner/repo|url> [dir] [--name N]")
		}
		// The repository goes in dir/<its name>; dir defaults to here.
		dir, err := filepath.Abs(cmp.Or(fs.Arg(1), "."))
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "cloning %s into %s…\n", fs.Arg(0), dir)
		p, err := c.ProjectClone(ctx, protocol.ProjectCloneParams{Repo: fs.Arg(0), Dir: dir, Name: *name})
		if err != nil {
			return err
		}
		fmt.Printf("%s\t%s\t%s\n", p.ID, p.Name, p.Path)
		return nil
	case "new", "create":
		fs := flag.NewFlagSet("project new", flag.ContinueOnError)
		gh := fs.Bool("github", false, "also create the repository on GitHub (gh), as origin, and push")
		public := fs.Bool("public", false, "with --github: a public repository (private by default)")
		if err := parseInterspersed(fs, args[1:]); err != nil {
			return err
		}
		if fs.NArg() < 1 || fs.NArg() > 2 {
			return errors.New("usage: panal project new <name> [dir] [--github [--public]]")
		}
		dir, err := filepath.Abs(cmp.Or(fs.Arg(1), "."))
		if err != nil {
			return err
		}
		r, err := c.ProjectCreate(ctx, protocol.ProjectCreateParams{Name: fs.Arg(0), Dir: dir, GitHub: *gh, Public: *public})
		if err != nil {
			return err
		}
		fmt.Printf("%s\t%s\t%s\n", r.Project.ID, r.Project.Name, r.Project.Path)
		if r.GitHubURL != "" {
			fmt.Fprintln(os.Stderr, "GitHub:", r.GitHubURL)
		}
		if r.GitHubError != "" {
			return fmt.Errorf("the project is made, but not its GitHub repository: %s", r.GitHubError)
		}
		return nil
	case "list", "ls":
		_, asJSON := takeFlag(args[1:], "--json")
		ps, err := c.ProjectList(ctx)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(ps)
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tNAME\tPATH\tADDED")
		for _, p := range ps {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", p.ID, p.Name, p.Path, p.AddedAt.Local().Format(time.DateTime))
		}
		return w.Flush()
	case "rm", "remove":
		if len(args) != 2 {
			return errors.New("usage: panal project rm <id>")
		}
		return c.ProjectRemove(ctx, args[1])
	case "set":
		return cmdProjectSet(ctx, c, args[1:])
	}
	return fmt.Errorf("unknown project subcommand %q", args[0])
}

const projectSetUsage = "usage: panal project set <id|name> [--name N] [--color C|auto] [--icon E|none] [--messages auto|manual|default] [--auto-approve-bots on|off] [--review auto|off|default] [--review-agent P|session|default] [--review-model M|default] [--review-merge on|off|default] [--review-rounds N|default] [--learnings approve|auto|off|default] [--review-fix off|ask|auto|default] [--review-fix-agent P|author|default] [--review-block on|off|default]"

// cmdProjectSet renames a project or changes its sidebar badge.
func cmdProjectSet(ctx context.Context, c *client.Client, args []string) error {
	fs := flag.NewFlagSet("project set", flag.ContinueOnError)
	name := fs.String("name", "", "new display name")
	color := fs.String("color", "", "badge color: "+strings.Join(project.Colors, ", ")+", or auto")
	icon := fs.String("icon", "", "an emoji shown instead of the initials, or none")
	messages := fs.String("messages", "", "messages between its sessions: auto, manual or default (Settings)")
	autoBots := fs.String("auto-approve-bots", "", "on: outside bots (Grok Bot) start agents in new worktrees without asking; off: they ask")
	// Each reviewer flag also takes "default": back to the general setting
	// (panal review defaults).
	review := fs.String("review", "", "auto: another agent reviews each pull request of its sessions (and after each push); off: only when asked; default")
	reviewAgent := fs.String("review-agent", "", "the reviewer's profile, session (the session's own agent) or default")
	reviewModel := fs.String("review-model", "", "the reviewer's model (panal models <profile> lists them), agent (the agent's own) or default")
	reviewMerge := fs.String("review-merge", "", "on: merge a pull request the reviewer approved once its checks pass; off; default")
	reviewBlock := fs.String("review-block", "", "on: the verdict is a commit status (panal/review) and panal merges only what the reviewer approved; off; default")
	learnings := fs.String("learnings", "", "lessons reviewers propose: approve (you decide), auto (kept at once), off or default")
	reviewRounds := fs.String("review-rounds", "", fmt.Sprintf("automatic reviews per pull request (1-%d) or default", project.MaxReviewRounds))
	reviewFix := fs.String("review-fix", "", "changes asked for on a pull request no session works on: off, ask (a Fix button), auto (a new session makes them) or default")
	reviewFixAgent := fs.String("review-fix-agent", "", "the profile that makes them, author (the pull request's own agent) or default")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New(projectSetUsage)
	}
	params := protocol.ProjectUpdateParams{}
	var visitErr error
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "name":
			params.Name = name
		case "color":
			v := autoNone(*color, "auto")
			params.Color = &v
		case "icon":
			v := autoNone(*icon, "none")
			params.Icon = &v
		case "messages":
			params.Messages = messages
		case "auto-approve-bots":
			on, err := onOff(*autoBots)
			if err != nil {
				visitErr = err
			}
			params.AutoApproveBots = &on
		case "review", "review-agent", "review-model", "review-merge", "review-rounds", "learnings", "review-fix", "review-fix-agent", "review-block":
			field := map[string]string{"review": project.ReviewFieldAuto, "review-agent": project.ReviewFieldAgent, "review-model": project.ReviewFieldModel,
				"review-merge": project.ReviewFieldMerge, "review-rounds": project.ReviewFieldRounds, "learnings": project.ReviewFieldLearnings,
				"review-fix": project.ReviewFieldFix, "review-fix-agent": project.ReviewFieldFixAgent, "review-block": project.ReviewFieldBlock}[f.Name]
			if strings.TrimSpace(f.Value.String()) == "default" {
				params.ReviewReset = append(params.ReviewReset, field)
				return
			}
			switch f.Name {
			case "review":
				on, err := onOff(strings.Replace(*review, "auto", "on", 1))
				if err != nil {
					visitErr = err
				}
				params.ReviewAuto = &on
			case "review-agent":
				v := *reviewAgent
				if v == "session" {
					v = ""
				}
				params.ReviewProfile = &v
			case "review-model":
				v := *reviewModel
				if v == "agent" {
					v = ""
				}
				params.ReviewModel = &v
			case "review-merge":
				on, err := onOff(*reviewMerge)
				if err != nil {
					visitErr = err
				}
				params.ReviewAutoMerge = &on
			case "review-block":
				on, err := onOff(*reviewBlock)
				if err != nil {
					visitErr = err
				}
				params.ReviewBlock = &on
			case "review-rounds":
				n, err := strconv.Atoi(strings.TrimSpace(*reviewRounds))
				if err != nil || n < 1 {
					visitErr = fmt.Errorf("--review-rounds: %q is not a number of rounds (1-%d) or default", *reviewRounds, project.MaxReviewRounds)
				}
				params.ReviewRounds = &n
			case "learnings":
				params.ReviewLearnings = learnings
			case "review-fix":
				params.ReviewFix = reviewFix
			case "review-fix-agent":
				v := *reviewFixAgent
				if v == "author" {
					v = ""
				}
				params.ReviewFixProfile = &v
			}
		}
	})
	if visitErr != nil {
		return visitErr
	}
	if params.Name == nil && params.Color == nil && params.Icon == nil && params.Messages == nil && params.AutoApproveBots == nil &&
		params.ReviewAuto == nil && params.ReviewProfile == nil && params.ReviewModel == nil && params.ReviewAutoMerge == nil && params.ReviewRounds == nil && params.ReviewLearnings == nil &&
		params.ReviewFix == nil && params.ReviewFixProfile == nil && params.ReviewBlock == nil && len(params.ReviewReset) == 0 {
		return errors.New(projectSetUsage)
	}
	params.ID = fs.Arg(0) // an id or a name: the daemon resolves it
	p, err := c.UpdateProject(ctx, params)
	if err != nil {
		return err
	}
	bots := "ask"
	if p.AutoApproveBots {
		bots = "auto-approve"
	}
	st, err := c.Settings(ctx)
	if err != nil {
		return err
	}
	rv := reviewSummary(p.Review.Resolve(st.Review))
	if p.Review == (project.Review{}) {
		rv += " (general)"
	}
	fmt.Printf("%s\t%s\t%s\t%s\tmessages %s\tbots %s\t%s\n", p.ID, p.Name, cmp.Or(p.Color, "auto"), cmp.Or(p.Icon, "-"), cmp.Or(p.Messages, "default"), bots, rv)
	return nil
}

// reviewSummary describes the reviewer settings r in one line.
func reviewSummary(r settings.Review) string {
	rv := "review on request"
	if r.Auto {
		agent := cmp.Or(r.Agent, "session's agent")
		if r.Model != "" {
			agent += " · " + r.Model
		}
		rv = fmt.Sprintf("review auto (%s, %d rounds", agent, r.Rounds)
		if r.Merge {
			rv += ", merge when approved and green"
		}
		rv += ")"
	} else if r.Merge {
		rv += ", merge when approved and green"
	}
	rv += ", learnings " + r.Learnings
	if r.Fix != settings.FixOff && r.Fix != "" {
		rv += fmt.Sprintf(", fix %s (%s)", r.Fix, cmp.Or(r.FixAgent, "author's agent"))
	}
	if r.Block {
		rv += ", merges blocked without approval (panal/review)"
	}
	return rv
}

// onOff parses an on/off flag value.
func onOff(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "yes", "true":
		return true, nil
	case "off", "no", "false":
		return false, nil
	}
	return false, fmt.Errorf("%q: use on or off", v)
}

// autoNone maps the "back to automatic" keyword to "".
func autoNone(v, keyword string) string {
	if strings.EqualFold(strings.TrimSpace(v), keyword) {
		return ""
	}
	return v
}

func cmdProfiles(ctx context.Context, c *client.Client, args []string) error {
	args, asJSON := takeFlag(args, "--json")
	var ps []profile.Profile
	var err error
	switch {
	case len(args) == 0 || args[0] == "list" || args[0] == "ls":
		ps, err = c.Profiles(ctx)
	case args[0] == "scan":
		ps, err = c.RescanProfiles(ctx)
	default:
		return fmt.Errorf("unknown profiles subcommand %q (want list or scan)", args[0])
	}
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(ps)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tENABLED\tINSTALLED\tSOURCE\tSTATUS\tCMD")
	for _, p := range ps {
		installed := "-"
		switch {
		case p.Error != "":
			installed = "error: " + p.Error
		case p.Installed:
			installed = p.Path
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", p.ID, p.Name, yesNo(p.Enabled), installed, p.Source, p.Status,
			strings.TrimSpace(p.Cmd+" "+strings.Join(p.Args, " ")))
	}
	return w.Flush()
}

// cmdModels lists the models a profile's agent offers.
func cmdModels(ctx context.Context, c *client.Client, args []string) error {
	fs := flag.NewFlagSet("models", flag.ContinueOnError)
	refresh := fs.Bool("refresh", false, "ask the agent again (the list is kept 10 minutes)")
	asJSON := fs.Bool("json", false, "print the list as JSON")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: panal models [--refresh] [--json] <profileId>")
	}
	m, err := c.ProfileModels(ctx, protocol.ProfileModelsParams{ProfileID: fs.Arg(0), Refresh: *refresh})
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(m)
	}
	switch {
	case !m.TakesModel:
		return fmt.Errorf("profile %s takes no model (set model_flag in profiles.yaml)", m.ProfileID)
	case m.Error != "":
		return fmt.Errorf("%s (any model name can still be given with --model)", m.Error)
	case !m.Listed:
		fmt.Fprintf(os.Stderr, "%s has no list of models: give its name with --model\n", m.ProfileID)
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	for _, x := range m.Models {
		fmt.Fprintf(w, "%s\t%s\n", x.ID, x.Name)
	}
	return w.Flush()
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func cmdSpawn(ctx context.Context, c *client.Client, args []string) error {
	fs := flag.NewFlagSet("spawn", flag.ContinueOnError)
	cols := fs.Uint("cols", 0, "initial columns (default: current terminal or 80)")
	rows := fs.Uint("rows", 0, "initial rows (default: current terminal or 24)")
	wt := fs.Bool("worktree", false, "run in a new git worktree (own branch)")
	branch := fs.String("branch", "", "branch for --worktree (default agent/<profile>-<id>)")
	base := fs.String("base", "", "base branch for --worktree (default: the project's current branch)")
	inWT := fs.String("in-worktree", "", "run in an existing panal worktree (id)")
	trustSetup := fs.Bool("trust-setup", false, "trust and run the repository's worktree setup (.panal.yaml)")
	noSetup := fs.Bool("no-setup", false, "create the worktree without running its setup")
	prompt := fs.String("prompt", "", "the agent's first task")
	promptFile := fs.String("prompt-file", "", "read the first task from a file (- for stdin)")
	model := fs.String("model", "", "the agent's model (panal models <profile> lists them; default: the agent's own)")
	asJSON := fs.Bool("json", false, "print the new session as JSON")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if *promptFile != "" {
		if *prompt != "" {
			return errors.New("--prompt and --prompt-file exclude each other")
		}
		b, err := readPromptFile(*promptFile)
		if err != nil {
			return err
		}
		*prompt = string(b)
	}
	if fs.NArg() != 2 {
		return errors.New("usage: panal spawn [--worktree [--branch B] [--base X]] [--prompt TEXT] [--model M] [--json] <projectId> <profileId>")
	}
	if !*wt && (*branch != "" || *base != "" || *trustSetup || *noSetup) {
		return errors.New("--branch, --base, --trust-setup and --no-setup need --worktree")
	}
	if *trustSetup && *noSetup {
		return errors.New("--trust-setup and --no-setup exclude each other")
	}
	mode := ""
	if *wt {
		mode = protocol.ModeWorktree
	}
	cc, rr := uint16(*cols), uint16(*rows)
	if cc == 0 || rr == 0 {
		if w, h, ok := termSize(); ok {
			cc, rr = w, h
		}
	}
	// Asked by an outside bot, the launch waits for the user's approval.
	slow := time.AfterFunc(2*time.Second, func() {
		fmt.Fprintln(os.Stderr, "waiting for the user to approve it in panal…")
	})
	info, err := c.Spawn(ctx, protocol.SpawnParams{ProjectID: fs.Arg(0), ProfileID: fs.Arg(1), Cols: cc, Rows: rr,
		Mode: mode, Branch: *branch, Base: *base, WorktreeID: *inWT, TrustSetup: *trustSetup, SkipSetup: *noSetup,
		Prompt: *prompt, Model: *model})
	slow.Stop()
	if err != nil {
		return err
	}
	if *asJSON {
		return printJSON(info)
	}
	if info.WorktreeID != "" {
		fmt.Printf("%s\t%s\t%s\n", info.ID, info.Branch, info.WorktreePath)
		if len(info.SuggestCopy) > 0 {
			fmt.Fprintf(os.Stderr, "note: git ignores %s, so the worktree doesn't have them; list them under worktree.copy in .panal.yaml to copy them into new worktrees\n",
				strings.Join(info.SuggestCopy, ", "))
		}
		return nil
	}
	fmt.Println(info.ID)
	// Only a note on stderr (stdout stays the id), for agents: best effort.
	if info.ProfileID == shellProfile {
		return nil
	}
	if ss, err := c.Sessions(ctx); err == nil {
		if note := sharedNote(folderSharers(ss, info.ProjectID, info.ID)); note != "" {
			fmt.Fprintln(os.Stderr, note)
		}
	}
	return nil
}

// cmdInstructions: the standing instructions set in the app (Settings →
// Instructions). With no subcommand, what a session of the project
// receives at start; list: the topics; show: one topic's text (what an
// agent runs for an "on demand" topic).
func cmdInstructions(ctx context.Context, c *client.Client, args []string) error {
	const usage = "usage: panal instructions [<project>] | list [<project>] | show <topic>"
	sub := ""
	if len(args) > 0 && (args[0] == "list" || args[0] == "show") {
		sub, args = args[0], args[1:]
	}
	if len(args) > 1 {
		return errors.New(usage)
	}
	if sub == "show" {
		if len(args) != 1 {
			return errors.New(usage)
		}
		t, err := c.ShowInstruction(ctx, args[0])
		if err != nil {
			return err
		}
		fmt.Printf("# %s\n\n%s\n", t.Title, t.Body)
		return nil
	}
	project := ""
	if len(args) == 1 {
		project = args[0]
	} else if id := os.Getenv("PANAL_SESSION"); id != "" {
		if ss, err := c.Sessions(ctx); err == nil {
			for _, s := range ss {
				if s.ID == id {
					project = s.ProjectID
				}
			}
		}
	}
	r, err := c.Instructions(ctx, project)
	if err != nil {
		return err
	}
	for _, e := range r.Errors {
		fmt.Fprintln(os.Stderr, "panal: skipped:", e)
	}
	if sub == "list" {
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "TOPIC\tTITLE\tLOAD\tPROJECTS\tON\tBYTES")
		for _, t := range r.Topics {
			scope := "all"
			if len(t.Projects) > 0 {
				scope = strings.Join(t.Projects, ",")
			}
			on := "yes"
			if !t.Enabled {
				on = "no"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%d\n", t.Slug, t.Title, t.Load, scope, on, len(t.Body))
		}
		fmt.Fprintf(w, "\n%s\n", r.Dir)
		return w.Flush()
	}
	if r.Composed == "" {
		fmt.Fprintln(os.Stderr, "no instructions (set them in panal: Settings → Instructions)")
		return nil
	}
	fmt.Println(r.Composed)
	return nil
}

func cmdLs(ctx context.Context, c *client.Client, args []string) error {
	args, asJSON := takeFlag(args, "--json")
	if len(args) > 0 {
		return errors.New("usage: panal ls [--json]")
	}
	ss, err := c.Sessions(ctx)
	if err != nil {
		return err
	}
	if asJSON {
		return printJSON(ss)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tPROJECT\tPROFILE\tSTATE\tATTENTION\tPID\tSIZE\tAGE\tTURN\tGIT\tACTIVITY\tCWD")
	for _, s := range ss {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s%s\t%s\t%d\t%dx%d\t%s\t%s\t%s\t%s\t%s\n", s.ID, cmp.Or(s.Name, "-"), s.ProjectID, s.ProfileID, s.State, exitSuffix(s),
			attention(s), s.Pid, s.Cols, s.Rows, time.Since(s.CreatedAt).Round(time.Second), turn(s), gitCol(s.Branch, s.Git), activity(s), s.Cwd)
	}
	return w.Flush()
}

// parseRename reads `rename <sessionId> [name...]`: the remaining words
// are joined with spaces; no name (or --reset) clears it.
func parseRename(args []string) (id, name string, err error) {
	const use = "usage: panal rename <sessionId> <name>  (or --reset)"
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return "", "", errors.New(use)
	}
	id, words := args[0], args[1:]
	if len(words) == 1 && words[0] == "--reset" {
		return id, "", nil
	}
	if len(words) > 0 && words[0] == "--" {
		words = words[1:]
	}
	name = strings.TrimSpace(strings.Join(words, " "))
	if name == "" {
		return "", "", errors.New(use)
	}
	return id, name, nil
}

// displayName is the session's name, or its profile when it has none.
func displayName(s protocol.SessionInfo) string {
	if s.Name != "" {
		return s.Name
	}
	return s.ProfileID
}

// cmdSuspended runs resume / discard on one suspended session or --all.
func cmdSuspended(ctx context.Context, c *client.Client, cmd string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	all := fs.Bool("all", false, "every suspended session")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	if *all == (fs.NArg() == 1) || fs.NArg() > 1 {
		return fmt.Errorf("usage: panal %s <sessionId>|--all", cmd)
	}
	call := c.Resume
	if cmd == "discard" {
		call = c.Discard
	}
	res, err := call(ctx, fs.Arg(0), *all)
	if err != nil {
		return err
	}
	for _, s := range res.Sessions {
		if cmd == "discard" {
			fmt.Printf("%s discarded\n", s.ID)
		} else {
			fmt.Printf("%s %s pid %d\n", s.ID, s.State, s.Pid)
		}
	}
	for _, f := range res.Failed {
		fmt.Fprintf(os.Stderr, "%s: %s\n", f.SessionID, f.Error)
	}
	if *all && len(res.Sessions) == 0 && len(res.Failed) == 0 {
		fmt.Println("no suspended sessions")
	}
	if len(res.Failed) > 0 {
		return fmt.Errorf("%d sessions could not be %sd", len(res.Failed), cmd)
	}
	return nil
}

// turn renders the turn timer: "4m12s" (running), "=6m0s" (finished).
func turn(s protocol.SessionInfo) string {
	if s.TurnStartedAt == nil {
		return "-"
	}
	if s.TurnEndedAt != nil {
		return "=" + s.TurnEndedAt.Sub(*s.TurnStartedAt).Round(time.Second).String()
	}
	return time.Since(*s.TurnStartedAt).Round(time.Second).String()
}

// activity renders "[hook] Leyendo main.go", flagging stalls and progress.
func activity(s protocol.SessionInfo) string {
	out := "-"
	if s.Activity != "" {
		a := []rune(s.Activity)
		if len(a) > 50 {
			a = append(a[:49], '…')
		}
		out = "[" + s.ActivitySource + "] " + string(a)
	}
	if s.Progress != nil {
		out += fmt.Sprintf(" (%s %d%%)", s.Progress.State, s.Progress.Value)
	}
	if s.Stalled {
		out = "STALLED " + out
	}
	return out
}

// attention renders "permission*" (unread) or "-".
func attention(s protocol.SessionInfo) string {
	if s.AttentionKind == "" {
		return "-"
	}
	if s.Unread {
		return s.AttentionKind + "*"
	}
	return s.AttentionKind
}

func exitSuffix(s protocol.SessionInfo) string {
	if s.ExitCode != nil {
		return fmt.Sprintf("(%d)", *s.ExitCode)
	}
	if s.ResumeMode != "" { // suspended: how resume would restart it
		out := "[" + s.ResumeMode + "]"
		if s.ResumeErrorCode != "" {
			out += "!" + s.ResumeErrorCode
		}
		return out
	}
	return ""
}

// parseInterspersed lets flags appear after positional arguments.
func parseInterspersed(fs *flag.FlagSet, args []string) error {
	fs.SetOutput(io.Discard)
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
	return fs.Parse(append([]string{"--"}, pos...))
}
