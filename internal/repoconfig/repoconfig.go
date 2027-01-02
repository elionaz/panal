// Package repoconfig reads a repository's own panal configuration,
// .panal.yaml at the root of its main checkout (versioned with the
// project, so a team shares it):
//
//	worktree:
//	  copy: [.env, .env.local, config/local.json]
//	  setup: npm install
//	  teardown: sh scripts/drop-worktree-db.sh
//	ports:
//	  web: 3000
//	  api: {base: 4000, env: [API_PORT, VITE_API_PORT]}
//
// worktree.copy lists files or folders (relative to the repository root;
// simple globs allowed) copied from the main checkout into every new
// worktree: what git does not track (.env…) and the agent needs.
// worktree.setup is a shell command run in a new worktree before the
// agent starts; since a cloned repository could carry any command, the
// daemon runs it only once the user trusted it (see Trust).
// worktree.teardown is its counterpart, run in a worktree right before
// panal removes it (dropping the database setup created…), trusted the
// same way.
//
// ports gives each session ports of its own: one per name, each the
// lowest free one from its base, set in NAME_PORT (or the variables in
// env). The short form `ports: {base: 3000, env: [PORT]}` is one unnamed
// port (PORT by default).
//
// roles (docs/roles.md) are agents panal sets to work by itself at a
// moment of a pull request's life; trusted like setup (Trust.AllowRoles).
package repoconfig

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/elionaz/panal/internal/fileformat"
)

// Names are the file names looked for, in order. The .agenterm ones are
// from before the rename to panal; new files are always .panal.yaml.
var Names = []string{".panal.yaml", ".panal.yml", ".agenterm.yaml", ".agenterm.yml"}

// Format is the newest version of the file this build reads.
const Format = 1

// Config is a repository's configuration. The zero value means "no file".
type Config struct {
	// Path is the file it was read from ("" when there is none).
	Path     string
	Worktree Worktree
	// Ports are the ports each session gets, in the file's order (none:
	// the project did not ask for ports).
	Ports []Port
	// Roles are the valid roles; RoleErrors says why the others were
	// left out (one line each).
	Roles      []Role
	RoleErrors []string
}

// Role events (Role.On).
const (
	OnCIFailed       = "ci-failed"
	OnPROpened       = "pr-opened"
	OnReviewApproved = "review-approved"
	OnPRMerged       = "pr-merged"
)

// RoleOn lists the events a role can wait for.
var RoleOn = []string{OnCIFailed, OnPROpened, OnReviewApproved, OnPRMerged}

// Role attempts: the default and the most one may ask for.
const (
	RoleAttempts    = 2
	RoleAttemptsMax = 5
	roleNameMax     = 40
	roleTaskMax     = 4000
)

// Role is an agent with a fixed task for one moment of a pull request.
type Role struct {
	Name     string `json:"name"`
	On       string `json:"on"`
	Task     string `json:"task"`
	Agent    string `json:"agent,omitempty"` // "": the session's, else the reviewer's
	Attempts int    `json:"attempts"`        // per pull request
}

// RolesDigest identifies a set of roles for Trust: any change to one of
// them (or a new one) is a new digest. "" for none.
func RolesDigest(roles []Role) string {
	if len(roles) == 0 {
		return ""
	}
	var b strings.Builder
	for _, r := range roles {
		fmt.Fprintf(&b, "%q %q %q %q %d\n", r.Name, r.On, r.Task, r.Agent, r.Attempts)
	}
	return digest(b.String())
}

// Worktree configures new worktrees.
type Worktree struct {
	Copy     []string
	Setup    string
	Teardown string
}

// Port is one port every session is given.
type Port struct {
	// Name is the port's name ("" for the short form's single port).
	Name string `json:"name,omitempty"`
	// Base is the first port tried.
	Base int `json:"base"`
	// Env are the variables set to the port (default NAME_PORT, or PORT
	// for the short form).
	Env []string `json:"env"`
}

// Port limits.
const (
	portsMax    = 10
	portNameMax = 20
	portBaseMin = 1024
	portBaseMax = 65000
)

type file struct {
	Version  int `yaml:"version"`
	Worktree struct {
		Copy     []string `yaml:"copy"`
		Setup    *string  `yaml:"setup"`
		Teardown *string  `yaml:"teardown"`
	} `yaml:"worktree"`
	Ports yaml.Node `yaml:"ports"`
	Roles []struct {
		Name     string `yaml:"name"`
		On       string `yaml:"on"`
		Task     string `yaml:"task"`
		Agent    string `yaml:"agent"`
		Attempts *int   `yaml:"attempts"`
	} `yaml:"roles"`
}

// Load reads the configuration of the repository whose main checkout is
// root. A missing file is not an error (zero Config).
func Load(root string) (Config, error) {
	for _, n := range Names {
		p := filepath.Join(root, n)
		data, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return Config{}, err
		}
		c, err := Parse(p, data)
		c.Path = p
		return c, err
	}
	return Config{}, nil
}

