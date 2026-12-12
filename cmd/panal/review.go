package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/protocol"
)

const reviewUsage = `usage: panal review start [--agent PROFILE] <sessionId>
       panal review submit --verdict approve|changes --summary TEXT|--summary-file FILE|- [--finding TEXT]... [--learning TEXT]...
       panal review list [--json] [project]`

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
		if err := parseInterspersed(fs, rest); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New(reviewUsage)
		}
		r, err := c.ReviewStart(ctx, protocol.ReviewStartParams{ForgeRef: protocol.ForgeRef{SessionID: fs.Arg(0)}, ProfileID: *agent})
		if err != nil {
			return err
		}
		fmt.Printf("reviewing #%d (round %d) at %s in session %s\n", r.Number, r.Round, short(r.HeadSHA), r.Reviewer)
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
