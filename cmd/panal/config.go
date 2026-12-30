package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/elionaz/panal/internal/client"
	"github.com/elionaz/panal/internal/protocol"
)

// maxConfigFile bounds a configuration file read by panal config import.
const maxConfigFile = 1 << 20

// cmdConfig moves the configuration between computers
// (docs/configuration.md#moving-your-configuration-to-another-computer).
func cmdConfig(ctx context.Context, c *client.Client, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: panal config export [-o FILE] | import [flags] FILE")
	}
	switch args[0] {
	case "export":
		return cmdConfigExport(ctx, c, args[1:])
	case "import":
		return cmdConfigImport(ctx, c, args[1:], os.Stdin, os.Stdout, term.IsTerminal(int(os.Stdin.Fd())))
	}
	return fmt.Errorf("unknown config command %q (export or import)", args[0])
}

func cmdConfigExport(ctx context.Context, c *client.Client, args []string) error {
	out := ""
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case (a == "-o" || a == "--output") && i+1 < len(args):
			out = args[i+1]
			i++
		default:
			return errors.New("usage: panal config export [-o FILE]")
		}
	}
	b, err := c.ConfigExport(ctx)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if out == "" || out == "-" {
		_, err = os.Stdout.Write(data)
		return err
	}
	if err := os.WriteFile(out, data, 0o600); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "exported to %s: %d agents, %d instructions, %d projects, %d learnings\n",
		out, len(b.Profiles), len(b.Instructions), len(b.Projects), len(b.Learnings))
	if carriesEnvOrArgs(b) {
		fmt.Fprintln(os.Stderr, "note: your agents' env and args are in it as they are; if they hold an API key or a token, keep the file private")
	}
	return nil
}

// carriesEnvOrArgs reports whether an agent entry of b has env or args
// (where API keys end up), which the file carries in clear text.
func carriesEnvOrArgs(b protocol.ConfigBundle) bool {
	for _, e := range b.Profiles {
		if (e.Env != nil && len(*e.Env) > 0) || (e.Args != nil && len(*e.Args) > 0) {
			return true
		}
	}
	return false
}

// importFlags are panal config import's arguments.
type importFlags struct {
	file   string
	mode   string
	paths  map[string]string // project name or bundle id → folder
	dryRun bool
	yes    bool
}

func parseImportFlags(args []string) (importFlags, error) {
	f := importFlags{paths: map[string]string{}}
	const use = "usage: panal config import [--mode merge|replace] [--path <project>=<dir>]... [--dry-run] [--yes] FILE"
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func() (string, error) {
			if v, ok := strings.CutPrefix(a, "="); ok {
				return v, nil
			}
			if i+1 >= len(args) {
				return "", errors.New(use)
			}
			i++
			return args[i], nil
		}
		switch {
		case a == "--dry-run":
			f.dryRun = true
		case a == "--yes" || a == "-y":
			f.yes = true
		case a == "--mode" || strings.HasPrefix(a, "--mode="):
			a = strings.TrimPrefix(a, "--mode")
			v, err := val()
			if err != nil {
				return f, err
			}
			if v != protocol.ConfigMerge && v != protocol.ConfigReplace {
				return f, fmt.Errorf("--mode: %q is not merge or replace", v)
			}
			f.mode = v
		case a == "--path" || strings.HasPrefix(a, "--path="):
			a = strings.TrimPrefix(a, "--path")
			v, err := val()
			if err != nil {
				return f, err
			}
			name, dir, ok := strings.Cut(v, "=")
			if !ok || name == "" || dir == "" {
				return f, fmt.Errorf("--path: want <project>=<dir>, got %q", v)
			}
			f.paths[name] = dir
		case strings.HasPrefix(a, "-") && a != "-":
			return f, errors.New(use)
		default:
			if f.file != "" {
				return f, errors.New(use)
			}
			f.file = a
		}
	}
	if f.file == "" {
		return f, errors.New(use)
	}
	return f, nil
}

func readBundle(file string, stdin io.Reader) (protocol.ConfigBundle, error) {
	var b protocol.ConfigBundle
	var r io.Reader = stdin
	if file != "-" {
		fh, err := os.Open(file)
		if err != nil {
			return b, err
		}
		defer fh.Close()
		r = fh
	}
	data, err := io.ReadAll(io.LimitReader(r, maxConfigFile+1))
	if err != nil {
		return b, err
	}
	if len(data) > maxConfigFile {
		return b, fmt.Errorf("%s is larger than %d bytes: not a panal configuration file", file, maxConfigFile)
	}
	if err := json.Unmarshal(data, &b); err != nil {
		return b, fmt.Errorf("%s is not a panal configuration file: %w", file, err)
	}
	return b, nil
}

