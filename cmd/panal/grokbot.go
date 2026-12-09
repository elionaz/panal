package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/grokbot"
)

// cmdGrokBot: what Grok Bot needs to use panal (no daemon involved).
func cmdGrokBot(args []string) error {
	const usage = "usage: panal grokbot skill | install-prompt"
	if len(args) != 1 {
		return errors.New(usage)
	}
	switch args[0] {
	case "skill":
		fmt.Print(grokbot.Skill())
		return nil
	case "install-prompt":
		fmt.Println(grokbot.InstallPrompt)
		return nil
	}
	return errors.New(usage)
}

// cmdLaunch lists and answers the sessions outside bots asked for.
func cmdLaunch(ctx context.Context, c *client.Client, args []string) error {
	const usage = "usage: panal launch [list] [--json] | approve <id> | reject <id>"
	args, asJSON := takeFlag(args, "--json")
	sub := "list"
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "list", "ls":
		if len(args) > 0 {
			return errors.New(usage)
		}
		ls, err := c.Launches(ctx)
		if err != nil {
			return err
		}
		if asJSON {
			return printJSON(ls)
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tFROM\tPROJECT\tAGENT\tWHERE\tEXPIRES\tTASK")
		for _, l := range ls {
			where := "folder"
			if l.Mode != "" || l.WorktreeID != "" {
				where = "worktree"
			}
			task := strings.Join(strings.Fields(l.Prompt), " ")
			if r := []rune(task); len(r) > 60 {
				task = string(r[:59]) + "…"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", l.ID, l.Origin, l.ProjectName, l.ProfileName, where,
				time.Until(l.Expires).Round(time.Second), task)
		}
		return w.Flush()
	case "approve", "reject":
		if len(args) != 1 {
			return errors.New(usage)
		}
		return c.LaunchDecide(ctx, args[0], sub == "approve")
	}
	return errors.New(usage)
}

// takeFlag removes every name from args and reports whether it was there.
func takeFlag(args []string, name string) ([]string, bool) {
	out := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == name })
	return out, len(out) != len(args)
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// readPromptFile reads a task from path, or stdin for "-".
func readPromptFile(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	}
	return os.ReadFile(path)
}
