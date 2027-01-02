// Package protocol defines the wire format between the panal daemon and its
// clients.
//
// Control traffic is newline-delimited JSON: the client writes one Request
// per line and the daemon answers with one Response per line. A connection may
// carry any number of sequential control requests.
//
// Two methods take over the connection after their (successful) response:
//
//   - events.subscribe: the daemon streams Event values, one JSON object per line.
//   - session.attach: both sides switch to binary frames (see frame.go).
package protocol

import (
	"encoding/json"
	"time"

	"github.com/elionaz/panal/internal/forge"
	"github.com/elionaz/panal/internal/gitx"
	"github.com/elionaz/panal/internal/history"
	"github.com/elionaz/panal/internal/mailbox"
	"github.com/elionaz/panal/internal/profile"
	"github.com/elionaz/panal/internal/project"
)

// Version is the protocol version, reported by daemon.ping. Additive
// changes (new methods, new optional fields, new event types) keep it;
// anything an older peer would misread (a removed or renamed method or
// field, a changed meaning or frame layout) bumps it. Daemons before 0.4.0
// do not report it: they speak version 1.
const Version = 1

// Environment variables injected into every session.
const (
	EnvSession = "PANAL_SESSION"
	EnvSock    = "PANAL_SOCK"
	// EnvProof proves a request comes from the session EnvSession names,
	// for a process the daemon cannot place in that session's process tree
	// (a tool Hermes Agent runs in its shared gateway): the client sends
	// both with each request (Request.Session, Request.Proof).
	EnvProof = "PANAL_SESSION_PROOF"
)

// Method names.
const (
	MethodProjectAdd = "project.add"
	// MethodProjectClone clones a git repository into a folder and adds
	// it as a project.
	MethodProjectClone = "project.clone"
	// MethodProjectCreate makes a new folder with a git repository (and,
	// asked, its GitHub repository) and adds it as a project.
	MethodProjectCreate = "project.create"
	MethodProjectList   = "project.list"
	MethodProjectRemove = "project.remove"
	// MethodProjectReorder sets the project order (the sidebar's).
	MethodProjectReorder = "project.reorder"
	// MethodProjectUpdate renames a project or changes its badge.
	MethodProjectUpdate = "project.update"
	MethodSessionSpawn  = "session.spawn"
	MethodSessionList   = "session.list"
	MethodSessionKill   = "session.kill"
	MethodSessionResize = "session.resize"
	MethodSessionNotify = "session.notify"
	MethodSessionAck    = "session.ack"
	MethodSessionAttach = "session.attach"
	MethodSessionTail   = "session.tail"
	// MethodSessionRename sets (or, with an empty name, clears) a
	// session's display name.
	MethodSessionRename = "session.rename"
	// MethodSessionReorder sets the order of one project's sessions.
	MethodSessionReorder = "session.reorder"
	// Sessions restored from a previous daemon run (state suspended).
	MethodSessionResume   = "session.resume"
	MethodSessionDiscard  = "session.discard"
	MethodProfileList     = "profile.list"
	MethodProfileCatalog  = "profile.catalog"
	MethodProfileSave     = "profile.save"
	MethodProfileDelete   = "profile.delete"
	MethodProfileReorder  = "profile.reorder"
	MethodProfileRescan   = "profile.rescan"
	MethodProfileInstall  = "profile.install"
	MethodProfileModels   = "profile.models"
	MethodSettingsGet     = "settings.get"
	MethodSettingsSave    = "settings.save"
	MethodEventsSubscribe = "events.subscribe"
	MethodDaemonPing      = "daemon.ping"
	MethodDaemonShutdown  = "daemon.shutdown"

	// Git worktrees and diffs.
	MethodProjectGit     = "project.git"
	MethodSessionDiff    = "session.diff"
	MethodWorktreeDiff   = "worktree.diff"
	MethodWorktreeList   = "worktree.list"
	MethodWorktreeRemove = "worktree.remove"
	// MethodWorktreeRemoveMerged removes a project's orphaned worktrees
	// whose branch is already merged (and that have nothing uncommitted).
	MethodWorktreeRemoveMerged = "worktree.removeMerged"
	MethodWorktreeMerge        = "worktree.merge"
	MethodWorktreePR           = "worktree.pr"
	MethodWorktreeOpen         = "worktree.open"
	// Past sessions (internal/history).
	MethodHistorySearch = "history.search"
	MethodHistoryGet    = "history.get"
	MethodHistoryDelete = "history.delete"
	MethodHistoryResume = "history.resume"
	// MethodWorktreeCopy copies files from the main folder into a worktree
	// (and can write them into a new .panal.yaml).
	MethodWorktreeCopy = "worktree.copy"

	// Pull requests on the code host (GitHub through gh, GitLab through
	// glab), for a session's or worktree's branch.
	MethodForgeStatus  = "forge.status"
	MethodForgeList    = "forge.list"
	MethodForgeProject = "forge.project"
	// forge.needs: the pull requests of every project that are panal's
	// (a session's or worktree's branch, or reviewed by panal), for the
	// "Needs me" view and each session's stage.
	MethodForgeNeeds    = "forge.needs"
	MethodForgeComments = "forge.comments"
	MethodForgeMerge    = "forge.merge"
	// MethodForgeRequireReview makes panal/review a required check of the
	// project's default branch on GitHub (ForgeRequireReviewParams →
	// ForgeRequireReview).
	MethodForgeRequireReview = "forge.requireReview"
	MethodForgeCreate        = "forge.create"

	// Messages between the sessions of a project (panal msg). The
	// daemon tells the sender from the connection: a call from inside a
	// session is from that session whatever its params say.
	MethodMsgPeers   = "msg.peers"
	MethodMsgSend    = "msg.send"
	MethodMsgList    = "msg.list"
	MethodMsgTake    = "msg.take"
	MethodMsgDeliver = "msg.deliver"
	MethodMsgAck     = "msg.ack"
	// MethodMsgRelease delivers every held message of a project (manual
	// mode): only the user can.
	MethodMsgRelease = "msg.release"

	// The user's standing instructions for the agents (topic files),
	// handed to sessions when they start.
	MethodInstructionsList    = "instructions.list"
	MethodInstructionsSave    = "instructions.save"
	MethodInstructionsDelete  = "instructions.delete"
	MethodInstructionsReorder = "instructions.reorder"
	MethodInstructionsShow    = "instructions.show"

	// Hermes Agent's hooks live in its own config.yaml: the user connects
	// it once (panal's hook entries added there) and can disconnect it.
	MethodHermesStatus     = "hermes.status"
	MethodHermesConnect    = "hermes.connect"
	MethodHermesDisconnect = "hermes.disconnect"

	// Continue a session's work with another agent (or the same one in a
	// worktree): handoffNote drafts the summary, handoff starts the new
	// session with it and closes the old one.
	MethodSessionHandoffNote = "session.handoffNote"
	MethodSessionHandoff     = "session.handoff"

	// The isolated Chrome of each session (package browser).
	MethodBrowserStatus  = "browser.status"
	MethodBrowserPrepare = "browser.prepare"
	MethodBrowserOpen    = "browser.open"
	MethodBrowserClose   = "browser.close"

	// Launches asked by an outside bot (Grok Bot): they wait for the
	// user (launch.list, launch.decide); see Origin.
	MethodLaunchList   = "launch.list"
	MethodLaunchDecide = "launch.decide"

	// Reviews of a session's pull request by another agent session (the
	// reviewer): review.start launches it, the reviewer reports its
	// verdict with review.submit (from inside its session), review.list
	// is the latest ones.
	MethodReviewStart  = "review.start"
	MethodReviewSubmit = "review.submit"
	MethodReviewList   = "review.list"
	// review.fix starts a session that makes the changes the latest
	// review of a pull request no session works on asked for.
	MethodReviewFix = "review.fix"

	// Learnings reviewers proposed for every session of a project: the
	// accepted ones become an instructions topic of the project.
	MethodLearningList   = "learning.list"
	MethodLearningDecide = "learning.decide"
	// Roles (docs/roles.md): agents panal sets to work at a pull
	// request's moments, from the repository's .panal.yaml.
	MethodRoleList  = "role.list"
	MethodRoleTrust = "role.trust"
	MethodRoleRetry = "role.retry"
	MethodRoleDone  = "role.done"

	// config.export is the configuration to carry to another computer
	// (ConfigBundle); config.import applies one (ConfigImportParams).
	MethodConfigExport = "config.export"
	MethodConfigImport = "config.import"

	// usage.plans is the newest plan usage of each agent's account, kept
	// once its sessions are gone (UsagePlansParams).
	MethodUsagePlans = "usage.plans"
)

// Origins: who asked for a session when it was not the user (an outside
// bot driving the panal CLI; SessionInfo.Origin, LaunchRequest.Origin).
const OriginGrokBot = "grokbot"

// OriginReviewer: a session panal started to review a pull request
// (review.start).
const OriginReviewer = "reviewer"

// OriginFixer: a session panal started to make the changes a review asked
// for (review.fix).
const OriginFixer = "fixer"

// OriginRole: a session panal started for one of the project's roles
// (docs/roles.md).
const OriginRole = "role"

// PanalOrigin: the origin is panal's own (a session it started for a pull
// request), not an outside bot's.
func PanalOrigin(origin string) bool {
	return origin == OriginReviewer || origin == OriginFixer || origin == OriginRole
}

// OriginName is how the user knows an origin's bot.
func OriginName(origin string) string {
	switch origin {
	case OriginGrokBot:
		return "Grok Bot"
	case OriginReviewer:
		return "Reviewer"
	case OriginFixer:
		return "Fixer"
	case OriginRole:
		return "Role"
	}
	return origin
}

// Session modes (SpawnParams.Mode, SessionInfo.Mode).
const (
	ModeSame     = "same"
	ModeWorktree = "worktree"
)

