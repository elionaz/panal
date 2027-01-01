// Package client talks to the panal daemon. It is used by the CLI and is
// meant to be reused by the desktop UI.
package client

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/elionaz/panal/internal/apierr"
	"github.com/elionaz/panal/internal/forge"
	"github.com/elionaz/panal/internal/gitx"
	"github.com/elionaz/panal/internal/history"
	"github.com/elionaz/panal/internal/mailbox"
	"github.com/elionaz/panal/internal/paths"
	"github.com/elionaz/panal/internal/profile"
	"github.com/elionaz/panal/internal/project"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/settings"
	"github.com/elionaz/panal/internal/transport"
	"github.com/elionaz/panal/internal/version"
)

// Client is a daemon client. Each control call uses its own short-lived
// connection, so a Client is safe for concurrent use.
type Client struct {
	Sock      string
	Transport transport.Transport
	// AutoStart, if set, is invoked once when the daemon is unreachable,
	// after which the dial is retried.
	AutoStart func(ctx context.Context) error

	startOnce sync.Once
	startErr  error
	nextID    atomic.Uint64
}

// New returns a client for the socket at sock.
func New(sock string) *Client {
	return &Client{Sock: sock, Transport: transport.Default()}
}

// SocketFromEnv resolves the daemon socket; see ResolveSocket.
func SocketFromEnv() (string, error) {
	sock, _, err := ResolveSocket()
	return sock, err
}

// ResolveSocket picks the daemon socket from the environment. An explicit
// PANAL_HOME always wins (so `PANAL_HOME=/tmp/x panal stop` run
// inside a session targets /tmp/x, not the session's daemon);
// $PANAL_SOCK, which the daemon injects into its sessions, applies only
// when PANAL_HOME is unset; otherwise the default home. fromSession
// reports that $PANAL_SOCK was used (callers must not auto-start a
// daemon for it).
func ResolveSocket() (sock string, fromSession bool, err error) {
	if os.Getenv(paths.EnvHome) == "" {
		if s := os.Getenv(protocol.EnvSock); s != "" {
			return s, true, nil
		}
	}
	p, err := paths.Default()
	if err != nil {
		return "", false, err
	}
	return p.Socket(), false, nil
}

// RemoteError is an error reported by the daemon, with its code and data
// for user-facing refusals (apierr.Coded).
type RemoteError struct {
	Msg  string
	Code string
	Data json.RawMessage
}

func (e *RemoteError) Error() string     { return e.Msg }
func (e *RemoteError) ErrorCode() string { return e.Code }
func (e *RemoteError) ErrorData() any    { return e.Data }

// remoteError builds the error for a failed response. A method the daemon
// does not know (code unknown_method, or the plain message of daemons before
// 0.4.0) means it is older than this client: say so and how to fix it.
func remoteError(method string, resp protocol.Response) *RemoteError {
	e := &RemoteError{Msg: resp.Error, Code: resp.ErrorCode, Data: resp.ErrorData}
	if e.Code == apierr.UnknownMethod || (e.Code == "" && strings.HasPrefix(e.Msg, "unknown method ")) {
		e.Code = apierr.UnknownMethod
		e.Data, _ = json.Marshal(map[string]string{"method": method})
		e.Msg = fmt.Sprintf("the panal daemon does not support %s: it is older than this panal (%s). "+
			"Restart it (\"Restart now\" in the app, or `panal stop` and run the command again)", method, version.Version)
	}
	return e
}

func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	conn, err := c.Transport.Dial(ctx, c.Sock)
	if err == nil || c.AutoStart == nil {
		if err != nil {
			return nil, fmt.Errorf("connect to daemon at %s: %w", c.Sock, err)
		}
		return conn, nil
	}
	c.startOnce.Do(func() { c.startErr = c.AutoStart(ctx) })
	if c.startErr != nil {
		return nil, fmt.Errorf("start daemon: %w", c.startErr)
	}
	return c.Transport.Dial(ctx, c.Sock)
}

// open dials, sends a request and reads its response, returning the
// connection positioned right after the response line.
func (c *Client) open(ctx context.Context, method string, params, result any) (net.Conn, *bufio.Reader, error) {
	conn, err := c.dial(ctx)
	if err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	fail := func(err error) (net.Conn, *bufio.Reader, error) {
		stop()
		conn.Close()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, err
	}
	req := protocol.Request{ID: c.nextID.Add(1), Method: method}
	if proof := os.Getenv(protocol.EnvProof); proof != "" {
		req.Session, req.Proof = os.Getenv(protocol.EnvSession), proof
	}
	if params != nil {
		if req.Params, err = json.Marshal(params); err != nil {
			return fail(err)
		}
	}
	b, _ := json.Marshal(req)
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return fail(err)
	}
	br := bufio.NewReaderSize(conn, 64*1024)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return fail(fmt.Errorf("read response: %w", err))
	}
	var resp protocol.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return fail(fmt.Errorf("decode response: %w", err))
	}
	if resp.Error != "" {
		return fail(remoteError(method, resp))
	}
	if result != nil && len(resp.Result) > 0 {
		if err := json.Unmarshal(resp.Result, result); err != nil {
			return fail(fmt.Errorf("decode result: %w", err))
		}
	}
	if !stop() {
		conn.Close()
		return nil, nil, ctx.Err()
	}
	return conn, br, nil
}