// bundlePaths turns --path keys (a project's name or id in the file) into
// bundle ids.
func bundlePaths(b protocol.ConfigBundle, in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for key, dir := range in {
		found := ""
		for _, p := range b.Projects {
			if p.ID == key || p.Name == key {
				found = p.ID
				break
			}
		}
		if found == "" {
			return nil, fmt.Errorf("--path: the file has no project %q", key)
		}
		out[found] = dir
	}
	return out, nil
}

func cmdConfigImport(ctx context.Context, c *client.Client, args []string, stdin io.Reader, out io.Writer, tty bool) error {
	f, err := parseImportFlags(args)
	if err != nil {
		return err
	}
	b, err := readBundle(f.file, stdin)
	if err != nil {
		return err
	}
	paths, err := bundlePaths(b, f.paths)
	if err != nil {
		return err
	}
	in := bufio.NewReader(stdin)
	ask := tty && f.file != "-" && !f.yes
	mode := f.mode
	if mode == "" {
		mode = protocol.ConfigMerge
	}
	// The changes first; then, when asked, merge or replace (and the
	// changes of a replace).
	p := protocol.ConfigImportParams{Bundle: b, Mode: mode, DryRun: true, Paths: paths}
	preview, err := c.ConfigImport(ctx, p)
	if err != nil {
		return err
	}
	writeImport(out, preview)
	if f.dryRun {
		return nil
	}
	if f.mode == "" && ask {
		fmt.Fprint(out, "Merge (keep what only this computer has) or replace (make it the file's)? [M/r] ")
		line, _ := in.ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a == "r" || a == "replace" {
			p.Mode = protocol.ConfigReplace
			if preview, err = c.ConfigImport(ctx, p); err != nil {
				return err
			}
			writeImport(out, preview)
		}
	}
	if !f.yes {
		if !ask {
			return errors.New("not applied: add --yes to apply without asking")
		}
		fmt.Fprint(out, "Apply? [y/N] ")
		line, _ := in.ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" && a != "s" && a != "si" && a != "sí" {
			return errors.New("not applied")
		}
	}
	p.DryRun = false
	res, err := c.ConfigImport(ctx, p)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Applied (%s). The previous files are in %s\n", res.Mode, res.Backup)
	return nil
}

// writeImport prints an import's changes and where each project landed.
func writeImport(out io.Writer, r protocol.ConfigImportResult) {
	verb := "Would"
	if !r.DryRun {
		verb = "Did"
	}
	fmt.Fprintf(out, "%s import (%s):\n", verb, r.Mode)
	if len(r.Settings) > 0 {
		fmt.Fprintf(out, "  settings: %s\n", strings.Join(r.Settings, ", "))
	} else {
		fmt.Fprintln(out, "  settings: no changes")
	}
	part := func(name string, c protocol.ConfigChanges) {
		if len(c.Added)+len(c.Changed)+len(c.Removed) == 0 {
			fmt.Fprintf(out, "  %s: no changes\n", name)
			return
		}
		fmt.Fprintf(out, "  %s:\n", name)
		for _, x := range []struct {
			sign  string
			items []string
		}{{"+", c.Added}, {"~", c.Changed}, {"-", c.Removed}} {
			for _, it := range x.items {
				fmt.Fprintf(out, "    %s %s\n", x.sign, it)
			}
		}
	}
	part("agents", r.Profiles)
	part("instructions", r.Instructions)
	part("learnings", r.Learnings)
	fmt.Fprintln(out, "  projects:")
	missing := 0
	for _, p := range r.Projects {
		switch p.Status {
		case protocol.ConfigProjectMatched:
			what := "no changes"
			if p.Changed {
				what = "settings updated"
			}
			fmt.Fprintf(out, "    = %s → %s (%s; %s)\n", p.Name, p.Path, byLabel(p.By), what)
		case protocol.ConfigProjectAdded:
			fmt.Fprintf(out, "    + %s → %s (%s; added to panal)\n", p.Name, p.Path, byLabel(p.By))
		default:
			missing++
			remote := p.Remote
			if remote == "" {
				remote = "no remote"
			}
			fmt.Fprintf(out, "    ? %s (%s): not found, not applied\n", p.Name, remote)
		}
	}
	if r.SkippedLearnings > 0 {
		fmt.Fprintf(out, "  %d learnings of projects not found are skipped\n", r.SkippedLearnings)
	}
	if missing > 0 {
		fmt.Fprintln(out, "  Pick a folder for a project not found with --path <project>=<dir>.")
	}
}

func byLabel(by string) string {
	switch by {
	case "path":
		return "the folder you picked"
	case "remote":
		return "same remote"
	case "home":
		return "same folder under ~"
	}
	return by
}