// Request is a single control call.
type Request struct {
	ID     uint64          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
	// Session and Proof are the caller's $PANAL_SESSION and
	// $PANAL_SESSION_PROOF: who calls, when the process tree cannot tell.
	Session string `json:"session,omitempty"`
	Proof   string `json:"proof,omitempty"`
}

// Response answers the Request with the same ID. Exactly one of Result or
// Error is meaningful.
type Response struct {
	ID     uint64          `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	// Error is the (English) error message. User-facing refusals also
	// carry a stable ErrorCode (see package apierr) and structured
	// ErrorData, so UIs can render them in their language; clients fall
	// back to Error for codes they do not know.
	Error     string          `json:"error,omitempty"`
	ErrorCode string          `json:"errorCode,omitempty"`
	ErrorData json.RawMessage `json:"errorData,omitempty"`
}

// Params and results.

type ProjectAddParams struct {
	Path string `json:"path"`
	Name string `json:"name,omitempty"`
}

// ProjectCloneParams clones Repo (owner/repo for GitHub, or any git URL)
// into Dir/<repository name> and adds it as a project.
type ProjectCloneParams struct {
	Repo string `json:"repo"`
	// Dir is the folder the repository's folder goes in (absolute).
	Dir  string `json:"dir"`
	Name string `json:"name,omitempty"`
}

// ProjectCreateParams makes Dir/Name a new repository (a README, a first
// commit) and adds it as a project; GitHub also creates the repository on
// GitHub (private unless Public) with gh, as origin, and pushes.
type ProjectCreateParams struct {
	Name   string `json:"name"`
	Dir    string `json:"dir"`
	GitHub bool   `json:"github,omitempty"`
	Public bool   `json:"public,omitempty"`
}

// ProjectCreateResult is the new project; GitHubError says why its GitHub
// repository was not made (the project exists anyway).
type ProjectCreateResult struct {
	Project     project.Project `json:"project"`
	GitHubURL   string          `json:"githubUrl,omitempty"`
	GitHubError string          `json:"githubError,omitempty"`
}

type ProjectRef struct {
	ID string `json:"id"`
}

type ProjectList struct {
	Projects []project.Project `json:"projects"`
}

// ProfileList is the result of profile.list/save/delete/reorder/rescan:
// every effective profile (hidden ones included), in menu order.
type ProfileList struct {
	Profiles []profile.Profile `json:"profiles"`
}

// ProfileModelsParams asks for the models profile ProfileID offers
// (cached a while; Refresh asks the agent again).
type ProfileModelsParams struct {
	ProfileID string `json:"profileId"`
	Refresh   bool   `json:"refresh,omitempty"`
}

// ProfileModels is what profile.models returns. Models are listed live
// from the agent (its command, its cache file or its aliases), so new
// ones show up by themselves. TakesModel: a model can be chosen at all;
// Listed: the agent has a list (else the model is typed); Error: why the
// list could not be read (a model can still be typed). The agent's own
// default (no model) is not in Models.
type ProfileModels struct {
	ProfileID  string          `json:"profileId"`
	TakesModel bool            `json:"takesModel"`
	Listed     bool            `json:"listed"`
	Models     []profile.Model `json:"models"`
	Error      string          `json:"error,omitempty"`
	FetchedAt  time.Time       `json:"fetchedAt,omitzero"`
}

// CatalogInfo is a catalog entry plus detection.
type CatalogInfo struct {
	profile.CatalogEntry
	// Command is the default command (the first binary found).
	Command   string `json:"command"`
	Installed bool   `json:"installed"`
	Path      string `json:"path,omitempty"`
}

type ProfileCatalog struct {
	Entries []CatalogInfo `json:"entries"`
}

// ProfileInstallParams installs catalog agent ProfileID with its catalog
// install command, run in a new shell session of project ProjectID (its
// output and any password prompt in view); a successful install rescans.
type ProfileInstallParams struct {
	ProfileID string `json:"profileId"`
	ProjectID string `json:"projectId"`
	Cols      uint16 `json:"cols,omitempty"`
	Rows      uint16 `json:"rows,omitempty"`
}

// HermesStatus is whether panal's hooks are in Hermes' config.yaml
// (ConfigPath): Connected when any is, Current when all of them are, with
// this daemon's executable.
type HermesStatus struct {
	ConfigPath string `json:"configPath"`
	Connected  bool   `json:"connected"`
	Current    bool   `json:"current"`
}

// ProfileSaveParams upserts a profiles.yaml entry. Entry holds the desired
// values; fields equal to the inherited ones are not written.
type ProfileSaveParams struct {
	Entry profile.Entry `json:"entry"`
}

type ProfileRef struct {
	ID string `json:"id"`
}

// ProfileReorderParams moves IDs to the front, in order.
type ProfileReorderParams struct {
	IDs []string `json:"ids"`
}

// ProjectUpdateParams changes a project's name, badge color or badge icon;
// a nil field is left as is, an empty Color or Icon goes back to automatic.
type ProjectUpdateParams struct {
	ID    string  `json:"id"`
	Name  *string `json:"name,omitempty"`
	Color *string `json:"color,omitempty"`
	Icon  *string `json:"icon,omitempty"`
	// Messages: auto | manual | default (see project.Project.Messages).
	Messages *string `json:"messages,omitempty"`
	// AutoApproveBots: see project.Project.AutoApproveBots.
	AutoApproveBots *bool `json:"autoApproveBots,omitempty"`
	// Review settings: see project.Project.Review (ReviewProfile "" is
	// the session's own agent, ReviewRounds 0 the default).
	ReviewAuto    *bool   `json:"reviewAuto,omitempty"`
	ReviewProfile *string `json:"reviewProfile,omitempty"`
	// ReviewModel: the reviewer's model ("": the agent's default).
	ReviewModel     *string `json:"reviewModel,omitempty"`
	ReviewAutoMerge *bool   `json:"reviewAutoMerge,omitempty"`
	// ReviewBlock: no merge without the reviewer's approval (and its
	// commit status on the host).
	ReviewBlock  *bool `json:"reviewBlock,omitempty"`
	ReviewRounds *int  `json:"reviewRounds,omitempty"`
	// ReviewLearnings: approve | auto | off (project.Review.Learnings).
	ReviewLearnings *string `json:"reviewLearnings,omitempty"`
	// ReviewFix: off | ask | auto (project.Review.Fix); ReviewFixProfile:
	// the agent that makes the changes ("": the pull request's own).
	ReviewFix        *string `json:"reviewFix,omitempty"`
	ReviewFixProfile *string `json:"reviewFixProfile,omitempty"`
	// ReviewReset: reviewer settings that go back to the general ones
	// (auto, agent, model, merge, rounds, learnings, fix, fixAgent).
	ReviewReset []string `json:"reviewReset,omitempty"`
}

// ProjectReorderParams moves project IDs to the front, in order.
type ProjectReorderParams struct {
	IDs []string `json:"ids"`
}

// SessionReorderParams moves session IDs (all of ProjectID) to the front
// of that project's sessions, in order. Sessions of other projects keep
// their positions.
type SessionReorderParams struct {
	ProjectID string   `json:"projectId"`
	IDs       []string `json:"ids"`
}

type SpawnParams struct {
	// ProjectID accepts a project id or name.
	ProjectID string `json:"projectId"`
	ProfileID string `json:"profileId"`
	Cols      uint16 `json:"cols,omitempty"`
	Rows      uint16 `json:"rows,omitempty"`
	// Mode is same (the project folder; default) or worktree (a new git
	// worktree on a new branch, under the panal runtime dir).
	Mode string `json:"mode,omitempty"`
	// Branch for a new worktree (default agent/<profile>-<id>; sanitized
	// and made unique). Base is the branch/commit it starts from (default:
	// the project's current branch).
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base,omitempty"`
	// WorktreeID reopens an existing panal worktree (implies worktree
	// mode; Branch and Base are ignored).
	WorktreeID string `json:"worktreeId,omitempty"`
	// TrustSetup trusts the repository's worktree setup command (as shown
	// by the setup_untrusted error) and runs it; SkipSetup creates the
	// worktree without running it. Both only matter for a new worktree.
	TrustSetup bool `json:"trustSetup,omitempty"`
	SkipSetup  bool `json:"skipSetup,omitempty"`
	// Prompt is the agent's first task: given as its first prompt when it
	// takes one (Claude Code, codex), else typed as a line pointing at a
	// file with it once the agent waits for input.
	Prompt string `json:"prompt,omitempty"`
	// Model is the agent's model (profile.models lists them; "": the
	// agent's default). It is kept when the session is resumed.
	Model string `json:"model,omitempty"`
}

// GitInfo is a session's (or worktree's) change summary, refreshed lazily
// (on idle/done/exit and on demand, throttled).
type GitInfo struct {
	// Files changed against the base (worktree: merge base with the base
	// branch, committed + uncommitted; same folder: HEAD), untracked
	// included.
	Files int `json:"files"`
	// Uncommitted paths (git status).
	Uncommitted int `json:"uncommitted"`
	// Ahead: commits on the branch that the base does not have.
	Ahead int `json:"ahead"`
	// Head: the branch checked out (empty: detached HEAD).
	Head string `json:"head,omitempty"`
	// Merged (worktrees): the branch has commits of its own and the base
	// already holds them, merged or squash-merged. With no uncommitted
	// changes the worktree can go without losing anything.
	Merged bool      `json:"merged,omitempty"`
	At     time.Time `json:"at"`
}

// ProjectGitParams / ProjectGit: what the spawn menu needs to offer the
// worktree mode.
type ProjectGitParams struct {
	ProjectID string `json:"projectId"`
}

type ProjectGit struct {
	IsRepo        bool     `json:"isRepo"`
	Root          string   `json:"root,omitempty"`
	CurrentBranch string   `json:"currentBranch,omitempty"`
	DefaultBase   string   `json:"defaultBase,omitempty"`
	Branches      []string `json:"branches"`
	// Error explains why worktrees are unavailable (not a repo, no
	// commits); ErrorCode is its apierr code (git_missing | not_a_repo |
	// no_commits).
	Error     string `json:"error,omitempty"`
	ErrorCode string `json:"errorCode,omitempty"`
}