// Call performs one control request and decodes its result into result
// (which may be nil).
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	conn, _, err := c.open(ctx, method, params, result)
	if err != nil {
		return err
	}
	return conn.Close()
}

// Ping checks the daemon is up.
func (c *Client) Ping(ctx context.Context) error {
	return c.Call(ctx, protocol.MethodDaemonPing, nil, nil)
}

// PingInfo is Ping plus the daemon's build (an empty Version means a daemon
// older than 0.2.0).
func (c *Client) PingInfo(ctx context.Context) (protocol.PingResult, error) {
	var r protocol.PingResult
	err := c.Call(ctx, protocol.MethodDaemonPing, nil, &r)
	return r, err
}

// Shutdown asks the daemon to kill all sessions and exit. Without force the
// daemon refuses (RemoteError) while any session is still alive.
func (c *Client) Shutdown(ctx context.Context, force bool) error {
	return c.Call(ctx, protocol.MethodDaemonShutdown, protocol.ShutdownParams{Force: force}, nil)
}

func (c *Client) ProjectAdd(ctx context.Context, path, name string) (project.Project, error) {
	var p project.Project
	err := c.Call(ctx, protocol.MethodProjectAdd, protocol.ProjectAddParams{Path: path, Name: name}, &p)
	return p, err
}

func (c *Client) ProjectList(ctx context.Context) ([]project.Project, error) {
	var r protocol.ProjectList
	err := c.Call(ctx, protocol.MethodProjectList, nil, &r)
	return r.Projects, err
}

func (c *Client) ProjectRemove(ctx context.Context, id string) error {
	return c.Call(ctx, protocol.MethodProjectRemove, protocol.ProjectRef{ID: id}, nil)
}

// ProjectClone clones repo into dir/<its name> and adds it as a project
// (it waits for the clone: up to the daemon's cloneTO).
func (c *Client) ProjectClone(ctx context.Context, p protocol.ProjectCloneParams) (project.Project, error) {
	var out project.Project
	err := c.Call(ctx, protocol.MethodProjectClone, p, &out)
	return out, err
}

// ProjectCreate makes a new repository folder (and, asked, its GitHub
// repository) and adds it as a project.
func (c *Client) ProjectCreate(ctx context.Context, p protocol.ProjectCreateParams) (protocol.ProjectCreateResult, error) {
	var out protocol.ProjectCreateResult
	err := c.Call(ctx, protocol.MethodProjectCreate, p, &out)
	return out, err
}

// UpdateProject changes a project's name or badge (nil fields stay).
func (c *Client) UpdateProject(ctx context.Context, p protocol.ProjectUpdateParams) (project.Project, error) {
	var r project.Project
	err := c.Call(ctx, protocol.MethodProjectUpdate, p, &r)
	return r, err
}

// ReorderProjects moves ids to the front of the project list, in order.
func (c *Client) ReorderProjects(ctx context.Context, ids []string) ([]project.Project, error) {
	var r protocol.ProjectList
	err := c.Call(ctx, protocol.MethodProjectReorder, protocol.ProjectReorderParams{IDs: ids}, &r)
	return r.Projects, err
}

// ReorderSessions moves ids to the front of projectID's sessions, in order.
func (c *Client) ReorderSessions(ctx context.Context, projectID string, ids []string) ([]protocol.SessionInfo, error) {
	var r protocol.SessionList
	err := c.Call(ctx, protocol.MethodSessionReorder, protocol.SessionReorderParams{ProjectID: projectID, IDs: ids}, &r)
	return r.Sessions, err
}

func (c *Client) Profiles(ctx context.Context) ([]profile.Profile, error) {
	var r protocol.ProfileList
	err := c.Call(ctx, protocol.MethodProfileList, nil, &r)
	return r.Profiles, err
}

// ProfileCatalog lists the built-in agents with detection.
func (c *Client) ProfileCatalog(ctx context.Context) ([]protocol.CatalogInfo, error) {
	var r protocol.ProfileCatalog
	err := c.Call(ctx, protocol.MethodProfileCatalog, nil, &r)
	return r.Entries, err
}

