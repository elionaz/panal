package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/settings"
)

const reviewUsage = `usage: panal review start [--agent PROFILE] [--model M] <sessionId>
       panal review submit --verdict approve|changes --summary TEXT|--summary-file FILE|- [--finding TEXT]... [--learning TEXT]...
       panal review list [--json] [project]
       panal review fix [--agent PROFILE] <project> <number>
       panal review require <project>
       panal review defaults [--auto on|off] [--agent P|session] [--model M|default] [--rounds N] [--merge on|off] [--learnings approve|auto|off] [--fix off|ask|auto] [--fix-agent P|author] [--block on|off]`

// many is a repeatable string flag.
type many []string

func (m *many) String() string     { return strings.Join(*m, ", ") }
func (m *many) Set(v string) error { *m = append(*m, v); return nil }

// cmdReview: reviews of a session's pull request by another agent.
func cmdReview(ctx context.Context, c *client.Client, args []string) error {
	if len(args) == 0 {
		return errors.New(reviewUsage)
	}
	switch sub, rest := args[0], args[1:]; sub {
	case "start":
		fs := flag.NewFlagSet("review start", flag.ContinueOnError)
		agent := fs.String("agent", "", "the reviewer's profile (default: the session's own agent)")
		model := fs.String("model", "", "the reviewer's model (default: the agent's own)")
		if err := parseInterspersed(fs, rest); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New(reviewUsage)
		}
		r, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: protocol.ForgeRef{SessionID: fs.Arg(0)}, ProfileID: *agent, Model: *model})
		if err != nil {
			return err
		}
		fmt.Printf("reviewing #%d (round %d) at %s in session %s\n", r.Number, r.Round, short(r.HeadSHA), r.Reviewer)
		return nil
	case "defaults":
		return reviewDefaults(ctx, c, rest)
	case "require":
		if len(rest) != 1 {
			return errors.New(reviewUsage)
		}
		r, err := c.ForgeRequireReview(ctx, rest[0])
		if err != nil {
			return err
		}
		if r.Added {
			fmt.Printf("%s now requires panal/review: GitHub refuses merging what the reviewer has not approved\n", r.Branch)
		} else {
			fmt.Printf("%s already requires panal/review\n", r.Branch)
		}
		return nil
	case "fix":
		fs := flag.NewFlagSet("review fix", flag.ContinueOnError)
		agent := fs.String("agent", "", "the profile that makes the changes (default: the project's fix agent, else the pull request's own)")
		if err := parseInterspersed(fs, rest); err != nil {
			return err
		}
		if fs.NArg() != 2 {
			return errors.New(reviewUsage)
		}
		n, err := strconv.Atoi(strings.TrimPrefix(fs.Arg(1), "#"))
		if err != nil || n <= 0 {
			return fmt.Errorf("%q is not a pull request number", fs.Arg(1))
		}
		r, err := c.ReviewFix(ctx, protocol.ReviewFixParams{ProjectID: fs.Arg(0), Number: n, ProfileID: *agent})
		if err != nil {
			return err
		}
		fmt.Printf("fixing #%d (round %d's changes) in session %s\n", r.Number, r.Round, r.Fixer)
		return nil
	case "submit":
		fs := flag.NewFlagSet("review submit", flag.ContinueOnError)
		verdict := fs.String("verdict", "", "approve | changes")
		summary := fs.String("summary", "", "what you checked and found")
		file := fs.String("summary-file", "", "read the summary from a file (- for stdin)")
		var findings, learnings many
		fs.Var(&findings, "finding", "a change that must be made (repeat)")
		fs.Var(&learnings, "learning", "a lesson for every agent of the project (repeat)")
		if err := parseInterspersed(fs, rest); err != nil {
			return err
		}
		if fs.NArg() != 0 || *verdict == "" {
			return errors.New(reviewUsage)
		}
		text := *summary
		if *file != "" {
			b, err := readPromptFile(*file)
			if err != nil {
				return err
			}
			text = string(b)
		}
		r, err := c.ReviewSubmit(ctx, protocol.ReviewSubmitParams{Verdict: *verdict, Summary: text, Findings: findings, Learnings: learnings})
		if err != nil {
			return err
		}
		fmt.Printf("review of #%d recorded (%s)", r.Number, r.State)
		if r.Warning != "" {
			fmt.Printf("; warning: %s", r.Warning)
		}
		fmt.Println(". This session closes in a moment.")
		return nil
	case "list", "ls":
		rest, asJSON := takeFlag(rest, "--json")
		if len(rest) > 1 {
			return errors.New(reviewUsage)
		}
		var proj string
		if len(rest) == 1 {
			proj = rest[0]
		}
		rs, err := c.Reviews(ctx, proj)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(rs)
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "PR\tROUND\tSTATE\tCOMMIT\tAGENT\tWHEN\tSUMMARY")
		for _, r := range rs {
			sum := strings.Join(strings.Fields(r.Summary+" "+r.Error), " ")
			if s := []rune(sum); len(s) > 60 {
				sum = string(s[:59]) + "…"
			}
			fmt.Fprintf(w, "#%d\t%d\t%s\t%s\t%s\t%s\t%s\n", r.Number, r.Round, r.State, short(r.HeadSHA), r.ProfileID,
				r.StartedAt.Local().Format(time.DateTime), sum)
		}
		return w.Flush()
	}
	return errors.New(reviewUsage)
}