// DiffParams selects a session's or a worktree's diff. Stat skips the
// patch text.
type DiffParams struct {
	SessionID  string `json:"sessionId,omitempty"`
	WorktreeID string `json:"worktreeId,omitempty"`
	Stat       bool   `json:"stat,omitempty"`
}

// DiffResult is session.diff / worktree.diff's result.
type DiffResult struct {
	// From is what the work tree is compared with (merge base / HEAD).
	From      string          `json:"from"`
	Files     []gitx.DiffFile `json:"files"`
	Additions int             `json:"additions"`
	Deletions int             `json:"deletions"`
	// Truncated: the patch text hit the 2 MB cap (see DiffFile.Truncated).
	Truncated  bool   `json:"truncated,omitempty"`
	PatchSize  int    `json:"patchSize"`
	Mode       string `json:"mode"`
	Dir        string `json:"dir"`
	WorktreeID string `json:"worktreeId,omitempty"`
	// Branch is the branch the folder is on now; StartBranch the one the
	// worktree was created on, and Branches every branch it worked on
	// (newest first), when they differ.
	Branch      string        `json:"branch,omitempty"`
	StartBranch string        `json:"startBranch,omitempty"`
	Branches    []string      `json:"branches,omitempty"`
	Base        string        `json:"base,omitempty"`
	Commits     []gitx.Commit `json:"commits"`
	Git         GitInfo       `json:"git"`
}

// Patch concatenates every file's patch.
func (d DiffResult) Patch() string {
	return gitx.DiffResult{Files: d.Files}.Patch()
}

type WorktreeListParams struct {
	ProjectID string `json:"projectId"`
}

// WorktreeInfo describes a panal worktree.
type WorktreeInfo struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Path      string    `json:"path"`
	Branch    string    `json:"branch"`
	Base      string    `json:"base"`
	ProfileID string    `json:"profileId,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// SessionIDs are the daemon's sessions in it (live or exited).
	SessionIDs []string `json:"sessionIds"`
	// Live: a running session uses it. Orphan: no session at all (it
	// ended and was removed, or the daemon restarted).
	Live   bool     `json:"live"`
	Orphan bool     `json:"orphan"`
	Git    *GitInfo `json:"git,omitempty"`
}

type WorktreeList struct {
	Worktrees []WorktreeInfo `json:"worktrees"`
}

// WorktreeRemoveParams: without Force the daemon refuses when uncommitted
// changes (or, with DeleteBranch, unmerged commits) would be lost. DryRun
// only reports that (Loss) without removing anything.
// WorktreeRemoveParams: TrustTeardown / SkipTeardown answer a
// teardown_untrusted refusal (trust the repository's worktree.teardown
// and run it, or remove without it).
type WorktreeRemoveParams struct {
	ID            string `json:"id"`
	Force         bool   `json:"force,omitempty"`
	DeleteBranch  bool   `json:"deleteBranch,omitempty"`
	DryRun        bool   `json:"dryRun,omitempty"`
	TrustTeardown bool   `json:"trustTeardown,omitempty"`
	SkipTeardown  bool   `json:"skipTeardown,omitempty"`
}

// WorktreeRemoveResult: Teardown (dry run) is the repository's
// worktree.teardown, run before the removal; TeardownError says how it
// failed (the worktree was removed anyway).
type WorktreeRemoveResult struct {
	Removed       bool            `json:"removed"`
	Loss          *gitx.LossError `json:"loss,omitempty"`
	Teardown      *TeardownInfo   `json:"teardown,omitempty"`
	TeardownError string          `json:"teardownError,omitempty"`
}

// TeardownInfo is a repository's worktree.teardown and whether the user
// trusted it; Error (Command empty) says its .panal.yaml can't be read, so
// a removal must skip the teardown.
type TeardownInfo struct {
	Command string `json:"command"`
	Trusted bool   `json:"trusted"`
	File    string `json:"file"`
	Error   string `json:"error,omitempty"`
}

// HistorySearchParams: every word of Query must appear in the session
// (empty: the most recent ones); ProjectID (id or name) filters.
type HistorySearchParams struct {
	Query     string `json:"query"`
	ProjectID string `json:"projectId,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

type HistorySearchResult struct {
	Hits []history.Hit `json:"hits"`
}

type HistoryRef struct {
	ID string `json:"id"`
}

// HistoryDetail is an archived session with its terminal text; CanResume
// tells whether history.resume can reopen its agent conversation.
type HistoryDetail struct {
	Entry     history.Entry `json:"entry"`
	Text      string        `json:"text"`
	CanResume bool          `json:"canResume"`
}

// HistoryResumeParams starts a new session that reopens archived session
// ID's agent conversation in its folder.
type HistoryResumeParams struct {
	ID   string `json:"id"`
	Cols uint16 `json:"cols,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
}

// WorktreeRemoveMergedParams: DryRun only lists what would be removed.
type WorktreeRemoveMergedParams struct {
	ProjectID     string `json:"projectId"`
	DryRun        bool   `json:"dryRun,omitempty"`
	TrustTeardown bool   `json:"trustTeardown,omitempty"`
	SkipTeardown  bool   `json:"skipTeardown,omitempty"`
}

// WorktreeRemoveMergedResult lists the worktrees removed (with DryRun:
// those that would be) and the merged ones left, with why. Teardown (dry
// run) is the repository's worktree.teardown; TeardownFailed the removed
// worktrees whose teardown failed, with how.
type WorktreeRemoveMergedResult struct {
	Removed        []WorktreeInfo    `json:"removed"`
	Skipped        []WorktreeSkipped `json:"skipped"`
	Teardown       *TeardownInfo     `json:"teardown,omitempty"`
	TeardownFailed []WorktreeSkipped `json:"teardownFailed,omitempty"`
}

type WorktreeSkipped struct {
	Worktree WorktreeInfo `json:"worktree"`
	Reason   string       `json:"reason"`
}

type WorktreeRef struct {
	ID string `json:"id"`
}

// WorktreePRParams pushes a worktree's branch and returns the page that
// opens a pull request into its base (result: gitx.PRResult). DryRun only
// reports the remote and URL that would be used.
type WorktreePRParams struct {
	ID     string `json:"id"`
	DryRun bool   `json:"dryRun,omitempty"`
}

// ForgeRef names the branch a forge.* method is about: a session's (the
// branch its folder is on) or a worktree's.
type ForgeRef struct {
	SessionID  string `json:"sessionId,omitempty"`
	WorktreeID string `json:"worktreeId,omitempty"`
	// ProjectID with Number: that pull request of the project's
	// repository, whoever opened it (review.start). Repo: of the
	// repository in that subfolder of the project (ForgeProjectItem.Repo);
	// empty means the project's folder.
	ProjectID string `json:"projectId,omitempty"`
	Number    int    `json:"number,omitempty"`
	Repo      string `json:"repo,omitempty"`
	// Branch picks another branch the worktree worked on (one of its
	// Branches); empty means the branch it is on now.
	Branch string `json:"branch,omitempty"`
}

// ForgeListParams asks for the pull requests of a session's (or
// worktree's) branches; Refresh skips the cached answer.
type ForgeListParams struct {
	ForgeRef
	Refresh bool `json:"refresh,omitempty"`
}

// ForgeList is forge.list's result: the pull requests of the branches a
// session's worktree worked on, newest branch first (branches without
// one are left out).
type ForgeList struct {
	PRs []ForgeListItem `json:"prs"`
	// Unavailable: why there is no list (no gh/glab, no remote…).
	Unavailable string `json:"unavailable,omitempty"`
}

// ForgeListItem is one branch's pull request.
type ForgeListItem struct {
	Branch string    `json:"branch"`
	PR     *forge.PR `json:"pr"`
	// Current: the branch the folder is on now.
	Current bool `json:"current,omitempty"`
}

// ForgeStatus is forge.status's result (also returned by forge.merge and
// forge.create, refreshed).
type ForgeStatus struct {
	// Unavailable: why there is no integration for this branch, as an
	// apierr code (forge_unsupported, forge_cli_missing, forge_not_authed,
	// forge_on_base, pr_no_remote…); Message is its English text and
	// UnavailableData its data. The other fields may then be empty.
	Unavailable     string `json:"unavailable,omitempty"`
	Message         string `json:"message,omitempty"`
	UnavailableData any    `json:"unavailableData,omitempty"`
	Kind            string `json:"kind,omitempty"` // forge.GitHub | forge.GitLab
	Tool            string `json:"tool,omitempty"` // gh | glab
	Host            string `json:"host,omitempty"`
	Branch          string `json:"branch,omitempty"`
	Base            string `json:"base,omitempty"`
	// PR is the branch's pull request (nil: none yet).
	PR *forge.PR `json:"pr,omitempty"`
	// MergeMethods the repository allows (open PRs only), preferred first.
	MergeMethods []string `json:"mergeMethods,omitempty"`
	// For a new pull request: commits not in Base yet, and a suggested
	// title and body (from those commits).
	Ahead int    `json:"ahead"`
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty"`
	// Session is a suggested "Agent sessions" section for a new pull
	// request (the agents that worked on the branch, their models and
	// prompts, secrets removed); the app appends it to Body if the user
	// keeps it. Empty when there is an open pull request or no agent.
	Session string `json:"session,omitempty"`
	// After forge.merge: "merged", or "queued" when the host only
	// scheduled it (merge queue, auto-merge once checks pass).
	Result string `json:"result,omitempty"`
	// Warning: a step after the action failed (deleting the branch,
	// reading the new state); the action itself succeeded.
	Warning string `json:"warning,omitempty"`
	// Review is the latest review of PR (review.start), nil for none.
	Review *Review `json:"review,omitempty"`
}

// ForgeCommentsParams lists the comments of pull request Number.
type ForgeCommentsParams struct {
	ForgeRef
	Number int `json:"number"`
}