// SaveProfile upserts a profiles.yaml entry and returns the new profiles.
func (c *Client) SaveProfile(ctx context.Context, e profile.Entry) ([]profile.Profile, error) {
	return c.profileCall(ctx, protocol.MethodProfileSave, protocol.ProfileSaveParams{Entry: e})
}

// DeleteProfile removes a custom profile or resets a built-in one.
func (c *Client) DeleteProfile(ctx context.Context, id string) ([]profile.Profile, error) {
	return c.profileCall(ctx, protocol.MethodProfileDelete, protocol.ProfileRef{ID: id})
}

// ReorderProfiles moves ids to the front, in order.
func (c *Client) ReorderProfiles(ctx context.Context, ids []string) ([]profile.Profile, error) {
	return c.profileCall(ctx, protocol.MethodProfileReorder, protocol.ProfileReorderParams{IDs: ids})
}

// RescanProfiles re-reads the search PATH and re-detects installed agents.
func (c *Client) RescanProfiles(ctx context.Context) ([]profile.Profile, error) {
	return c.profileCall(ctx, protocol.MethodProfileRescan, nil)
}

// ProfileModels lists the models a profile's agent offers.
func (c *Client) ProfileModels(ctx context.Context, p protocol.ProfileModelsParams) (protocol.ProfileModels, error) {
	var r protocol.ProfileModels
	err := c.Call(ctx, protocol.MethodProfileModels, p, &r)
	return r, err
}

// ProfileInstall installs a catalog agent in a new shell session.
func (c *Client) ProfileInstall(ctx context.Context, p protocol.ProfileInstallParams) (protocol.SessionInfo, error) {
	var r protocol.SessionInfo
	err := c.Call(ctx, protocol.MethodProfileInstall, p, &r)
	return r, err
}

// Hermes is method (protocol.MethodHermes*) on Hermes' hooks, and how
// they stand afterwards.
func (c *Client) Hermes(ctx context.Context, method string) (protocol.HermesStatus, error) {
	var r protocol.HermesStatus
	err := c.Call(ctx, method, nil, &r)
	return r, err
}

func (c *Client) profileCall(ctx context.Context, method string, params any) ([]profile.Profile, error) {
	var r protocol.ProfileList
	err := c.Call(ctx, method, params, &r)
	return r.Profiles, err
}

func (c *Client) Settings(ctx context.Context) (settings.Settings, error) {
	var s settings.Settings
	err := c.Call(ctx, protocol.MethodSettingsGet, nil, &s)
	return s, err
}

// Instructions lists the instruction topics; with project (id or name)
// Composed is what a session of it receives.
func (c *Client) Instructions(ctx context.Context, project string) (protocol.Instructions, error) {
	var r protocol.Instructions
	err := c.Call(ctx, protocol.MethodInstructionsList, protocol.InstructionsParams{ProjectID: project}, &r)
	return r, err
}

// SaveInstruction saves a topic (new when oldSlug is "").
func (c *Client) SaveInstruction(ctx context.Context, t protocol.InstructionTopic, oldSlug, project string) (protocol.Instructions, error) {
	var r protocol.Instructions
	err := c.Call(ctx, protocol.MethodInstructionsSave, protocol.InstructionsSaveParams{Topic: t, OldSlug: oldSlug, ProjectID: project}, &r)
	return r, err
}

// DeleteInstruction removes a topic.
func (c *Client) DeleteInstruction(ctx context.Context, slug, project string) (protocol.Instructions, error) {
	var r protocol.Instructions
	err := c.Call(ctx, protocol.MethodInstructionsDelete, protocol.InstructionsSlugParams{Slug: slug, ProjectID: project}, &r)
	return r, err
}

// ReorderInstructions puts the topics in slugs' order.
func (c *Client) ReorderInstructions(ctx context.Context, slugs []string, project string) (protocol.Instructions, error) {
	var r protocol.Instructions
	err := c.Call(ctx, protocol.MethodInstructionsReorder, protocol.InstructionsReorderParams{Slugs: slugs, ProjectID: project}, &r)
	return r, err
}

// ShowInstruction is one topic's text.
func (c *Client) ShowInstruction(ctx context.Context, slug string) (protocol.InstructionTopicText, error) {
	var r protocol.InstructionTopicText
	err := c.Call(ctx, protocol.MethodInstructionsShow, protocol.InstructionsSlugParams{Slug: slug}, &r)
	return r, err
}

// HandoffNote drafts the summary handed to the agent that continues a
// session's work.
func (c *Client) HandoffNote(ctx context.Context, sessionID string) (protocol.HandoffNote, error) {
	var r protocol.HandoffNote
	err := c.Call(ctx, protocol.MethodSessionHandoffNote, protocol.HandoffNoteParams{SessionID: sessionID}, &r)
	return r, err
}