func short(sha string) string { return sha[:min(len(sha), 7)] }

const learningsUsage = `usage: panal learnings [list] [--all] [--json] [project]
       panal learnings accept [--text TEXT] <id> | reject <id> | rm <id>`

// cmdLearnings: the lessons reviewers proposed for a project's agents.
func cmdLearnings(ctx context.Context, c *client.Client, args []string) error {
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		switch args[0] {
		case "list", "ls", "accept", "reject", "rm", "remove":
			sub, args = args[0], args[1:]
		}
	}
	switch sub {
	case "list", "ls":
		args, all := takeFlag(args, "--all")
		args, asJSON := takeFlag(args, "--json")
		if len(args) > 1 {
			return errors.New(learningsUsage)
		}
		var proj string
		if len(args) == 1 {
			proj = args[0]
		}
		state := protocol.LearningPending
		if all {
			state = ""
		}
		ls, err := c.Learnings(ctx, proj, state)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(ls)
		}
		if len(ls) == 0 && !all {
			fmt.Println("no learnings waiting (--all for every state)")
			return nil
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tSTATE\tPR\tTEXT")
		for _, l := range ls {
			state := l.State
			if l.Dropped {
				state += " (left out: topic full)"
			}
			fmt.Fprintf(w, "%s\t%s\t#%d\t%s\n", l.ID, state, l.Number, l.Text)
		}
		return w.Flush()
	case "accept":
		fs := flag.NewFlagSet("learnings accept", flag.ContinueOnError)
		text := fs.String("text", "", "keep it with this wording instead")
		if err := parseInterspersed(fs, args); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New(learningsUsage)
		}
		l, err := c.LearningDecide(ctx, protocol.LearningDecideParams{ID: fs.Arg(0), Accept: true, Text: *text})
		if err != nil {
			return err
		}
		fmt.Printf("accepted: %s\n", l.Text)
		return nil
	case "reject", "rm", "remove":
		if len(args) != 1 {
			return errors.New(learningsUsage)
		}
		_, err := c.LearningDecide(ctx, protocol.LearningDecideParams{ID: args[0], Remove: sub != "reject"})
		return err
	}
	return errors.New(learningsUsage)
}

// reviewDefaults shows or changes the reviewer's general settings, which
// every project follows unless it sets its own (panal project set).
func reviewDefaults(ctx context.Context, c *client.Client, args []string) error {
	fs := flag.NewFlagSet("review defaults", flag.ContinueOnError)
	_ = fs.String("auto", "", "on: review each pull request of the agent sessions by itself")
	agent := fs.String("agent", "", "the reviewer's profile, or session (the session's own agent)")
	model := fs.String("model", "", "the reviewer's model (panal models <profile> lists them), or default (the agent's own)")
	rounds := fs.Int("rounds", 0, fmt.Sprintf("automatic reviews per pull request (1-%d)", settings.MaxReviewRounds))
	_ = fs.String("merge", "", "on: merge a pull request the reviewer approved once its checks pass")
	_ = fs.String("block", "", "on: the verdict is a commit status (panal/review) and panal merges only what the reviewer approved")
	learnings := fs.String("learnings", "", "approve, auto or off")
	fix := fs.String("fix", "", "changes asked for on a pull request no session works on: off, ask or auto")
	fixAgent := fs.String("fix-agent", "", "the profile that makes them, or author (the pull request's own agent)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New(reviewUsage)
	}
	st, err := c.Settings(ctx)
	if err != nil {
		return err
	}
	r, changed := st.Review, false
	var bad error
	fs.Visit(func(f *flag.Flag) {
		changed = true
		switch f.Name {
		case "auto", "merge", "block":
			on, err := onOff(f.Value.String())
			if err != nil {
				bad = err
			}
			switch f.Name {
			case "auto":
				r.Auto = on
			case "merge":
				r.Merge = on
			default:
				r.Block = on
			}
		case "agent":
			prev := r.Agent
			r.Agent = *agent
			if r.Agent == "session" {
				r.Agent = ""
			}
			if r.Agent != prev {
				r.Model = "" // the old agent's (--model, visited after, sets another)
			}
		case "model":
			r.Model = *model
			if r.Model == "default" {
				r.Model = ""
			}
		case "rounds":
			if *rounds < 1 || *rounds > settings.MaxReviewRounds {
				bad = fmt.Errorf("--rounds: between 1 and %d", settings.MaxReviewRounds)
			}
			r.Rounds = *rounds
		case "learnings":
			if !settings.ValidLearnings(*learnings) {
				bad = fmt.Errorf("--learnings: approve, auto or off")
			}
			r.Learnings = *learnings
		case "fix":
			if !settings.ValidFix(*fix) {
				bad = fmt.Errorf("--fix: off, ask or auto")
			}
			r.Fix = *fix
		case "fix-agent":
			r.FixAgent = *fixAgent
			if r.FixAgent == "author" {
				r.FixAgent = ""
			}
		}
	})
	if bad != nil {
		return bad
	}
	if changed {
		var out settings.Settings
		if err := c.Call(ctx, protocol.MethodSettingsSave, map[string]any{"review": r}, &out); err != nil {
			return err
		}
		r = out.Review
	}
	fmt.Println("general: " + reviewSummary(r))
	return nil
}