// ForgeMergeParams merges pull request Number on the host (Method: squash,
// merge or rebase; DeleteBranch removes the branch on the host only).
type ForgeMergeParams struct {
	ForgeRef
	Number       int    `json:"number"`
	Method       string `json:"method"`
	DeleteBranch bool   `json:"deleteBranch,omitempty"`
	// Head is the branch the user saw the pull request for: the merge is
	// refused (forge_head_mismatch) if the folder is on another one now.
	Head string `json:"head,omitempty"`
	// Force merges without the reviewer's approval in a project that
	// blocks it (review_blocks_merge otherwise).
	Force bool `json:"force,omitempty"`
}

// ForgeCreateParams pushes the branch and opens its pull request.
type ForgeCreateParams struct {
	ForgeRef
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	Draft bool   `json:"draft,omitempty"`
}

// WorktreeOpenParams opens a worktree (ID) or a session's folder
// (SessionID) in the editor or Finder.
type WorktreeOpenParams struct {
	ID        string `json:"id,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
	Target    string `json:"target"` // editor | finder
}

// PingResult is daemon.ping's. Version and Commit identify the daemon's
// build (internal/version); daemons before 0.2.0 send neither, so a client
// that finds an empty Version is talking to an older daemon. Protocol is
// the daemon's protocol Version (0 from daemons before 0.4.0: version 1).
type PingResult struct {
	OK       bool   `json:"ok"`
	Version  string `json:"version,omitempty"`
	Commit   string `json:"commit,omitempty"`
	Protocol int    `json:"protocol,omitempty"`
	// Exe is the daemon's executable (what agent hooks run): when it no
	// longer exists (the app was renamed or moved), the daemon needs a
	// restart from the new place.
	Exe string `json:"exe,omitempty"`
}

// ProtocolOf is the protocol version r reports (1 for daemons before 0.4.0).
func (r PingResult) ProtocolOf() int {
	if r.Protocol == 0 {
		return 1
	}
	return r.Protocol
}

// ShutdownParams are daemon.shutdown's. Without Force the daemon refuses
// while any session is still alive (only exited ones may be discarded).
type ShutdownParams struct {
	Force bool `json:"force,omitempty"`
}

type SessionRef struct {
	SessionID string `json:"sessionId"`
}

// SuspendedRef selects suspended sessions for session.resume / discard:
// one (SessionID) or All of them.
type SuspendedRef struct {
	SessionID string `json:"sessionId,omitempty"`
	All       bool   `json:"all,omitempty"`
}

// SessionBatch is session.resume / discard's result: the sessions handled
// (resumed: their new info; discarded: their last one) and, with All, the
// ones that failed. A single-session request fails with the error instead.
type SessionBatch struct {
	Sessions []SessionInfo `json:"sessions"`
	Failed   []BatchError  `json:"failed,omitempty"`
}

// BatchError is one failure of a batch (ErrorCode as in Response).
type BatchError struct {
	SessionID string          `json:"sessionId"`
	Error     string          `json:"error"`
	ErrorCode string          `json:"errorCode,omitempty"`
	ErrorData json.RawMessage `json:"errorData,omitempty"`
}

// RenameParams is session.rename's: Name is trimmed and capped at
// MaxSessionName runes; empty resets the session to its profile's name.
type RenameParams struct {
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
}

// MaxSessionName caps SessionInfo.Name (in runes).
const MaxSessionName = 80

type ResizeParams struct {
	SessionID string `json:"sessionId"`
	Cols      uint16 `json:"cols"`
	Rows      uint16 `json:"rows"`
}

type NotifyParams struct {
	SessionID string `json:"sessionId"`
	State     string `json:"state"`
	Kind      string `json:"kind,omitempty"`    // permission | question | done | error
	Message   string `json:"message,omitempty"` // shown in notifications
	// Activity describes what the agent is doing ("Reading main.go"). With
	// an empty State only the activity is updated. ActivityKind and
	// ActivityTarget are its structured form (see Live).
	Activity       string `json:"activity,omitempty"`
	ActivityKind   string `json:"activityKind,omitempty"`
	ActivityTarget string `json:"activityTarget,omitempty"`
	// Turn marks a new turn (prompt submitted): restarts the turn timer.
	Turn bool `json:"turn,omitempty"`
	// AgentSessionID is the agent's own session id from a hook payload
	// (claude session_id, codex thread-id), for resuming the conversation
	// after a daemon restart; Agent names the hook integration (claude |
	// codex). With an empty State and Activity only this is recorded.
	Agent          string `json:"agent,omitempty"`
	AgentSessionID string `json:"agentSessionId,omitempty"`
	TranscriptPath string `json:"transcriptPath,omitempty"`
	// Model is the agent's model (claude-opus-5-5…), from its hooks. Alone
	// (no State, Activity or AgentSessionID) only that is recorded.
	Model string `json:"model,omitempty"`
	// Usage is what the agent reported of its usage (Claude Code's status
	// line). Alone only that is recorded.
	Usage *Usage `json:"usage,omitempty"`
	// Commands (with Kind done): the shell commands in the agent's last
	// message, offered to paste into a shell session (never run by panal).
	Commands []string `json:"commands,omitempty"`
	// AgentCwd is the folder the agent's own session (AgentSessionID) works
	// in. A notify without SessionID (Hermes: its hooks run in a gateway
	// shared by every Hermes session) goes to the session the daemon finds
	// for AgentSessionID, else for AgentCwd.
	AgentCwd string `json:"agentCwd,omitempty"`
}

// Usage is what an agent reported of its usage, at At. Each part is
// optional: agents (and plans) report what they can.
type Usage struct {
	// Agent is the hook integration that reported it (claude): plan
	// limits belong to the agent's account, not to one session.
	Agent string `json:"agent"`
	// FiveHour and Weekly are the plan's usage windows (Claude Pro, Max…):
	// the short one and the long one. An agent whose plan has others (codex
	// free: 30 days) says how long each is (UsageWindow.Minutes).
	FiveHour *UsageWindow `json:"fiveHour,omitempty"`
	Weekly   *UsageWindow `json:"weekly,omitempty"`
	// CostUSD is the session's estimated cost at list price.
	CostUSD *float64 `json:"costUsd,omitempty"`
	// ContextPct is how full the session's context window is (0-100).
	ContextPct *float64  `json:"contextPct,omitempty"`
	At         time.Time `json:"at"`
}

// UsageWindow is a usage limit window: how much of it is used (0-100)
// and when it starts over (zero when unknown). Minutes is how long it is,
// 0 when it is the field's usual one (5 hours, a week).
type UsageWindow struct {
	UsedPct  float64   `json:"usedPct"`
	ResetsAt time.Time `json:"resetsAt,omitzero"`
	Minutes  int64     `json:"minutes,omitempty"`
}

// TailParams asks for the last Lines lines of a session's output.
type TailParams struct {
	SessionID string `json:"sessionId"`
	Lines     int    `json:"lines,omitempty"` // default 8, max 200
}

// TailResult is the ANSI-stripped tail of the scrollback, oldest first.
type TailResult struct {
	SessionID string   `json:"sessionId"`
	Lines     []string `json:"lines"`
}

// Progress mirrors a terminal progress report (OSC 9;4). State is
// normal | error | indeterminate | paused; Value is 0-100.
type Progress struct {
	State string `json:"state"`
	Value int    `json:"value"`
}

// Live is what a session is doing right now: its activity line, timers,
// stall flag and progress. It is embedded (flattened) in SessionInfo and in
// session.activity / session.state events.
type Live struct {
	// Activity is a short human description ("Editing main.go", or the
	// last meaningful line of output); ActivitySource is hook | output.
	// Hook activity is English; ActivityKind (thinking | edit | read |
	// bash | search | web | subagent | todo | mcp | tool) and
	// ActivityTarget let UIs render it in their language. Both are empty
	// for output-derived (verbatim) activity.
	Activity       string     `json:"activity,omitempty"`
	ActivityKind   string     `json:"activityKind,omitempty"`
	ActivityTarget string     `json:"activityTarget,omitempty"`
	ActivityAt     *time.Time `json:"activityAt,omitempty"`
	ActivitySource string     `json:"activitySource,omitempty"`
	// TurnStartedAt is when the current (or last) turn started;
	// TurnEndedAt is set once it ended (idle/exited).
	TurnStartedAt *time.Time `json:"turnStartedAt,omitempty"`
	TurnEndedAt   *time.Time `json:"turnEndedAt,omitempty"`
	LastOutputAt  *time.Time `json:"lastOutputAt,omitempty"`
	LastEventAt   *time.Time `json:"lastEventAt,omitempty"`
	// Stalled: a hook-driven turn saw no output nor events for
	// activity.stall_seconds.
	Stalled   bool       `json:"stalled,omitempty"`
	StalledAt *time.Time `json:"stalledAt,omitempty"`
	Progress  *Progress  `json:"progress,omitempty"`
}

// SubscribeParams identifies the subscriber. Client "ui" marks a desktop
// app that shows its own notifications (the daemon then stays quiet).
type SubscribeParams struct {
	Client string `json:"client,omitempty"`
}

// ClientUI is SubscribeParams.Client for desktop UIs.
const ClientUI = "ui"

type AttachParams struct {
	SessionID string `json:"sessionId"`
	// Optional initial size; zero means "leave as is".
	Cols uint16 `json:"cols,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
}

// PortInfo is one of a session's ports and the variables set to it.
type PortInfo struct {
	Name string   `json:"name,omitempty"`
	Port int      `json:"port"`
	Env  []string `json:"env"`
}

