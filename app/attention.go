package main

import (
	"cmp"
	"context"
	"log"
	"sync"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/elionaz/panal/internal/desktopnotify"
	"github.com/elionaz/panal/internal/i18n"
	"github.com/elionaz/panal/internal/macnotify"
	"github.com/elionaz/panal/internal/protocol"
	"github.com/elionaz/panal/internal/settings"
)

// evFocusSession asks the frontend to select a session (notification
// clicked).
const evFocusSession = "app:focus-session"

// note is a notification to show.
type note struct {
	SessionID, Kind, Title, Body string
	Sound                        bool
	// Osascript: notify.fallback allows osascript when native
	// notifications cannot be used.
	Osascript bool
}

// desktop is the OS integration: notifications, Dock badge and bounce.
type desktop interface {
	Notify(n note) error
	Withdraw(sessionID string) // remove a session's delivered notification
	SetBadge(n int)
	RequestAttention() // bounce the Dock icon once
	IsActive() bool    // the app is frontmost
	Activate()
	// Refresh re-reads macOS's notification permission (it may have changed
	// in System Settings since launch): what macOS said, and why
	// notifications can't be shown natively ("" when they can).
	Refresh() (macnotify.Status, string)
	// Post shows n now and reports any failure (Notify drops them): for
	// the test notification.
	Post(n note) error
}

// nopDesktop is used until startup wires the real one (and in tests).
type nopDesktop struct{}

func (nopDesktop) Notify(note) error                   { return nil }
func (nopDesktop) Withdraw(string)                     {}
func (nopDesktop) SetBadge(int)                        {}
func (nopDesktop) RequestAttention()                   {}
func (nopDesktop) IsActive() bool                      { return false }
func (nopDesktop) Activate()                           {}
func (nopDesktop) Refresh() (macnotify.Status, string) { return macnotify.StatusUnknown, "" }
func (nopDesktop) Post(note) error                     { return nil }

// attention tracks which sessions need the user, to drive notifications
// and the Dock badge.
type attention struct {
	mu      sync.Mutex
	unread  map[string]bool
	visible map[string]bool // sessions shown in the window (SetVisibleSessions)
	badge   int
}

// sync replaces the unread set from a session list (after a resync).
func (a *App) syncAttention(list []protocol.SessionInfo) {
	a.att.mu.Lock()
	a.att.unread = make(map[string]bool, len(list))
	for _, s := range list {
		if s.Unread {
			a.att.unread[s.ID] = true
		}
	}
	a.att.mu.Unlock()
	a.updateBadge()
}

// onDaemonEvent updates the unread set and notifies on raised attention.
func (a *App) onDaemonEvent(e protocol.Event) {
	switch e.Type {
	case protocol.EventSessionState, protocol.EventSessionAttention:
		a.att.mu.Lock()
		was := a.att.unread[e.SessionID]
		if e.Unread {
			a.att.unread[e.SessionID] = true
		} else {
			delete(a.att.unread, e.SessionID)
		}
		a.att.mu.Unlock()
		if was && !e.Unread {
			a.desk.Withdraw(e.SessionID)
		}
	case protocol.EventSessionActivity:
		// A stall is a quiet heads-up, not an attention: no badge, no
		// unread, no sound (WantsSound is false for "stall").
		if e.StallRaised {
			e.AttentionKind = "stall"
			e.AttentionMessage = "" // rendered by notify, in the UI language
			a.notify(e)
		}
		return
	case protocol.EventLaunch:
		if e.Raised {
			a.notifyLaunch(e)
		}
		return
	case protocol.EventReview:
		if e.Raised {
			a.notifyReview(e)
		}
		return
	case protocol.EventSessionContext:
		// The context guard's warning (the daemon wrote the text): a
		// heads-up like a stall, no badge.
		if e.Raised {
			a.notify(e)
		}
		return
	case protocol.EventSessionRemoved:
		a.att.mu.Lock()
		delete(a.att.unread, e.SessionID)
		a.att.mu.Unlock()
		a.desk.Withdraw(e.SessionID)
	default:
		return
	}
	a.updateBadge()
	if e.Raised && e.Unread {
		a.notify(e)
	}
}

func (a *App) updateBadge() {
	a.att.mu.Lock()
	n := len(a.att.unread)
	changed := n != a.att.badge
	a.att.badge = n
	a.att.mu.Unlock()
	if changed {
		a.desk.SetBadge(n)
	}
}