// Handoff continues a session's work in a new session.
func (c *Client) Handoff(ctx context.Context, p protocol.HandoffParams) (protocol.SessionInfo, error) {
	var r protocol.SessionInfo
	err := c.Call(ctx, protocol.MethodSessionHandoff, p, &r)
	return r, err
}

// BrowserStatus says whether sessions get a browser and what it needs.
func (c *Client) BrowserStatus(ctx context.Context) (protocol.BrowserStatus, error) {
	var r protocol.BrowserStatus
	err := c.Call(ctx, protocol.MethodBrowserStatus, nil, &r)
	return r, err
}

// Browser calls browser.prepare, browser.open or browser.close for a
// session's own Chrome.
func (c *Client) Browser(ctx context.Context, method, sessionID string) (protocol.BrowserInfo, error) {
	var r protocol.BrowserInfo
	err := c.Call(ctx, method, protocol.BrowserParams{SessionID: sessionID}, &r)
	return r, err
}

func (c *Client) SaveSettings(ctx context.Context, s settings.Settings) (settings.Settings, error) {
	var out settings.Settings
	err := c.Call(ctx, protocol.MethodSettingsSave, s, &out)
	return out, err
}

func (c *Client) Spawn(ctx context.Context, p protocol.SpawnParams) (protocol.SessionInfo, error) {
	var info protocol.SessionInfo
	err := c.Call(ctx, protocol.MethodSessionSpawn, p, &info)
	return info, err
}

func (c *Client) Sessions(ctx context.Context) ([]protocol.SessionInfo, error) {
	var r protocol.SessionList
	err := c.Call(ctx, protocol.MethodSessionList, nil, &r)
	return r.Sessions, err
}

func (c *Client) Kill(ctx context.Context, id string) (protocol.SessionInfo, error) {
	var info protocol.SessionInfo
	err := c.Call(ctx, protocol.MethodSessionKill, protocol.SessionRef{SessionID: id}, &info)
	return info, err
}

func (c *Client) Resize(ctx context.Context, id string, cols, rows uint16) error {
	return c.Call(ctx, protocol.MethodSessionResize, protocol.ResizeParams{SessionID: id, Cols: cols, Rows: rows}, nil)
}

func (c *Client) Notify(ctx context.Context, id, state string) (protocol.SessionInfo, error) {
	return c.NotifyEvent(ctx, protocol.NotifyParams{SessionID: id, State: state})
}

// NotifyEvent reports an explicit state with optional attention kind and
// message.
func (c *Client) NotifyEvent(ctx context.Context, p protocol.NotifyParams) (protocol.SessionInfo, error) {
	var info protocol.SessionInfo
	err := c.Call(ctx, protocol.MethodSessionNotify, p, &info)
	return info, err
}

// Tail returns the last lines of a session's output as plain text.
func (c *Client) Tail(ctx context.Context, id string, lines int) ([]string, error) {
	var r protocol.TailResult
	err := c.Call(ctx, protocol.MethodSessionTail, protocol.TailParams{SessionID: id, Lines: lines}, &r)
	return r.Lines, err
}

// Resume respawns suspended sessions (one, or all with all=true).
func (c *Client) Resume(ctx context.Context, id string, all bool) (protocol.SessionBatch, error) {
	var r protocol.SessionBatch
	err := c.Call(ctx, protocol.MethodSessionResume, protocol.SuspendedRef{SessionID: id, All: all}, &r)
	return r, err
}

// Discard forgets suspended sessions (one, or all with all=true).
func (c *Client) Discard(ctx context.Context, id string, all bool) (protocol.SessionBatch, error) {
	var r protocol.SessionBatch
	err := c.Call(ctx, protocol.MethodSessionDiscard, protocol.SuspendedRef{SessionID: id, All: all}, &r)
	return r, err
}

// Ack marks a session's attention as seen.
func (c *Client) Ack(ctx context.Context, id string) (protocol.SessionInfo, error) {
	var info protocol.SessionInfo
	err := c.Call(ctx, protocol.MethodSessionAck, protocol.SessionRef{SessionID: id}, &info)
	return info, err
}

// Rename sets a session's display name (empty: back to the profile's).
func (c *Client) Rename(ctx context.Context, id, name string) (protocol.SessionInfo, error) {
	var info protocol.SessionInfo
	err := c.Call(ctx, protocol.MethodSessionRename, protocol.RenameParams{SessionID: id, Name: name}, &info)
	return info, err
}