// SessionInfo describes a session on the wire.
type SessionInfo struct {
	// SuggestCopy (only in spawn's answer, for a new worktree of a
	// repository without .panal.yaml): files at its root that git
	// ignores and the worktree therefore lacks (.env…), to offer copying.
	SuggestCopy []string `json:"suggestCopy,omitempty"`
	// Port is the session's own port (PORT…), when its repository's
	// .panal.yaml asks for ports (PANAL_PORT is always set); Ports are all
	// of them, Port first (named ones have a Name).
	Port  int        `json:"port,omitempty"`
	Ports []PortInfo `json:"ports,omitempty"`
	// Permission is the permission mode its command line asks for: bypass
	// (runs everything unasked), auto-edit, plan, or "" (the agent asks).
	Permission string `json:"permission,omitempty"`
	ID         string `json:"id"`
	ProjectID  string `json:"projectId"`
	ProjectDir string `json:"projectDir"`
	ProfileID  string `json:"profileId"`
	// Name is the user-given display name (session.rename); empty means
	// "use the profile's name".
	Name string `json:"name,omitempty"`
	// ProjectName is the project's display name (for notifications).
	ProjectName string    `json:"projectName,omitempty"`
	Cmd         string    `json:"cmd"`
	Args        []string  `json:"args,omitempty"`
	Cwd         string    `json:"cwd"`
	Pid         int       `json:"pid"`
	CreatedAt   time.Time `json:"createdAt"`
	State       string    `json:"state"`
	ExitCode    *int      `json:"exitCode,omitempty"`
	Cols        uint16    `json:"cols"`
	Rows        uint16    `json:"rows"`
	// Attention: why the session needs the user. AttentionKind
	// (permission | question | done | error) is empty when it doesn't.
	// Unread stays true until session.ack (or the user types).
	AttentionKind    string     `json:"attentionKind,omitempty"`
	AttentionMessage string     `json:"attentionMessage,omitempty"`
	AttentionAt      *time.Time `json:"attentionAt,omitempty"`
	Unread           bool       `json:"unread,omitempty"`
	// MsgPending: messages from other sessions it has not got yet.
	MsgPending int `json:"msgPending,omitempty"`
	// MsgHold: why they wait (automatic delivery's reason: "unsent input",
	// "no turn end", "held" (manual project: the user delivers them),
	// "off"…; "" when they will arrive by themselves).
	MsgHold string `json:"msgHold,omitempty"`
	// Model: the agent's model id, when known (hooks or command line).
	Model string `json:"model,omitempty"`
	// Busy (shells): a command holds the terminal's foreground, so typed
	// text would go to it rather than to the prompt.
	Busy bool `json:"busy,omitempty"`
	// Draft (shells): text was typed at it without Enter, so what is typed
	// next would join it.
	Draft bool `json:"draft,omitempty"`
	// Commands are the shell commands its agent's last turn handed the
	// user (from its final message), offered to paste into a shell.
	Commands []string `json:"commands,omitempty"`
	// Usage: the last usage the agent reported (see Usage); nil when none.
	Usage *Usage `json:"usage,omitempty"`
	// BrowserURL: the DevTools URL of the session's own Chrome while it
	// runs (panal browser); "" when closed.
	BrowserURL string `json:"browserUrl,omitempty"`
	// Stopped: panal ended it (stop, close, continue with another
	// agent), so a non-zero exit code is not a failure.
	Stopped bool `json:"stopped,omitempty"`
	// ContinuedFrom are the sessions whose work this one continues
	// (session.handoff), oldest first.
	ContinuedFrom []string `json:"continuedFrom,omitempty"`
	// Origin: who asked for it when not the user (OriginGrokBot).
	Origin string `json:"origin,omitempty"`
	// Mode is same | worktree; worktree sessions name their worktree.
	Mode         string   `json:"mode,omitempty"`
	WorktreeID   string   `json:"worktreeId,omitempty"`
	WorktreePath string   `json:"worktreePath,omitempty"`
	Branch       string   `json:"branch,omitempty"`
	Base         string   `json:"base,omitempty"`
	Git          *GitInfo `json:"git,omitempty"`
	// Suspended sessions (state suspended) come from a previous daemon run:
	// SuspendedAt is when that daemon stopped; ResumeMode is how resuming
	// would restart the agent: agent (its own session id: same
	// conversation), args (the profile's resume_args) or fresh (the plain
	// command). ResumeError(Code) is the last failed resume attempt.
	SuspendedAt     *time.Time `json:"suspendedAt,omitempty"`
	ResumeMode      string     `json:"resumeMode,omitempty"`
	ResumeError     string     `json:"resumeError,omitempty"`
	ResumeErrorCode string     `json:"resumeErrorCode,omitempty"`
	Live
}

// Resume modes (SessionInfo.ResumeMode).
const (
	ResumeAgent = "agent"
	ResumeArgs  = "args"
	ResumeFresh = "fresh"
)

type SessionList struct {
	Sessions []SessionInfo `json:"sessions"`
}

// Event types.
const (
	EventSessionSpawned = "session.spawned"
	EventSessionState   = "session.state"
	EventSessionRemoved = "session.removed"
	// EventSessionAttention: the attention changed without a state change
	// (message filled in, acknowledged).
	EventSessionAttention = "session.attention"
	// EventSessionActivity: activity line, progress, stall flag or output
	// heartbeat changed (coalesced: at most ~2 per second per session).
	EventSessionActivity = "session.activity"
	// EventSessionGit: the session's GitInfo changed (Git).
	EventSessionGit = "session.git"
	// EventSessionRenamed: the session's display name changed
	// (SessionName; empty: back to the profile's name).
	EventSessionRenamed = "session.renamed"
	// EventWorktrees: a project's worktree list changed (ProjectID):
	// created, removed, orphaned or reopened.
	EventWorktrees = "worktree.changed"
	// EventHistory: an ended session was archived, or an archived one
	// deleted (SessionID, ProjectID).
	EventHistory = "history.changed"
	// EventProjects: the project list changed (added, removed, reordered).
	EventProjects = "project.changed"
	// EventSessionsReordered: the sessions of ProjectID were reordered;
	// session.list has the new order.
	EventSessionsReordered = "session.reordered"
	// EventMessages: messages to or from SessionID (in ProjectID) changed:
	// sent or delivered. MsgPending is how many wait for SessionID.
	EventMessages = "message.changed"
	// EventMessageSent: a session (or the user) sent a message (MsgFrom →
	// MsgTo, in ProjectID): UIs show who is talking to whom. MsgHeld: it
	// waits for the user (manual mode).
	EventMessageSent = "message.sent"
	// EventProfiles: the agent list changed (a rescan found an agent that
	// was just installed…): clients reload profile.list.
	EventProfiles = "profile.changed"
	// EventSessionModel: the session's agent reported another model (Model).
	EventSessionModel = "session.model"
	// EventSessionCommands: the shell commands the session's agent handed
	// the user changed (Commands; none: cleared at a new turn or exit).
	EventSessionCommands = "session.commands"
	// EventSessionUsage: the session's agent reported its usage (Usage).
	EventSessionUsage = "session.usage"
	// EventSessionBrowser: the session's own Chrome opened or closed
	// (BrowserURL).
	EventSessionBrowser = "session.browser"
	// EventLaunch: the launches waiting for the user changed (one asked,
	// approved, rejected or expired): clients reload launch.list. Raised:
	// a new one asks (UIs notify on it); then SessionID is the launch's
	// id, Source the bot (an origin), ProfileID and SessionName the agent
	// and its name, ProjectName where.
	EventLaunch = "launch.changed"
	// EventSessionContext: a session's context passed the context guard's
	// threshold (Source "warn", Raised: notify) or panal compacted it
	// (Source "compact"); Usage is its usage then (usage.context_guard).
	EventSessionContext = "session.context"
	// EventReview: a review of ProjectID started or ended (review.list).
	EventReview = "review.changed"
	// EventForgeProject: the open pull requests of ProjectID changed
	// (forge.project): how many, or what one shows (its commit, checks,
	// conflicts, the host's review); PRCount is how many are open.
	EventForgeProject = "forge.project.changed"
	// EventLearnings: the learnings of ProjectID changed (learning.list);
	// Raised: a new one waits for the user.
	EventLearnings = "learning.changed"
	// EventUsagePlans: an agent's plan usage changed (usage.plans).
	EventUsagePlans = "usage.plans.changed"
)

// Event is pushed to events.subscribe streams.
type Event struct {
	Type      string    `json:"type"`
	SessionID string    `json:"sessionId"`
	State     string    `json:"state,omitempty"`
	PrevState string    `json:"prevState,omitempty"`
	Source    string    `json:"source,omitempty"`
	ExitCode  *int      `json:"exitCode,omitempty"`
	At        time.Time `json:"at"`
	// Attention: why the session needs the user. AttentionKind
	// (permission | question | done | error) is empty when it doesn't.
	// Unread stays true until session.ack (or the user types).
	AttentionKind    string     `json:"attentionKind,omitempty"`
	AttentionMessage string     `json:"attentionMessage,omitempty"`
	AttentionAt      *time.Time `json:"attentionAt,omitempty"`
	Unread           bool       `json:"unread,omitempty"`
	// Raised: a new attention was raised by this event; UIs notify on it.
	Raised bool `json:"raised,omitempty"`
	// ProjectName, ProfileID and SessionName (the user-given name, if
	// any) label notifications.
	ProjectName string `json:"projectName,omitempty"`
	ProfileID   string `json:"profileId,omitempty"`
	SessionName string `json:"sessionName,omitempty"`
	// StallRaised (session.activity): the session just became stalled;
	// UIs may show a low-urgency notification (kind "stall"). It is not an
	// attention: it does not count as unread.
	StallRaised bool `json:"stallRaised,omitempty"`
	// Git (session.git) is the new change summary.
	Git *GitInfo `json:"git,omitempty"`
	// ProjectID (worktree.changed, message.changed).
	ProjectID string `json:"projectId,omitempty"`
	// MsgPending (message.changed): messages waiting for SessionID;
	// MsgHold why (see SessionInfo.MsgHold).
	MsgPending int    `json:"msgPending,omitempty"`
	MsgHold    string `json:"msgHold,omitempty"`
	// message.sent: sender and recipient (session ids, or "user"), their
	// names, the start of the text and whether it is held.
	MsgID       int    `json:"msgId,omitempty"`
	MsgFrom     string `json:"msgFrom,omitempty"`
	MsgFromName string `json:"msgFromName,omitempty"`
	MsgTo       string `json:"msgTo,omitempty"`
	MsgToName   string `json:"msgToName,omitempty"`
	MsgExcerpt  string `json:"msgExcerpt,omitempty"`
	MsgHeld     bool   `json:"msgHeld,omitempty"`
	// Model (session.model): the agent's model id.
	Model string `json:"model,omitempty"`
	// Commands (session.commands): the shell commands the agent's last
	// turn handed the user (none: cleared).
	Commands []string `json:"commands,omitempty"`
	// Usage (session.usage): what the agent reported of its usage.
	Usage *Usage `json:"usage,omitempty"`
	// BrowserURL (session.browser): the session's Chrome opened ("" closed).
	BrowserURL string `json:"browserUrl,omitempty"`
	// Stopped (session.state to exited): panal ended it.
	Stopped bool `json:"stopped,omitempty"`
	// PRCount (forge.project.changed): open pull requests of ProjectID.
	PRCount *int `json:"prCount,omitempty"`
	// Live is filled in session.activity and session.state events.
	Live
}