// Parse decodes and validates a file's contents (path names it in errors).
func Parse(path string, data []byte) (Config, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := fileformat.YAMLVersion(path, &doc, Format); err != nil {
		return Config{}, err
	}
	var f file
	if err := doc.Decode(&f); err != nil && len(doc.Content) > 0 {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	c := Config{Path: path}
	for _, p := range f.Worktree.Copy {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if err := checkRel(p); err != nil {
			return Config{}, fmt.Errorf("%s: worktree.copy: %w", path, err)
		}
		c.Worktree.Copy = append(c.Worktree.Copy, filepath.Clean(p))
	}
	if f.Worktree.Setup != nil {
		c.Worktree.Setup = strings.TrimSpace(*f.Worktree.Setup)
	}
	if f.Worktree.Teardown != nil {
		c.Worktree.Teardown = strings.TrimSpace(*f.Worktree.Teardown)
	}
	ports, err := parsePorts(&f.Ports)
	if err != nil {
		return Config{}, fmt.Errorf("%s: ports%w", path, err)
	}
	c.Ports = ports
	// A bad role is left out (said in RoleErrors); the others work.
	seen := map[string]bool{}
	for i, fr := range f.Roles {
		r := Role{Name: strings.TrimSpace(fr.Name), On: strings.TrimSpace(fr.On), Task: strings.TrimSpace(fr.Task),
			Agent: strings.TrimSpace(fr.Agent), Attempts: RoleAttempts}
		if fr.Attempts != nil {
			r.Attempts = *fr.Attempts
		}
		if err := checkRole(r); err != nil {
			label := r.Name
			if label == "" {
				label = fmt.Sprintf("#%d", i+1)
			}
			c.RoleErrors = append(c.RoleErrors, fmt.Sprintf("roles %s: %v", label, err))
			continue
		}
		if seen[r.Name] {
			c.RoleErrors = append(c.RoleErrors, fmt.Sprintf("roles %s: the name is used by another role", r.Name))
			continue
		}
		seen[r.Name] = true
		c.Roles = append(c.Roles, r)
	}
	return c, nil
}

// portSpec is a port's long form.
type portSpec struct {
	Base *int     `yaml:"base"`
	Env  []string `yaml:"env"`
}

// parsePorts reads the ports key: the short form (base/env: one unnamed
// port) or a mapping of names to a base or to {base, env}. Errors start
// with what follows "ports" in the message (": …" or ".name: …").
func parsePorts(n *yaml.Node) ([]Port, error) {
	if n.Kind == 0 || n.Tag == "!!null" {
		return nil, nil
	}
	if n.Kind != yaml.MappingNode {
		return nil, errors.New(": a mapping of names to ports is expected")
	}
	short, named := false, false
	for i := 0; i < len(n.Content); i += 2 {
		if k := n.Content[i].Value; k == "base" || k == "env" {
			short = true
		} else {
			named = true
		}
	}
	if short {
		var sp portSpec
		if err := n.Decode(&sp); err != nil {
			return nil, fmt.Errorf(": %w", err)
		}
		if named {
			return nil, errors.New(": base and env can't be mixed with named ports (ports: {web: 3000, api: 4000})")
		}
		if sp.Base == nil {
			return nil, nil // env alone never asked for ports (as before named ports)
		}
		p, err := checkPort("", sp, []string{"PORT"})
		if err != nil {
			return nil, fmt.Errorf(": %w", err)
		}
		return []Port{p}, nil
	}
	if len(n.Content)/2 > portsMax {
		return nil, fmt.Errorf(": at most %d ports", portsMax)
	}
	var out []Port
	names, vars := map[string]bool{}, map[string]string{}
	for i := 0; i < len(n.Content); i += 2 {
		name, v := strings.TrimSpace(n.Content[i].Value), n.Content[i+1]
		if err := checkPortName(name); err != nil {
			return nil, fmt.Errorf(" %q: %w", name, err)
		}
		if names[name] {
			return nil, fmt.Errorf(".%s: the name is used twice", name)
		}
		names[name] = true
		var sp portSpec
		if v.Kind == yaml.ScalarNode {
			var b int
			if err := v.Decode(&b); err != nil {
				return nil, fmt.Errorf(".%s: %q is not a port", name, v.Value)
			}
			sp.Base = &b
		} else {
			for j := 0; v.Kind == yaml.MappingNode && j < len(v.Content); j += 2 {
				if k := v.Content[j].Value; k != "base" && k != "env" {
					return nil, fmt.Errorf(".%s: %q is not base or env", name, k)
				}
			}
			if err := v.Decode(&sp); err != nil {
				return nil, fmt.Errorf(".%s: %w", name, err)
			}
		}
		if sp.Base == nil {
			return nil, fmt.Errorf(".%s: a base port is needed", name)
		}
		p, err := checkPort(name, sp, []string{PortVar(name)})
		if err != nil {
			return nil, fmt.Errorf(".%s: %w", name, err)
		}
		for _, e := range p.Env {
			if other, ok := vars[e]; ok {
				return nil, fmt.Errorf(".%s: %s is already set to port %s", name, e, other)
			}
			vars[e] = name
		}
		out = append(out, p)
	}
	return out, nil
}

// PortVar is the variable a named port is set to by default: web →
// WEB_PORT, dev-db → DEV_DB_PORT.
func PortVar(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_PORT"
}

func checkPortName(name string) error {
	if name == "" || len(name) > portNameMax {
		return fmt.Errorf("a name (up to %d characters) is needed", portNameMax)
	}
	for i, c := range name {
		letter := c >= 'a' && c <= 'z'
		if !letter && (i == 0 || !(c >= '0' && c <= '9' || c == '-' || c == '_')) {
			return fmt.Errorf("the name may have lowercase letters, digits, - and _, starting with a letter")
		}
	}
	return nil
}

func checkPort(name string, sp portSpec, defEnv []string) (Port, error) {
	p := Port{Name: name, Base: *sp.Base}
	if p.Base < portBaseMin || p.Base > portBaseMax {
		return Port{}, fmt.Errorf("base: %d is not between %d and %d", p.Base, portBaseMin, portBaseMax)
	}
	for _, e := range sp.Env {
		e = strings.TrimSpace(e)
		if !validEnvName(e) {
			return Port{}, fmt.Errorf("env: %q is not a variable name", e)
		}
		if e == "PANAL_PORT" {
			return Port{}, errors.New("env: PANAL_PORT is panal's own")
		}
		if !slices.Contains(p.Env, e) {
			p.Env = append(p.Env, e)
		}
	}
	if len(p.Env) == 0 {
		p.Env = defEnv
	}
	return p, nil
}

func checkRole(r Role) error {
	if r.Name == "" || len(r.Name) > roleNameMax {
		return fmt.Errorf("a name (up to %d characters) is needed", roleNameMax)
	}
	for _, c := range r.Name {
		if !(c == '-' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return fmt.Errorf("the name may have letters, digits and -, not %q", c)
		}
	}
	if !slices.Contains(RoleOn, r.On) {
		return fmt.Errorf("on: %q is not one of %s", r.On, strings.Join(RoleOn, ", "))
	}
	if r.Task == "" {
		return errors.New("a task is needed")
	}
	if len(r.Task) > roleTaskMax {
		return fmt.Errorf("the task is longer than %d characters", roleTaskMax)
	}
	if r.Attempts < 1 || r.Attempts > RoleAttemptsMax {
		return fmt.Errorf("attempts: %d is not between 1 and %d", r.Attempts, RoleAttemptsMax)
	}
	return nil
}

// checkRel accepts a path (or glob) that stays inside the repository.
func checkRel(p string) error {
	if filepath.IsAbs(p) || strings.HasPrefix(p, "~") {
		return fmt.Errorf("%q: paths are relative to the repository root", p)
	}
	clean := filepath.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("%q: must name something inside the repository", p)
	}
	if clean == ".git" || strings.HasPrefix(clean, ".git/") {
		return fmt.Errorf("%q: .git is not copied", p)
	}
	if _, err := filepath.Match(clean, ""); err != nil {
		return fmt.Errorf("%q: %w", p, err)
	}
	return nil
}