// Stream is an attached session. Recv must be called from a single
// goroutine; Input/Resize may be called concurrently with Recv.
type Stream struct {
	Info protocol.SessionInfo
	conn net.Conn
	br   *bufio.Reader
	wmu  sync.Mutex
}

// Attach opens a framed stream to a session. cols/rows of 0 keep the
// current size. The context only bounds the handshake; use Close to detach.
func (c *Client) Attach(ctx context.Context, id string, cols, rows uint16) (*Stream, error) {
	st := &Stream{}
	conn, br, err := c.open(ctx, protocol.MethodSessionAttach, protocol.AttachParams{SessionID: id, Cols: cols, Rows: rows}, &st.Info)
	if err != nil {
		return nil, err
	}
	st.conn, st.br = conn, br
	return st, nil
}

// Recv returns the next frame from the daemon.
func (s *Stream) Recv() (protocol.Frame, error) { return protocol.ReadFrame(s.br) }

// Input sends keystrokes / bytes to the PTY.
func (s *Stream) Input(p []byte) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return protocol.WriteChunked(s.conn, protocol.FrameInput, p)
}

// Resize changes the PTY size.
func (s *Stream) Resize(cols, rows uint16) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return protocol.WriteFrame(s.conn, protocol.FrameResize, protocol.ResizePayload(cols, rows))
}

// Close detaches; the session keeps running.
func (s *Stream) Close() error { return s.conn.Close() }

// Events is an events.subscribe stream.
type Events struct {
	conn net.Conn
	br   *bufio.Reader
}

// Subscribe opens an event stream.
func (c *Client) Subscribe(ctx context.Context) (*Events, error) {
	return c.SubscribeAs(ctx, "")
}

// SubscribeAs opens an event stream identifying the client kind
// (protocol.ClientUI for desktop apps that show their own notifications).
func (c *Client) SubscribeAs(ctx context.Context, client string) (*Events, error) {
	var params any
	if client != "" {
		params = protocol.SubscribeParams{Client: client}
	}
	conn, br, err := c.open(ctx, protocol.MethodEventsSubscribe, params, nil)
	if err != nil {
		return nil, err
	}
	return &Events{conn: conn, br: br}, nil
}

// Next blocks for the next event. io.EOF-like errors mean the daemon closed
// the stream (shutdown or slow consumer): resubscribe and resync.
func (e *Events) Next() (protocol.Event, error) {
	line, err := e.br.ReadBytes('\n')
	if err != nil {
		return protocol.Event{}, err
	}
	var ev protocol.Event
	if err := json.Unmarshal(line, &ev); err != nil {
		return protocol.Event{}, err
	}
	return ev, nil
}

// Close ends the subscription.
func (e *Events) Close() error { return e.conn.Close() }

// IsRemote reports whether err came from the daemon (as opposed to transport).
func IsRemote(err error) bool {
	var re *RemoteError
	return errors.As(err, &re)
}

// ProjectGit reports whether a project can use worktrees, its branches and
// the default base.
func (c *Client) ProjectGit(ctx context.Context, projectID string) (protocol.ProjectGit, error) {
	var r protocol.ProjectGit
	err := c.Call(ctx, protocol.MethodProjectGit, protocol.ProjectGitParams{ProjectID: projectID}, &r)
	return r, err
}

// SessionDiff returns a session's changes (worktree: against its base;
// same folder: against HEAD). stat skips the patch text.
func (c *Client) SessionDiff(ctx context.Context, id string, stat bool) (protocol.DiffResult, error) {
	var r protocol.DiffResult
	err := c.Call(ctx, protocol.MethodSessionDiff, protocol.DiffParams{SessionID: id, Stat: stat}, &r)
	return r, err
}

// WorktreeDiff returns a worktree's changes against its base (also for
// orphaned worktrees without a session).
func (c *Client) WorktreeDiff(ctx context.Context, id string, stat bool) (protocol.DiffResult, error) {
	var r protocol.DiffResult
	err := c.Call(ctx, protocol.MethodWorktreeDiff, protocol.DiffParams{WorktreeID: id, Stat: stat}, &r)
	return r, err
}

// Worktrees lists a project's panal worktrees (live and orphaned).
func (c *Client) Worktrees(ctx context.Context, projectID string) ([]protocol.WorktreeInfo, error) {
	var r protocol.WorktreeList
	err := c.Call(ctx, protocol.MethodWorktreeList, protocol.WorktreeListParams{ProjectID: projectID}, &r)
	return r.Worktrees, err
}

// WorktreeRemove removes a worktree (see protocol.WorktreeRemoveParams).
func (c *Client) WorktreeRemove(ctx context.Context, p protocol.WorktreeRemoveParams) (protocol.WorktreeRemoveResult, error) {
	var r protocol.WorktreeRemoveResult
	err := c.Call(ctx, protocol.MethodWorktreeRemove, p, &r)
	return r, err
}

