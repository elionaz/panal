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
)

const roleUsage = `usage: panal role list [--json] <project>
       panal role trust <project>
       panal role retry <project> <number> <role>
       panal role done --summary TEXT [--learning TEXT]... [--topic git|code]`

// cmdRole: the project's roles (docs/roles.md).
func cmdRole(ctx context.Context, c *client.Client, args []string) error {
	if len(args) == 0 {
		return errors.New(roleUsage)
	}
	switch sub, rest := args[0], args[1:]; sub {
	case "list", "ls":
		fs := flag.NewFlagSet("role list", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "print JSON")
		if err := parseInterspersed(fs, rest); err != nil {
			return err
		}
		if fs.NArg() != 1 {
			return errors.New(roleUsage)
		}
		r, err := c.Roles(ctx, fs.Arg(0))
		if err != nil {
			return err
		}
		if *asJSON {
			return printJSON(r)
		}
		printRoles(r)
		return nil
	case "trust":
		if len(rest) != 1 {
			return errors.New(roleUsage)
		}
		r, err := c.RoleTrust(ctx, rest[0])
		if err != nil {
			return err
		}
		fmt.Printf("trusted %d role(s) of %s\n", len(r.Roles), r.Path)
		return nil
	case "retry":
		if len(rest) != 3 {
			return errors.New(roleUsage)
		}
		n, err := strconv.Atoi(rest[1])
		if err != nil || n <= 0 {
			return fmt.Errorf("%q is not a pull request number", rest[1])
		}
		if err := c.RoleRetry(ctx, protocol.RoleRetryParams{ProjectID: rest[0], Number: n, Role: rest[2]}); err != nil {
			return err
		}
		fmt.Printf("the %s role may run again on #%d\n", rest[2], n)
		return nil
	case "done":
		fs := flag.NewFlagSet("role done", flag.ContinueOnError)
		summary := fs.String("summary", "", "what you did")
		topic := fs.String("topic", "", "what the learnings are about: git or code")
		var learnings many
		fs.Var(&learnings, "learning", "a rule every agent of the project should follow, so this does not happen again (repeatable)")
		if err := parseInterspersed(fs, rest); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return errors.New(roleUsage)
		}
		r, err := c.RoleDone(ctx, protocol.RoleDoneParams{Summary: *summary, Learnings: learnings, Topic: *topic})
		if err != nil {
			return err
		}
		fmt.Printf("the %s role's task on #%d is done", r.Role, r.Number)
		if len(r.Learnings) > 0 {
			fmt.Printf(" (%d learning(s) proposed)", len(r.Learnings))
		}
		fmt.Println()
		return nil
	}
	return errors.New(roleUsage)
}

func printRoles(r protocol.ProjectRoles) {
	if r.Path == "" {
		fmt.Println("no .panal.yaml")
		return
	}
	state := "trusted"
	if !r.Trusted {
		state = "not trusted (panal role trust " + r.ProjectID + ")"
	}
	if len(r.Roles) == 0 {
		state = "no roles"
	}
	fmt.Printf("%s: %s\n", r.Path, state)
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	if len(r.Roles) > 0 {
		fmt.Fprintln(tw, "ROLE\tON\tAGENT\tATTEMPTS")
		for _, x := range r.Roles {
			fmt.Fprintf(tw, "%s\t%s\t%s\t%d\n", x.Name, x.On, cmpOrStr(x.Agent, "(session's)"), x.Attempts)
		}
		tw.Flush()
	}
	for _, e := range r.Errors {
		fmt.Printf("left out: %s\n", e)
	}
	if len(r.Runs) > 0 {
		fmt.Println()
		fmt.Fprintln(tw, "PR\tROLE\tSTATE\tWHERE\tWHEN\tSUMMARY")
		for _, x := range r.Runs {
			where := "message to " + x.SessionID
			if x.Own {
				where = "session " + x.SessionID
			}
			if x.SessionID == "" {
				where = "-"
			}
			text := cmpOrStr(x.Summary, x.Error)
			if x.Cleared {
				text = "(retried) " + text
			}
			fmt.Fprintf(tw, "#%d\t%s\t%s\t%s\t%s\t%s\n", x.Number, x.Role, x.State, where, x.At.Local().Format(time.DateTime), clip(text, 60))
		}
		tw.Flush()
	}
}

func cmpOrStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// clip puts s on one line of at most n runes.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		s = string(r[:n-1]) + "…"
	}
	return s
}