// LaunchRequest is a session an outside bot asked for, waiting for the
// user to approve it (launch.decide) before it starts.
type LaunchRequest struct {
	ID          string    `json:"id"`
	Origin      string    `json:"origin"`
	ProjectID   string    `json:"projectId"`
	ProjectName string    `json:"projectName"`
	ProfileID   string    `json:"profileId"`
	ProfileName string    `json:"profileName"`
	Mode        string    `json:"mode,omitempty"`
	Branch      string    `json:"branch,omitempty"`
	WorktreeID  string    `json:"worktreeId,omitempty"`
	Prompt      string    `json:"prompt,omitempty"`
	At          time.Time `json:"at"`
	Expires     time.Time `json:"expires"`
}

type LaunchList struct {
	Launches []LaunchRequest `json:"launches"`
}

// LaunchDecideParams approves or rejects the launch ID.
type LaunchDecideParams struct {
	ID      string `json:"id"`
	Approve bool   `json:"approve"`
}

// RestartMarker is the content of paths.RestartFile: the sessions that
// were live when the app replaced the daemon ("Restart now").
type RestartMarker struct {
	Resume []string `json:"resume"`
}

// MsgPeer is a session of the project, as panal msg peers shows it.
type MsgPeer struct {
	ID        string `json:"id"`
	Name      string `json:"name"` // display name (the user's, else the profile's)
	ProfileID string `json:"profileId"`
	State     string `json:"state"`
	Activity  string `json:"activity,omitempty"`
	Mode      string `json:"mode,omitempty"`
	Branch    string `json:"branch,omitempty"`
	// SameFolder: it works in the same folder as the asking session.
	SameFolder bool `json:"sameFolder,omitempty"`
}

// MsgPeersParams: the project of SessionID (callers outside a session).
type MsgPeersParams struct {
	SessionID string `json:"sessionId,omitempty"`
}

// MsgPeers lists a project's sessions. Self is the asking session (nil
// when the call does not come from one).
type MsgPeers struct {
	ProjectID   string    `json:"projectId"`
	ProjectName string    `json:"projectName"`
	Self        *MsgPeer  `json:"self,omitempty"`
	Peers       []MsgPeer `json:"peers"`
	// Enabled: messages are on (settings messages.enabled).
	Enabled bool `json:"enabled"`
}

// MsgSendParams sends Body to To: a session id, a display name unique in
// the project, or "all" (every other session of the project). Callers
// outside a session (the app) name the project with ProjectID when To is
// not an id.
type MsgSendParams struct {
	To        string `json:"to"`
	Body      string `json:"body"`
	ProjectID string `json:"projectId,omitempty"`
}

// MsgListParams selects messages: those of SessionID (sent or received),
// else of ProjectID. A session asking sees only its own.
type MsgListParams struct {
	SessionID   string `json:"sessionId,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	PendingOnly bool   `json:"pendingOnly,omitempty"`
}

// MsgList is the result of msg.send, msg.list and msg.take.
type MsgList struct {
	Messages []mailbox.Message `json:"messages"`
}

// MsgTakeParams: only a session may take its messages (they are marked
// delivered). Intro also returns its project's peers (agent hooks at
// session start).
type MsgTakeParams struct {
	Intro bool `json:"intro,omitempty"`
	// Peek: return them without marking them delivered; msg.ack does,
	// once they were handed over (agent hooks).
	Peek bool `json:"peek,omitempty"`
	// Recap (with Intro): the session's conversation was just compacted;
	// MsgTakeResult.Recap says what panal knows of it.
	Recap bool `json:"recap,omitempty"`
}

// MsgAckParams marks the calling session's messages IDs delivered.
type MsgAckParams struct {
	IDs []int `json:"ids"`
}

// MsgTakeResult is what msg.take returns.
type MsgTakeResult struct {
	Messages []mailbox.Message `json:"messages"`
	Peers    *MsgPeers         `json:"peers,omitempty"`
	Enabled  bool              `json:"enabled"`
	// Self is the asking session's id.
	Self string `json:"self"`
	// Instructions (with Intro): the user's standing instructions for the
	// session's project, composed ("" when none). Sent even when messages
	// are off.
	Instructions string `json:"instructions,omitempty"`
	// Auto: the project's messages travel by themselves (they wake an idle
	// recipient); otherwise the user delivers them. Held: messages for the
	// session that wait for the user.
	Auto bool `json:"auto"`
	Held int  `json:"held,omitempty"`
	// MCP: the session has panal's MCP server (peers, msg_send, msg_read,
	// wait…), so the intro points at its tools.
	MCP bool `json:"mcp,omitempty"`
	// Recap (asked with Recap): what panal knows of the session (its task,
	// folder and branch, pull request and review), so a compacted
	// conversation gets the facts back; "" when there is nothing to say.
	Recap string `json:"recap,omitempty"`
}

// InstructionsParams: ProjectID (id or name) also composes what a session
// of that project receives.
type InstructionsParams struct {
	ProjectID string `json:"projectId,omitempty"`
}

// InstructionTopic is one topic file (package instructions).
type InstructionTopic struct {
	Slug        string `json:"slug"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	// Load: "always" (whole text at start) or "on_demand" (the session
	// reads it with panal instructions show).
	Load string `json:"load"`
	// Projects it applies to; empty: all.
	Projects []string `json:"projects,omitempty"`
	Enabled  bool     `json:"enabled"`
	Order    int      `json:"order"`
	Body     string   `json:"body"`
}

// Instructions are the user's standing instruction topics.
type Instructions struct {
	Topics []InstructionTopic `json:"topics"`
	// Errors: topic files that could not be read.
	Errors []string `json:"errors,omitempty"`
	Dir    string   `json:"dir"`
	// ProjectID is the resolved project ("" without one).
	ProjectID string `json:"projectId,omitempty"`
	// Composed is what a session of ProjectID receives at start.
	Composed string `json:"composed"`
	// CodexOwn: codex's config.toml sets developer_instructions, which
	// panal leaves alone (its sessions don't get these then).
	CodexOwn bool `json:"codexOwn,omitempty"`
	// MaxBytes bounds each topic's text, MaxTotal what loads "always".
	MaxBytes int `json:"maxBytes"`
	MaxTotal int `json:"maxTotal"`
}

// InstructionsSaveParams saves Topic: a new one when OldSlug is "", else
// the topic OldSlug (its slug stays). ProjectID: as in InstructionsParams.
type InstructionsSaveParams struct {
	Topic     InstructionTopic `json:"topic"`
	OldSlug   string           `json:"oldSlug,omitempty"`
	ProjectID string           `json:"projectId,omitempty"`
}

// InstructionsSlugParams names a topic (delete, show).
type InstructionsSlugParams struct {
	Slug      string `json:"slug"`
	ProjectID string `json:"projectId,omitempty"`
}

// InstructionsReorderParams puts the topics in Slugs' order.
type InstructionsReorderParams struct {
	Slugs     []string `json:"slugs"`
	ProjectID string   `json:"projectId,omitempty"`
}

// InstructionTopicText is a topic's text, for an agent (instructions.show).
type InstructionTopicText struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

// MsgDeliverParams: the app's "Deliver" button for SessionID.
type MsgDeliverParams struct {
	SessionID string `json:"sessionId"`
}

// MsgReleaseParams: ProjectID is an id or a name.
type MsgReleaseParams struct {
	ProjectID string `json:"projectId"`
}

// WorktreeCopyParams copies Files (relative to the repository root) from
// the main folder into worktree ID; Save also writes them as worktree.copy
// of a new .panal.yaml at the repository root.
type WorktreeCopyParams struct {
	ID    string   `json:"id"`
	Files []string `json:"files"`
	Save  bool     `json:"save,omitempty"`
}

// WorktreeCopyResult is what worktree.copy did.
type WorktreeCopyResult struct {
	Copied  []string `json:"copied"`
	Skipped []string `json:"skipped,omitempty"`
	Missing []string `json:"missing,omitempty"`
	// Created is the .panal.yaml written (Save).
	Created string `json:"created,omitempty"`
}

// BrowserParams names the session whose Chrome it is.
type BrowserParams struct {
	SessionID string `json:"sessionId"`
}

// BrowserInfo is a session's Chrome: browser.prepare reserves it (profile
// and port, nothing runs), browser.open starts it unless it runs.
type BrowserInfo struct {
	SessionID string `json:"sessionId"`
	URL       string `json:"url"`
	Port      int    `json:"port"`
	Profile   string `json:"profile"`
	Exe       string `json:"exe"`
	Headless  bool   `json:"headless"`
	Running   bool   `json:"running"`
}