// HistorySearch searches the archive of ended sessions.
func (c *Client) HistorySearch(ctx context.Context, p protocol.HistorySearchParams) ([]history.Hit, error) {
	var r protocol.HistorySearchResult
	err := c.Call(ctx, protocol.MethodHistorySearch, p, &r)
	return r.Hits, err
}

// HistoryGet returns an archived session with its terminal text.
func (c *Client) HistoryGet(ctx context.Context, id string) (protocol.HistoryDetail, error) {
	var r protocol.HistoryDetail
	err := c.Call(ctx, protocol.MethodHistoryGet, protocol.HistoryRef{ID: id}, &r)
	return r, err
}

// HistoryDelete removes an archived session.
func (c *Client) HistoryDelete(ctx context.Context, id string) error {
	return c.Call(ctx, protocol.MethodHistoryDelete, protocol.HistoryRef{ID: id}, nil)
}

// HistoryResume starts a session that reopens an archived session's agent
// conversation.
func (c *Client) HistoryResume(ctx context.Context, p protocol.HistoryResumeParams) (protocol.SessionInfo, error) {
	var r protocol.SessionInfo
	err := c.Call(ctx, protocol.MethodHistoryResume, p, &r)
	return r, err
}

// WorktreeRemoveMerged removes a project's orphaned, already merged
// worktrees (see protocol.WorktreeRemoveMergedParams).
func (c *Client) WorktreeRemoveMerged(ctx context.Context, p protocol.WorktreeRemoveMergedParams) (protocol.WorktreeRemoveMergedResult, error) {
	var r protocol.WorktreeRemoveMergedResult
	err := c.Call(ctx, protocol.MethodWorktreeRemoveMerged, p, &r)
	return r, err
}

// WorktreeCopy copies files from the main folder into a worktree (and,
// with Save, writes them into a new .panal.yaml).
func (c *Client) WorktreeCopy(ctx context.Context, p protocol.WorktreeCopyParams) (protocol.WorktreeCopyResult, error) {
	var r protocol.WorktreeCopyResult
	err := c.Call(ctx, protocol.MethodWorktreeCopy, p, &r)
	return r, err
}

// WorktreeMerge merges a worktree's branch into its base in the main tree.
func (c *Client) WorktreeMerge(ctx context.Context, id string) (gitx.MergeResult, error) {
	var r gitx.MergeResult
	err := c.Call(ctx, protocol.MethodWorktreeMerge, protocol.WorktreeRef{ID: id}, &r)
	return r, err
}

// WorktreePR pushes a worktree's branch and returns the pull request page
// (dryRun: only the remote and URL that would be used).
func (c *Client) WorktreePR(ctx context.Context, id string, dryRun bool) (gitx.PRResult, error) {
	var r gitx.PRResult
	err := c.Call(ctx, protocol.MethodWorktreePR, protocol.WorktreePRParams{ID: id, DryRun: dryRun}, &r)
	return r, err
}

// ForgeStatus reports the pull request of a session's or worktree's branch.
func (c *Client) ForgeStatus(ctx context.Context, ref protocol.ForgeRef) (protocol.ForgeStatus, error) {
	var r protocol.ForgeStatus
	err := c.Call(ctx, protocol.MethodForgeStatus, ref, &r)
	return r, err
}

// ForgeComments lists the comments of a pull request.
// ForgeList lists the pull requests of a session's branches (forge.list).
func (c *Client) ForgeList(ctx context.Context, p protocol.ForgeListParams) (protocol.ForgeList, error) {
	var r protocol.ForgeList
	err := c.Call(ctx, protocol.MethodForgeList, p, &r)
	return r, err
}

func (c *Client) ForgeComments(ctx context.Context, p protocol.ForgeCommentsParams) ([]forge.Comment, error) {
	var r []forge.Comment
	err := c.Call(ctx, protocol.MethodForgeComments, p, &r)
	return r, err
}

// ForgeRequireReview makes panal/review a required check of the
// project's default branch (GitHub).
func (c *Client) ForgeRequireReview(ctx context.Context, projectID string) (protocol.ForgeRequireReview, error) {
	var r protocol.ForgeRequireReview
	err := c.Call(ctx, protocol.MethodForgeRequireReview, protocol.ForgeRequireReviewParams{ProjectID: projectID}, &r)
	return r, err
}

// ForgeMerge merges a pull request on the host.
func (c *Client) ForgeMerge(ctx context.Context, p protocol.ForgeMergeParams) (protocol.ForgeStatus, error) {
	var r protocol.ForgeStatus
	err := c.Call(ctx, protocol.MethodForgeMerge, p, &r)
	return r, err
}