// notify shows a notification unless the user is already looking at that
// session (the frontend acks it then).
func (a *App) notify(e protocol.Event) {
	st, err := settings.Load(a.paths.Settings())
	if err != nil {
		log.Printf("panal: settings: %v", err)
	}
	active := a.desk.IsActive()
	a.att.mu.Lock()
	visible := a.att.visible[e.SessionID]
	a.att.mu.Unlock()
	if active && visible {
		return
	}
	if !st.Notify.ShouldNotify(e.AttentionKind) {
		return
	}
	// settings.yaml is re-read per notification: a ui.language change
	// applies right away. Agent-provided messages stay verbatim.
	lang := st.UI.Lang()
	if e.AttentionKind == "stall" && e.AttentionMessage == "" {
		e.AttentionMessage = desktopnotify.StallEventBody(lang, e)
	}
	n := note{
		SessionID: e.SessionID,
		Kind:      e.AttentionKind,
		Title:     desktopnotify.Title(e.ProjectName, cmp.Or(e.SessionName, e.ProfileID)),
		Body:      desktopnotify.Body(lang, e.AttentionKind, e.AttentionMessage),
		Sound:     st.Notify.WantsSound(e.AttentionKind),
		Osascript: st.Notify.UsesOsascript(),
	}
	go func() {
		if err := a.desk.Notify(n); err != nil {
			log.Printf("panal: notify: %v", err)
		}
	}()
	if e.AttentionKind == "permission" && !active {
		a.desk.RequestAttention()
	}
}

// notifyLaunch tells the user an outside bot asks to start a session
// (the window shows the approval; the notification brings it up), or
// that it started one its project approves without asking.
func (a *App) notifyLaunch(e protocol.Event) {
	auto := e.AttentionKind == "auto"
	st, err := settings.Load(a.paths.Settings())
	if err != nil {
		log.Printf("panal: settings: %v", err)
	}
	active := a.desk.IsActive()
	if active || !st.Notify.ShouldNotify("launch") {
		return
	}
	n := note{
		Kind:      "launch",
		Title:     "panal",
		Body:      i18n.T(st.UI.Lang(), launchKey(auto), protocol.OriginName(e.Source), cmp.Or(e.SessionName, e.ProfileID), e.ProjectName),
		Sound:     st.Notify.WantsSound("launch"),
		Osascript: st.Notify.UsesOsascript(),
	}
	go func() {
		if err := a.desk.Notify(n); err != nil {
			log.Printf("panal: notify: %v", err)
		}
	}()
	if !auto { // a heads-up, nothing waits for the user
		a.desk.RequestAttention()
	}
}

// focusSession is called when a notification is clicked.
func (a *App) focusSession(id string) {
	a.desk.Activate()
	if a.wailsCtx != nil {
		runtime.WindowUnminimise(a.wailsCtx)
		runtime.WindowShow(a.wailsCtx)
	}
	a.emit(evFocusSession, id)
}

// WindowFocus tells the backend whether the window has the focus (Linux,
// where the desktop can't be asked: no notification for what is in view).
func (a *App) WindowFocus(focused bool) { setWindowFocused(focused) }

// SetVisibleSessions tells the backend which sessions the window shows
// (every pane of a split layout), so it does not notify about what the
// user is looking at.
func (a *App) SetVisibleSessions(ids []string) {
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != "" {
			set[id] = true
		}
	}
	a.att.mu.Lock()
	a.att.visible = set
	a.att.mu.Unlock()
}

// Ack marks a session's attention as seen (selected / focused).
func (a *App) Ack(id string) error {
	return a.call(func(ctx context.Context) error {
		_, err := a.client.Ack(ctx, id)
		return err
	})
}

// notifyReview: a review ended, used up its rounds, or merged (the daemon
// wrote the text); only while the window is not in front.
func (a *App) notifyReview(e protocol.Event) {
	st, err := settings.Load(a.paths.Settings())
	if err != nil {
		log.Printf("panal: settings: %v", err)
	}
	if a.desk.IsActive() || !st.Notify.ShouldNotify("review") || e.AttentionMessage == "" {
		return
	}
	n := note{Kind: "review", Title: cmp.Or(e.ProjectName, "panal"), Body: e.AttentionMessage, Osascript: st.Notify.UsesOsascript()}
	go func() {
		if err := a.desk.Notify(n); err != nil {
			log.Printf("panal: notify: %v", err)
		}
	}()
}

func launchKey(auto bool) string {
	if auto {
		return i18n.NotifyLaunchAuto
	}
	return i18n.NotifyLaunch
}