// BrowserStatus: whether sessions get a browser, and what it needs.
type BrowserStatus struct {
	// Enabled: settings browser.enabled.
	Enabled  bool `json:"enabled"`
	Headless bool `json:"headless"`
	// Exe is the browser found ("" none: install Chrome or set
	// browser.path); NPX the npx that runs the MCP server ("" none:
	// install Node.js; agents can still use panal browser).
	Exe string `json:"exe"`
	NPX string `json:"npx"`
	// MCP is the server package agents get.
	MCP string `json:"mcp"`
}

// HandoffNoteParams: the session whose work is handed over.
type HandoffNoteParams struct {
	SessionID string `json:"sessionId"`
}

// HandoffNote is the summary a new agent gets: what the user asked (Claude
// Code transcripts), where it worked, its git changes and commits, and the
// end of its terminal; secrets removed.
type HandoffNote struct {
	Text string `json:"text"`
	// Shared: other live agents work in the same folder (a new worktree
	// is the safer choice).
	Shared bool `json:"shared,omitempty"`
}

// Handoff "where" values.
const (
	HandoffSame     = "same"     // the session's folder or worktree
	HandoffWorktree = "worktree" // a new worktree from its current commit
)

// HandoffParams starts ProfileID with Note where SessionID worked (Where),
// or hands Note to the live session TargetID of the same project (ProfileID
// and Where are then ignored), and closes SessionID unless Keep.
type HandoffParams struct {
	SessionID string `json:"sessionId"`
	TargetID  string `json:"targetId,omitempty"`
	ProfileID string `json:"profileId"`
	Where     string `json:"where,omitempty"`
	Note      string `json:"note"`
	Keep      bool   `json:"keep,omitempty"`
	Cols      uint16 `json:"cols,omitempty"`
	Rows      uint16 `json:"rows,omitempty"`
}

// ReviewStartParams: review the open pull request of a session's (or a
// worktree's) branch, in a new worktree at its head, with ProfileID (""
// = the agent of the session that worked on it).
type ReviewStartParams struct {
	ForgeRef
	ProfileID string `json:"profileId,omitempty"`
	// Model: the reviewer's model ("": the agent's default).
	Model string `json:"model,omitempty"`
}

// ReviewFixParams: pull request Number of ProjectID; ProfileID ("": the
// project's fix agent, else the one that worked on it).
type ReviewFixParams struct {
	ProjectID string `json:"projectId"`
	Number    int    `json:"number"`
	ProfileID string `json:"profileId,omitempty"`
}

// Review verdicts (ReviewSubmitParams.Verdict).
const (
	VerdictApprove = "approve"
	VerdictChanges = "changes"
)

// ReviewSubmitParams is the reviewer's verdict on the pull request it was
// started for: Summary goes in the comment on the pull request, Findings
// (the changes asked for) to the session that worked on it too, and
// Learnings are lessons worth telling every session of the project.
type ReviewSubmitParams struct {
	Verdict   string   `json:"verdict"`
	Summary   string   `json:"summary"`
	Findings  []string `json:"findings,omitempty"`
	Learnings []string `json:"learnings,omitempty"`
}

// ReviewListParams: the reviews of a project ("" for all), newest first.
type ReviewListParams struct {
	ProjectID string `json:"projectId,omitempty"`
}

// Review states.
const (
	ReviewRunning  = "running"
	ReviewApproved = "approved"
	ReviewChanges  = "changes"
	ReviewFailed   = "failed"
)