// ForgeCreate pushes the branch and opens its pull request.
func (c *Client) ForgeCreate(ctx context.Context, p protocol.ForgeCreateParams) (protocol.ForgeStatus, error) {
	var r protocol.ForgeStatus
	err := c.Call(ctx, protocol.MethodForgeCreate, p, &r)
	return r, err
}

// WorktreeOpen opens a worktree (or a session's folder) in the editor or
// Finder.
func (c *Client) WorktreeOpen(ctx context.Context, p protocol.WorktreeOpenParams) error {
	return c.Call(ctx, protocol.MethodWorktreeOpen, p, nil)
}

// MsgPeers lists the sessions of the caller's project (or, outside a
// session, of sessionID's).
func (c *Client) MsgPeers(ctx context.Context, sessionID string) (protocol.MsgPeers, error) {
	var r protocol.MsgPeers
	err := c.Call(ctx, protocol.MethodMsgPeers, protocol.MsgPeersParams{SessionID: sessionID}, &r)
	return r, err
}

// MsgSend sends a message (see protocol.MsgSendParams).
func (c *Client) MsgSend(ctx context.Context, p protocol.MsgSendParams) ([]mailbox.Message, error) {
	var r protocol.MsgList
	err := c.Call(ctx, protocol.MethodMsgSend, p, &r)
	return r.Messages, err
}

// ReviewStart starts a review of the pull request of a session's branch.
func (c *Client) ReviewStart(ctx context.Context, p protocol.ReviewStartParams) (protocol.Review, error) {
	var r protocol.Review
	err := c.Call(ctx, protocol.MethodReviewStart, p, &r)
	return r, err
}

// ReviewFix starts a session that makes the changes the latest review of
// a pull request no session works on asked for.
func (c *Client) ReviewFix(ctx context.Context, p protocol.ReviewFixParams) (protocol.Review, error) {
	var r protocol.Review
	err := c.Call(ctx, protocol.MethodReviewFix, p, &r)
	return r, err
}

// ReviewSubmit reports a reviewer session's verdict (from inside it).
func (c *Client) ReviewSubmit(ctx context.Context, p protocol.ReviewSubmitParams) (protocol.Review, error) {
	var r protocol.Review
	err := c.Call(ctx, protocol.MethodReviewSubmit, p, &r)
	return r, err
}

// Reviews lists the reviews of a project (id or name; "" for all), newest
// first.
func (c *Client) Reviews(ctx context.Context, projectID string) ([]protocol.Review, error) {
	var r []protocol.Review
	err := c.Call(ctx, protocol.MethodReviewList, protocol.ReviewListParams{ProjectID: projectID}, &r)
	return r, err
}

// ForgeProject lists a project's pull requests (whoever opened them) and
// its reviewer.
func (c *Client) ForgeProject(ctx context.Context, projectID string, refresh bool) (protocol.ForgeProject, error) {
	var r protocol.ForgeProject
	err := c.Call(ctx, protocol.MethodForgeProject, protocol.ForgeProjectParams{ProjectID: projectID, Refresh: refresh}, &r)
	return r, err
}

// UsagePlans is the newest plan usage of each agent; refresh reads what
// the agents wrote on disk again first.
func (c *Client) UsagePlans(ctx context.Context, refresh bool) ([]protocol.Usage, error) {
	var r protocol.UsagePlansResult
	err := c.Call(ctx, protocol.MethodUsagePlans, protocol.UsagePlansParams{Refresh: refresh}, &r)
	return r.Plans, err
}

// ForgeNeeds is every project's pull requests of panal's (forge.needs);
// refresh asks the hosts again.
func (c *Client) ForgeNeeds(ctx context.Context, refresh bool) (protocol.ForgeNeeds, error) {
	var r protocol.ForgeNeeds
	err := c.Call(ctx, protocol.MethodForgeNeeds, protocol.ForgeNeedsParams{Refresh: refresh}, &r)
	return r, err
}

// ConfigExport is the configuration to carry to another computer.
func (c *Client) ConfigExport(ctx context.Context) (protocol.ConfigBundle, error) {
	var r protocol.ConfigBundle
	err := c.Call(ctx, protocol.MethodConfigExport, nil, &r)
	return r, err
}

// ConfigImport applies (or with DryRun previews) a configuration bundle.
func (c *Client) ConfigImport(ctx context.Context, p protocol.ConfigImportParams) (protocol.ConfigImportResult, error) {
	var r protocol.ConfigImportResult
	err := c.Call(ctx, protocol.MethodConfigImport, p, &r)
	return r, err
}