func validEnvName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r == '_', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// ErrExists is returned by Create when the repository already has a file.
var ErrExists = errors.New("the repository already has a .panal.yaml")

// Create writes a first .panal.yaml at root that copies the given
// entries, with the other settings commented out as a starting point. It
// returns the file's path.
func Create(root string, copy []string) (string, error) {
	for _, n := range Names {
		if _, err := os.Stat(filepath.Join(root, n)); err == nil {
			return "", ErrExists
		}
	}
	for _, e := range copy {
		if err := checkRel(e); err != nil {
			return "", err
		}
	}
	var b strings.Builder
	b.WriteString("# panal configuration for this repository (commit it to share it).\n")
	b.WriteString("# https://github.com/elionaz/panal/blob/main/docs/worktrees.md#setting-up-new-worktrees\n")
	b.WriteString("worktree:\n")
	b.WriteString("  # Copied from the main folder into every new worktree (git does not track them).\n")
	b.WriteString("  copy:\n")
	for _, e := range copy {
		fmt.Fprintf(&b, "    - %s\n", yamlScalar(e))
	}
	b.WriteString("  # Run in a new worktree before the agent starts (panal asks you to trust it first).\n")
	b.WriteString("  # setup: npm install\n")
	b.WriteString("  # Run in a worktree right before panal removes it (trusted like setup).\n")
	b.WriteString("  # teardown: sh scripts/drop-worktree-db.sh\n")
	b.WriteString("# Give each session ports of its own (WEB_PORT=3000, 3001, …; API_PORT=4000, …):\n")
	b.WriteString("# ports:\n")
	b.WriteString("#   web: 3000\n")
	b.WriteString("#   api: 4000\n")
	p := filepath.Join(root, Names[0])
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		return "", err
	}
	return p, nil
}

// yamlScalar quotes s when YAML would read it as something else.
func yamlScalar(s string) string {
	out, err := yaml.Marshal(s)
	if err != nil {
		return fmt.Sprintf("%q", s)
	}
	return strings.TrimSpace(string(out))
}