// Review is one review of a pull request: the reviewer session's verdict
// on HeadSHA. Round counts the reviews of the same pull request.
type Review struct {
	ID         string `json:"id"`
	ProjectID  string `json:"projectId"`
	Number     int    `json:"number"`
	Title      string `json:"title,omitempty"`
	URL        string `json:"url,omitempty"`
	Branch     string `json:"branch"`
	Base       string `json:"base,omitempty"`
	HeadSHA    string `json:"headSha"`
	Round      int    `json:"round"`
	Author     string `json:"author,omitempty"`     // the session that worked on it
	WorktreeID string `json:"worktreeId,omitempty"` // its worktree
	Reviewer   string `json:"reviewer,omitempty"`   // the reviewer session
	ProfileID  string `json:"profileId,omitempty"`  // the reviewer's agent
	Model      string `json:"model,omitempty"`      // and its model ("": the agent's default)
	ReviewerWT string `json:"reviewerWorktree,omitempty"`
	// Fixer: the session panal started to make the changes asked for
	// (review.fix), when no session worked on the pull request.
	Fixer string `json:"fixer,omitempty"`
	// Serves: when Author is a fixer of an earlier round, the session that
	// worked on the pull request before it (carried round to round).
	Serves    string   `json:"serves,omitempty"`
	State     string   `json:"state"` // Review*
	Summary   string   `json:"summary,omitempty"`
	Findings  []string `json:"findings,omitempty"`
	Learnings []string `json:"learnings,omitempty"`
	// Error: why a failed review failed; Warning: a step after the verdict
	// that did not work (the comment, the message).
	Error     string    `json:"error,omitempty"`
	Warning   string    `json:"warning,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	DoneAt    time.Time `json:"doneAt,omitzero"`
}

// Learning states.
const (
	LearningPending  = "pending"
	LearningAccepted = "accepted"
	LearningRejected = "rejected"
)

// Learning is a lesson a reviewer proposed for every agent of a project.
type Learning struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Text      string `json:"text"`
	// Proposed is the reviewer's wording when the user kept another one.
	Proposed string `json:"proposed,omitempty"`
	State    string `json:"state"`            // Learning*
	Number   int    `json:"number,omitempty"` // the pull request it came from
	ReviewID string `json:"reviewId,omitempty"`
	// Role and RoleRun: proposed by a role (docs/roles.md) instead of the
	// reviewer; Topic: what it is about (git, code).
	Role      string    `json:"role,omitempty"`
	RoleRun   string    `json:"roleRun,omitempty"`
	Topic     string    `json:"topic,omitempty"`
	At        time.Time `json:"at"`
	DecidedAt time.Time `json:"decidedAt,omitzero"`
	// Dropped: accepted, but left out of the project's topic, which was
	// full (the newest are kept).
	Dropped bool `json:"dropped,omitempty"`
}

// UsagePlansParams asks for the newest plan usage of each agent; Refresh
// reads what the agents wrote on disk again first (codex's rollout files),
// without asking any model.
type UsagePlansParams struct {
	Refresh bool `json:"refresh,omitempty"`
}

// UsagePlansResult: one Usage per agent (plan windows only, the ones that
// did not start over yet), by agent name.
type UsagePlansResult struct {
	Plans []Usage `json:"plans"`
}

// LearningListParams: a project's learnings ("" for all), newest first;
// State filters ("" for all).
type LearningListParams struct {
	ProjectID string `json:"projectId,omitempty"`
	State     string `json:"state,omitempty"`
}

// LearningDecideParams accepts (with Text, an edited wording, when set),
// rejects or, with Remove, forgets learning ID.
type LearningDecideParams struct {
	ID     string `json:"id"`
	Accept bool   `json:"accept,omitempty"`
	Text   string `json:"text,omitempty"`
	Remove bool   `json:"remove,omitempty"`
}

// ForgeProjectParams asks for a project's pull requests; Refresh skips
// the cached answer.
// ForgeNeedsParams asks for forge.needs; Refresh asks the hosts again
// instead of the cache.
type ForgeNeedsParams struct {
	Refresh bool `json:"refresh,omitempty"`
}

// ForgeNeeds is forge.needs's result: the open pull requests of every
// project that are panal's, the merged ones of its sessions' branches
// among the latest (a session's "merged" stage), and each project's open
// count (the sidebar's, all pull requests). Projects without a code host
// panal can ask are left out.
type ForgeNeeds struct {
	Open   []ForgeProjectItem `json:"open"`
	Merged []ForgeProjectItem `json:"merged"`
	Counts map[string]int     `json:"counts"`
	// Fixes: each project's reviewer fix setting (ProjectReviewer.Fix), for
	// the Fix button.
	Fixes map[string]string `json:"fixes"`
}

type ForgeRequireReviewParams struct {
	ProjectID string `json:"projectId"`
}

// ForgeRequireReview: the branch whose protection now requires
// panal/review; Added is false when it already did.
type ForgeRequireReview struct {
	Branch string `json:"branch"`
	Added  bool   `json:"added"`
}

type ForgeProjectParams struct {
	ProjectID string `json:"projectId"`
	Refresh   bool   `json:"refresh,omitempty"`
}

// ForgeProject is forge.project's result: the open pull requests of the
// project's repository, whoever opened them, the latest merged or closed
// ones, and its reviewer. A project folder that is not a repository
// shows those of the repositories in its direct subfolders (Repos).
type ForgeProject struct {
	ProjectID string `json:"projectId"`
	// Unavailable, Message, UnavailableData: as in ForgeStatus (no remote,
	// no gh / glab, not logged in…); the lists are empty then.
	Unavailable     string             `json:"unavailable,omitempty"`
	Message         string             `json:"message,omitempty"`
	UnavailableData any                `json:"unavailableData,omitempty"`
	Kind            string             `json:"kind,omitempty"`
	Tool            string             `json:"tool,omitempty"`
	Open            []ForgeProjectItem `json:"open"`
	Recent          []ForgeProjectItem `json:"recent"`
	Reviewer        ProjectReviewer    `json:"reviewer"`
	// Repos: the subfolder repositories, when the project's folder is not
	// one (empty otherwise); one that did not answer says why there.
	Repos []ForgeProjectRepo `json:"repos,omitempty"`
	// At: when the host was asked (the answer may be cached).
	At time.Time `json:"at"`
}

// ForgeProjectRepo is a repository in a subfolder of the project and,
// when its pull requests could not be listed, why (Unavailable: an
// apierr code, if any; Message).
type ForgeProjectRepo struct {
	Name        string `json:"name"`
	Kind        string `json:"kind,omitempty"`
	Tool        string `json:"tool,omitempty"`
	Unavailable string `json:"unavailable,omitempty"`
	Message     string `json:"message,omitempty"`
}

// ForgeProjectItem is one pull request of a project, with the panal
// session whose branch it is (if any) and the reviewer's latest review.
type ForgeProjectItem struct {
	PR forge.PR `json:"pr"`
	// ProjectID: whose project it is (forge.needs; forge.project leaves it out).
	ProjectID string `json:"projectId,omitempty"`
	// Repo: the subfolder whose repository it is (ForgeProject.Repos);
	// empty for the project's folder.
	Repo        string `json:"repo,omitempty"`
	SessionID   string `json:"sessionId,omitempty"`
	SessionName string `json:"sessionName,omitempty"`
	WorktreeID  string `json:"worktreeId,omitempty"`
	// SessionLive: SessionID runs (it gets the reviewer's changes).
	SessionLive bool `json:"sessionLive,omitempty"`
	// Fixing: Review.Fixer runs (it makes the changes asked for).
	Fixing bool    `json:"fixing,omitempty"`
	Review *Review `json:"review,omitempty"`
	// ReviewDue: the project reviews automatically and this pull request
	// waits for that review (none at its head yet, its session live,
	// rounds left): not ready to merge (forge.needs).
	ReviewDue bool `json:"reviewDue,omitempty"`
	// Roles: the project's roles that ran on it (docs/roles.md), each's
	// latest run.
	Roles []ItemRole `json:"roles,omitempty"`
}

// ProjectReviewer is a project's reviewer as it applies (its own
// settings, the general ones for the rest), what it is doing, and the
// learnings waiting for the user.
type ProjectReviewer struct {
	Auto      bool   `json:"auto"`
	Agent     string `json:"agent"`
	Model     string `json:"model,omitempty"`
	Rounds    int    `json:"rounds"`
	Merge     bool   `json:"merge"`
	Learnings string `json:"learnings"`
	Fix       string `json:"fix"`
	FixAgent  string `json:"fixAgent"`
	Block     bool   `json:"block"`
	// Own: the project sets some of them itself.
	Own bool `json:"own,omitempty"`
	// Running: reviews in progress.
	Running          []Review `json:"running"`
	PendingLearnings int      `json:"pendingLearnings"`
}

// ConfigFormat is the version of ConfigBundle (panal-config.json).
const ConfigFormat = 1

// ConfigBundle is panal's configuration as carried to another computer
// (config.export, panal config export): settings without what belongs to
// the machine, the user's profile entries, the standing instructions
// (not the learnings topics, made from Learnings), the projects (found on
// the other computer by remote) and the reviewers' learnings. Paths under
// the home directory are written as "~/…".
type ConfigBundle struct {
	Version      int       `json:"version"`
	ExportedAt   time.Time `json:"exportedAt"`
	PanalVersion string    `json:"panalVersion,omitempty"`
	// Settings is settings.Settings as JSON: an import applies only the
	// keys it has, so settings the file lacks (or newer than it) keep
	// this computer's values.
	Settings     json.RawMessage    `json:"settings,omitempty"`
	Profiles     []profile.Entry    `json:"profiles"`
	Instructions []InstructionTopic `json:"instructions"`
	Projects     []ConfigProject    `json:"projects"`
	Learnings    []Learning         `json:"learnings"`
}

// ConfigProject is a project in a ConfigBundle.
type ConfigProject struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Color    string         `json:"color,omitempty"`
	Icon     string         `json:"icon,omitempty"`
	Messages string         `json:"messages,omitempty"`
	Review   project.Review `json:"review,omitzero"`
	// Remote is the origin remote as host/path (github.com/owner/repo).
	Remote string `json:"remote,omitempty"`
	// Path is the folder: "~/…" under the home directory, else absolute.
	Path string `json:"path,omitempty"`
}

// Config import modes.
const (
	ConfigMerge   = "merge"
	ConfigReplace = "replace"
)

// ConfigImportParams applies Bundle: Mode merge (default) or replace;
// DryRun only reports what would change. Paths picks the folder of a
// bundle project (by its id in the bundle) on this computer.
type ConfigImportParams struct {
	Bundle ConfigBundle      `json:"bundle"`
	Mode   string            `json:"mode,omitempty"`
	DryRun bool              `json:"dryRun,omitempty"`
	Paths  map[string]string `json:"paths,omitempty"`
}

// ConfigChanges is what an import adds, changes and removes in one part.
type ConfigChanges struct {
	Added   []string `json:"added"`
	Changed []string `json:"changed"`
	Removed []string `json:"removed"`
}

// Status of a bundle project on this computer.
const (
	ConfigProjectMatched = "matched" // already in panal
	ConfigProjectAdded   = "added"   // its folder was found and added
	ConfigProjectMissing = "missing" // not found: its settings are not applied
)

// ConfigProjectResult is where a bundle project landed.
type ConfigProjectResult struct {
	ID     string `json:"id"` // in the bundle
	Name   string `json:"name"`
	Remote string `json:"remote,omitempty"`
	Status string `json:"status"`
	// How it was found: path (picked), remote, home (same folder under ~).
	By      string `json:"by,omitempty"`
	LocalID string `json:"localId,omitempty"`
	Path    string `json:"path,omitempty"` // on this computer
	// Changed: the import changes its settings.
	Changed bool `json:"changed,omitempty"`
}

// ConfigImportResult is what config.import did (or would do, DryRun).
type ConfigImportResult struct {
	Mode         string                `json:"mode"`
	DryRun       bool                  `json:"dryRun,omitempty"`
	Settings     []string              `json:"settings"` // changed keys (notify.sound…)
	Profiles     ConfigChanges         `json:"profiles"`
	Instructions ConfigChanges         `json:"instructions"`
	Learnings    ConfigChanges         `json:"learnings"`
	Projects     []ConfigProjectResult `json:"projects"`
	// SkippedLearnings: learnings of projects not found.
	SkippedLearnings int `json:"skippedLearnings,omitempty"`
	// Backup is the folder the previous files were copied to.
	Backup string `json:"backup,omitempty"`
}

// ItemRole is a role's latest run on a pull request.
type ItemRole struct {
	Name  string `json:"name"`
	State string `json:"state"` // RoleRun*
	// SessionID: the session doing it (its own, or the pull request's
	// session the task was sent to); Own: panal started it for the role.
	SessionID string `json:"sessionId,omitempty"`
	Own       bool   `json:"own,omitempty"`
	// Serves: the session whose pull request it is (Own ones hang under it).
	Serves  string `json:"serves,omitempty"`
	Summary string `json:"summary,omitempty"`
	// GaveUp: its attempts are used up and its moment is still there
	// (role.retry starts it again).
	GaveUp   bool `json:"gaveUp,omitempty"`
	Attempts int  `json:"attempts"`
	Used     int  `json:"used"`
}

// Role run states.
const (
	RoleRunRunning = "running" // the task was given (a session of its own, or a message)
	RoleRunDone    = "done"    // panal role done
	RoleRunFailed  = "failed"  // it could not be started, or ended without reporting (Error says why)
	RoleRunSkipped = "skipped" // there already when the roles were trusted: not run
)

// RoleRun is one time a role was given its task on a pull request.
type RoleRun struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	Role      string `json:"role"`
	On        string `json:"on"`
	Number    int    `json:"number"`
	Title     string `json:"title,omitempty"`
	URL       string `json:"url,omitempty"`
	// Key: the moment it ran for (the head commit, or "open", "merged").
	Key     string `json:"key"`
	HeadSHA string `json:"headSha,omitempty"`
	State   string `json:"state"`
	// SessionID: who does it; Own: a session panal started for it (else
	// the task went to the pull request's live session as a message).
	SessionID string `json:"sessionId,omitempty"`
	Own       bool   `json:"own,omitempty"`
	Serves    string `json:"serves,omitempty"`
	ProfileID string `json:"profileId,omitempty"`
	Summary   string `json:"summary,omitempty"`
	// Learnings it proposed, and what they are about (git, code).
	Learnings []string  `json:"learnings,omitempty"`
	Topic     string    `json:"topic,omitempty"`
	Error     string    `json:"error,omitempty"`
	At        time.Time `json:"at"`
	DoneAt    time.Time `json:"doneAt,omitzero"`
	// Cleared: role.retry let it run again; it counts no more.
	Cleared bool `json:"cleared,omitempty"`
}

// RoleInfo is a role from .panal.yaml.
type RoleInfo struct {
	Name     string `json:"name"`
	On       string `json:"on"`
	Task     string `json:"task"`
	Agent    string `json:"agent,omitempty"`
	Attempts int    `json:"attempts"`
}

// RoleListParams: a project's roles.
type RoleListParams struct {
	ProjectID string `json:"projectId"`
}

// ProjectRoles is role.list's answer.
type ProjectRoles struct {
	ProjectID string `json:"projectId"`
	// Path: the .panal.yaml read ("" for none).
	Path   string     `json:"path,omitempty"`
	Roles  []RoleInfo `json:"roles"`
	Errors []string   `json:"errors,omitempty"` // roles left out, and why
	// Trusted: these roles are trusted (they run); false while there are
	// roles nobody trusted yet, or changed since.
	Trusted bool      `json:"trusted"`
	Runs    []RoleRun `json:"runs"` // newest first
}

// RoleTrustParams trusts the project's roles as they are now.
type RoleTrustParams struct {
	ProjectID string `json:"projectId"`
}

// RoleRetryParams lets a role run again on a pull request where it gave up.
type RoleRetryParams struct {
	ProjectID string `json:"projectId"`
	Number    int    `json:"number"`
	Role      string `json:"role"`
}

// RoleDoneParams is a role's last step (the caller is its session, or the
// pull request's session it was sent to).
type RoleDoneParams struct {
	Summary   string   `json:"summary"`
	Learnings []string `json:"learnings,omitempty"`
	Topic     string   `json:"topic,omitempty"` // git | code
}

// Learning topics (RoleDoneParams.Topic, Learning.Topic).
const (
	TopicGit  = "git"
	TopicCode = "code"
)