// Learnings lists the learnings reviewers proposed (project id or name,
// "" for all; state "" for all), newest first.
func (c *Client) Learnings(ctx context.Context, projectID, state string) ([]protocol.Learning, error) {
	var r []protocol.Learning
	err := c.Call(ctx, protocol.MethodLearningList, protocol.LearningListParams{ProjectID: projectID, State: state}, &r)
	return r, err
}

// LearningDecide accepts, rejects or removes a learning.
// Roles is a project's roles (id or name), whether trusted, and their runs.
func (c *Client) Roles(ctx context.Context, projectID string) (protocol.ProjectRoles, error) {
	var r protocol.ProjectRoles
	err := c.Call(ctx, protocol.MethodRoleList, protocol.RoleListParams{ProjectID: projectID}, &r)
	return r, err
}

// RoleTrust trusts a project's roles as they are now.
func (c *Client) RoleTrust(ctx context.Context, projectID string) (protocol.ProjectRoles, error) {
	var r protocol.ProjectRoles
	err := c.Call(ctx, protocol.MethodRoleTrust, protocol.RoleTrustParams{ProjectID: projectID}, &r)
	return r, err
}

// RoleRetry lets a role run again on a pull request where it gave up.
func (c *Client) RoleRetry(ctx context.Context, p protocol.RoleRetryParams) error {
	return c.Call(ctx, protocol.MethodRoleRetry, p, nil)
}

// RoleDone is a role's last step (from the session doing it).
func (c *Client) RoleDone(ctx context.Context, p protocol.RoleDoneParams) (protocol.RoleRun, error) {
	var r protocol.RoleRun
	err := c.Call(ctx, protocol.MethodRoleDone, p, &r)
	return r, err
}

func (c *Client) LearningDecide(ctx context.Context, p protocol.LearningDecideParams) (protocol.Learning, error) {
	var r protocol.Learning
	err := c.Call(ctx, protocol.MethodLearningDecide, p, &r)
	return r, err
}

// MsgList lists messages (a session sees only its own).
func (c *Client) MsgList(ctx context.Context, p protocol.MsgListParams) ([]mailbox.Message, error) {
	var r protocol.MsgList
	err := c.Call(ctx, protocol.MethodMsgList, p, &r)
	return r.Messages, err
}

// MsgTake returns the calling session's pending messages and marks them
// delivered.
func (c *Client) MsgTake(ctx context.Context, intro bool) (protocol.MsgTakeResult, error) {
	var r protocol.MsgTakeResult
	err := c.Call(ctx, protocol.MethodMsgTake, protocol.MsgTakeParams{Intro: intro}, &r)
	return r, err
}

// MsgTakePeek is MsgTake without marking them delivered (see MsgAck).
// With recap (a conversation just compacted) it also asks for the
// session's recap.
func (c *Client) MsgTakePeek(ctx context.Context, intro, recap bool) (protocol.MsgTakeResult, error) {
	var r protocol.MsgTakeResult
	err := c.Call(ctx, protocol.MethodMsgTake, protocol.MsgTakeParams{Intro: intro, Peek: true, Recap: recap}, &r)
	return r, err
}

// MsgAck marks the calling session's messages ids delivered.
func (c *Client) MsgAck(ctx context.Context, ids []int) error {
	return c.Call(ctx, protocol.MethodMsgAck, protocol.MsgAckParams{IDs: ids}, nil)
}

// MsgDeliver nudges sessionID about its pending messages (the user only).
// MsgRelease delivers every message held in a project (manual mode) and
// returns for how many sessions there were.
func (c *Client) MsgRelease(ctx context.Context, projectID string) (int, error) {
	var r struct {
		Released int `json:"released"`
	}
	err := c.Call(ctx, protocol.MethodMsgRelease, protocol.MsgReleaseParams{ProjectID: projectID}, &r)
	return r.Released, err
}

func (c *Client) MsgDeliver(ctx context.Context, sessionID string) (int, error) {
	var r struct {
		Pending int `json:"pending"`
	}
	err := c.Call(ctx, protocol.MethodMsgDeliver, protocol.MsgDeliverParams{SessionID: sessionID}, &r)
	return r.Pending, err
}

// Launches lists the sessions outside bots asked for, waiting for the user.
func (c *Client) Launches(ctx context.Context) ([]protocol.LaunchRequest, error) {
	var r protocol.LaunchList
	err := c.Call(ctx, protocol.MethodLaunchList, nil, &r)
	return r.Launches, err
}

// LaunchDecide approves or rejects a pending launch.
func (c *Client) LaunchDecide(ctx context.Context, id string, approve bool) error {
	return c.Call(ctx, protocol.MethodLaunchDecide, protocol.LaunchDecideParams{ID: id, Approve: approve}, nil)
}
