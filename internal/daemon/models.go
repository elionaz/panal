package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/elionaz/panal/internal/hooks"
	"github.com/elionaz/panal/internal/profile"
	"github.com/elionaz/panal/internal/protocol"
)

// The models each agent offers (profile.models), asked to the agent
// itself so that new ones show up without a panal update: its models
// command (opencode, cursor-agent), its own cache file (codex) or the
// catalog's aliases (claude's always name the latest of each family).

const (
	// modelsTTL is how long a list is reused; refresh asks again.
	modelsTTL = 10 * time.Minute
	// modelsTO bounds a models command.
	modelsTO = 10 * time.Second
	// modelsOutMax bounds what is read of it.
	modelsOutMax = 4 << 20
)

type modelCache struct {
	mu sync.Mutex // a leaf lock
	m  map[string]cachedModels
}

type cachedModels struct {
	key  string // what the list came from (a changed profile is asked again)
	list protocol.ProfileModels
}

func (s *Server) profileModels(p protocol.ProfileModelsParams) (protocol.ProfileModels, error) {
	ps, err := s.profiles.List()
	if err != nil {
		return protocol.ProfileModels{}, err
	}
	prof, ok := profile.Find(ps, p.ProfileID)
	if !ok {
		return protocol.ProfileModels{}, fmt.Errorf("profile not found: %s", p.ProfileID)
	}
	out := protocol.ProfileModels{ProfileID: prof.ID, TakesModel: prof.TakesModel, Models: []profile.Model{}}
	if !prof.TakesModel {
		return out, nil
	}
	out.Listed = len(prof.ModelsCmd) > 0 || prof.ModelsFile != "" || len(prof.ModelAliases) > 0
	if !out.Listed {
		return out, nil
	}
	key := strings.Join(append([]string{prof.Command(), prof.ModelsFile}, slices.Concat(prof.ModelsCmd, prof.ModelAliases, prof.Environ())...), "\x00")
	s.modelLists.mu.Lock()
	c, ok := s.modelLists.m[prof.ID]
	s.modelLists.mu.Unlock()
	if ok && !p.Refresh && c.key == key && time.Since(c.list.FetchedAt) < modelsTTL {
		return c.list, nil
	}
	models, err := s.listModels(prof)
	if err != nil {
		out.Error = err.Error()
		s.log.Warn("list models", "profile", prof.ID, "err", err)
		return out, nil // not cached: the next look asks again
	}
	out.Models, out.FetchedAt = models, time.Now().UTC()
	s.modelLists.mu.Lock()
	if s.modelLists.m == nil {
		s.modelLists.m = map[string]cachedModels{}
	}
	s.modelLists.m[prof.ID] = cachedModels{key: key, list: out}
	s.modelLists.mu.Unlock()
	return out, nil
}

// listModels asks prof's agent for its models.
func (s *Server) listModels(prof profile.Profile) ([]profile.Model, error) {
	env := append(os.Environ(), prof.Environ()...)
	if s.cfg.SearchPath != nil {
		env = append(env, "PATH="+s.cfg.SearchPath())
	}
	switch {
	case len(prof.ModelsCmd) > 0:
		if !prof.Installed {
			return nil, fmt.Errorf("%s is not installed", prof.Command())
		}
		// The binary detection found, without a shell.
		cmd := prof.Command()
		if _, err := exec.LookPath(cmd); err != nil {
			cmd = prof.Path
		}
		ctx, cancel := context.WithTimeout(s.bg, modelsTO)
		defer cancel()
		c := exec.CommandContext(ctx, cmd, prof.ModelsCmd...)
		c.Env = env
		c.Dir = os.TempDir()
		var stdout, stderr limitedBuffer
		stdout.max, stderr.max = modelsOutMax, 4<<10
		c.Stdout, c.Stderr = &stdout, &stderr
		c.WaitDelay = time.Second
		err := c.Run()
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s %s: no answer in %s", cmd, strings.Join(prof.ModelsCmd, " "), modelsTO)
		}
		if err != nil {
			msg := strings.TrimSpace(stderr.String())
			if i := strings.IndexByte(msg, '\n'); i > 0 {
				msg = msg[:i]
			}
			return nil, fmt.Errorf("%s %s: %v %s", cmd, strings.Join(prof.ModelsCmd, " "), err, msg)
		}
		ms := profile.ParseModelLines(stdout.Bytes())
		if len(ms) == 0 {
			return nil, fmt.Errorf("%s %s listed no models", cmd, strings.Join(prof.ModelsCmd, " "))
		}
		return ms, nil
	case prof.ModelsFile != "":
		vars := map[string]string{}
		for _, kv := range env {
			if k, v, ok := strings.Cut(kv, "="); ok {
				vars[k] = v
			}
		}
		path := profile.ExpandModelsFile(prof.ModelsFile, func(k string) string { return vars[k] })
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s does not exist yet (open the agent once)", path)
		}
		if err != nil {
			return nil, err
		}
		ms, err := profile.ParseCodexModels(data)
		if err == nil && len(ms) == 0 {
			err = fmt.Errorf("%s lists no models", path)
		}
		return ms, err
	}
	return profile.AliasModels(prof.ModelAliases), nil
}

// limitedBuffer keeps the first max bytes written to it.
type limitedBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.Len(); room > 0 {
		b.Buffer.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// modelLaunch is how a session of prof gets model (already checked): the
// arguments to add, or the opencode inline config to merge into the
// environment (startSession).
func modelLaunch(prof profile.Profile, model string) ([]string, error) {
	switch {
	case model == "":
		return nil, nil
	case !prof.TakesModel:
		return nil, fmt.Errorf("profile %s takes no model (set model_flag in profiles.yaml)", prof.ID)
	case prof.ModelFlag != "":
		return []string{prof.ModelFlag, model}, nil
	}
	return nil, nil // opencode: through its config
}

// opencodeModelEnv is the OPENCODE_CONFIG_CONTENT entry that sets model
// on top of the inline config env already carries (panal's own, the
// profile's or the user's), "" when prof takes it as a flag.
func opencodeModelEnv(prof profile.Profile, env []string, model string) (string, error) {
	if model == "" || prof.ModelFlag != "" || prof.SetupHooks != hooks.AgentOpencode {
		return "", nil
	}
	const key = "OPENCODE_CONFIG_CONTENT="
	cur := os.Getenv("OPENCODE_CONFIG_CONTENT")
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, key); ok {
			cur = v
		}
	}
	cfg := map[string]any{}
	if strings.TrimSpace(cur) != "" {
		if err := json.Unmarshal([]byte(cur), &cfg); err != nil {
			return "", fmt.Errorf("opencode's inline config (OPENCODE_CONFIG_CONTENT) is not JSON: cannot set the model")
		}
	}
	cfg["model"] = model
	b, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return key + string(b), nil
}
