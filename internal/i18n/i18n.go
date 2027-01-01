// Package i18n resolves the UI language (settings ui.language) and holds
// the few user-facing strings the Go side renders itself: notification
// fallbacks, the app menu, hook activity lines. English is the canonical
// language; CLI output and RPC errors are always English.
package i18n

import (
	"fmt"
	"os"
	"strings"
)

// Lang is a supported UI language.
type Lang string

const (
	EN Lang = "en"
	ES Lang = "es"
)

// Settings values for ui.language.
const (
	Auto = "auto"
)

// NormalizeSetting maps a ui.language value to auto | en | es.
func NormalizeSetting(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case string(EN):
		return string(EN)
	case string(ES):
		return string(ES)
	}
	return Auto
}

// Match returns the first supported language in a preference list of
// BCP 47 / POSIX tags ("es-ES", "en_US.UTF-8", "fr").
func Match(tags []string) (Lang, bool) {
	for _, t := range tags {
		t = strings.ToLower(strings.TrimSpace(t))
		t, _, _ = strings.Cut(t, ".") // en_US.UTF-8
		prim := t
		if i := strings.IndexAny(t, "-_"); i >= 0 {
			prim = t[:i]
		}
		switch prim {
		case string(EN):
			return EN, true
		case string(ES):
			return ES, true
		}
	}
	return "", false
}

// Detector finds the system language: the macOS preferred languages first,
// then the POSIX locale variables. Its fields are injectable for tests.
type Detector struct {
	Getenv         func(string) string
	AppleLanguages func() []string
}

// System is the real environment.
var System = Detector{Getenv: os.Getenv, AppleLanguages: appleLanguages}

// Detect returns the first supported preferred language, else English.
func (d Detector) Detect() Lang {
	if d.AppleLanguages != nil {
		if l, ok := Match(d.AppleLanguages()); ok {
			return l
		}
	}
	if d.Getenv != nil {
		for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
			v := d.Getenv(k)
			if v == "" || v == "C" || v == "POSIX" {
				continue
			}
			if l, ok := Match(strings.Split(v, ":")); ok {
				return l
			}
			break // the first set variable wins, as in setlocale
		}
	}
	return EN
}

// Resolve turns a ui.language setting into a language.
func (d Detector) Resolve(setting string) Lang {
	switch NormalizeSetting(setting) {
	case string(EN):
		return EN
	case string(ES):
		return ES
	}
	return d.Detect()
}

// Resolve is System.Resolve.
func Resolve(setting string) Lang { return System.Resolve(setting) }

// Message keys.
const (
	NotifyPermission = "notify.permission"
	NotifyQuestion   = "notify.question"
	NotifyDone       = "notify.done"
	NotifyError      = "notify.error"
	NotifyStall      = "notify.stall"
	NotifyStallAgo   = "notify.stallAgo" // %s: duration
	// NotifyContextWarn: a session's context passed the context guard's
	// threshold (%d: percent).
	NotifyContextWarn = "notify.contextWarn"
	NotifyLaunch      = "notify.launch"     // %s: who asks (Grok Bot), %s: agent, %s: project
	NotifyLaunchAuto  = "notify.launchAuto" // %s: the bot, %s: agent, %s: project
	NotifyAttention   = "notify.attention"

	// A review's comment on the pull request and its message to the
	// session that worked on it (internal/daemon/review.go).
	ReviewApproved      = "review.approved" // %d: round
	ReviewChanges       = "review.changes"  // %d: round
	ReviewFindings      = "review.findings"
	ReviewFooter        = "review.footer"     // %s: commit, %s: agent
	ReviewTellAuthor    = "review.tellAuthor" // %d: number, %d: round, %s: url
	ReviewTellAuthorEnd = "review.tellAuthorEnd"
	// Notifications about reviews (%d: the pull request's number).
	ReviewNotifyApproved    = "review.notifyApproved"    // %d, %d: round
	ReviewNotifyChanges     = "review.notifyChanges"     // %d, %d: round
	ReviewNotifyFailed      = "review.notifyFailed"      // %d, %d: round
	ReviewNotifyLimit       = "review.notifyLimit"       // %d, %d: rounds
	ReviewNotifyStartFailed = "review.notifyStartFailed" // %d, %s: why
	ReviewNotifyFixing      = "review.notifyFixing"      // %d
	ReviewStatusPending     = "review.statusPending"     // %d: round
	ReviewStatusApproved    = "review.statusApproved"    // %d: round
	ReviewStatusChanges     = "review.statusChanges"     // %d: round, %d: changes
	ReviewStatusFailed      = "review.statusFailed"      // %d: round
	ReviewNotifyFixFailed   = "review.notifyFixFailed"   // %d, %s: why
	ReviewNotifyChecks      = "review.notifyChecks"      // %d
	ReviewNotifyBlocked     = "review.notifyBlocked"     // %d
	ReviewNotifyMerged      = "review.notifyMerged"      // %d
	ReviewNotifyQueued      = "review.notifyQueued"      // %d
	ReviewNotifyMergeFailed = "review.notifyMergeFailed" // %d, %s: why
	// Learnings (internal/daemon/learnings.go).
	LearningNotifyPending    = "learning.notifyPending" // %d: how many
	LearningNotifyAuto       = "learning.notifyAuto"    // %d: how many
	LearningTopicTitle       = "learning.topicTitle"    // %s: project
	LearningTopicDescription = "learning.topicDescription"
	LearningTopicIntro       = "learning.topicIntro"
	// Roles (internal/daemon/roles.go).
	RoleLearningNotifyPending = "role.learningNotifyPending" // %s: role, %d: how many
	RoleLearningNotifyAuto    = "role.learningNotifyAuto"    // %d: how many, %s: role
	RoleNotifyGaveUp          = "role.notifyGaveUp"          // %s: role, %d: number, %d: attempts
	RoleNotifyStartFailed     = "role.notifyStartFailed"     // %s: role, %d: number, %s: why
	RoleNotifyStarted         = "role.notifyStarted"         // %s: role, %d: number

	MenuPreferences  = "menu.preferences"
	MenuCheckUpdates = "menu.checkUpdates"
	// Shown by "Check for Updates…" when the in-app updater is off.
	UpdatesUnavailable = "updates.unavailable"
	DialogAddProject   = "dialog.addProject"
	DialogCloneInto    = "dialog.cloneInto"
	DialogExportConfig = "dialog.exportConfig"
	DialogImportConfig = "dialog.importConfig"
	DialogProjectDir   = "dialog.projectDir" // %s: project
	AboutMessage       = "about.message"

	PermissionFor = "permission.for" // %s: tool

	// Lines the daemon writes into a restored session's terminal.
	TermRestored  = "term.restored"  // %s: time
	TermSuspended = "term.suspended" // %s: time

	// Typed into an agent's terminal by the app's "Deliver" button
	// (messages from other sessions are waiting).
	MsgNudgeRead = "msg.nudge.read" // agents that read them with panal msg read
	MsgNudgeHook = "msg.nudge.hook" // agents whose hooks hand them over (Claude)
)

var messages = map[string]map[Lang]string{
	NotifyPermission:  {EN: "Needs your approval", ES: "Necesita tu aprobación"},
	NotifyQuestion:    {EN: "Waiting for your answer", ES: "Está esperando tu respuesta"},
	NotifyDone:        {EN: "Finished", ES: "Terminó"},
	NotifyError:       {EN: "Finished with an error", ES: "Terminó con un error"},
	NotifyStall:       {EN: "Stalled? No activity", ES: "¿Trabado? Sin actividad"},
	NotifyStallAgo:    {EN: "for %s", ES: "hace %s"},
	NotifyContextWarn: {EN: "Context at %d%%: compact it (/compact) or go on in a new session", ES: "Contexto al %d%%: compáctalo (/compact) o sigue en una sesión nueva"},
	NotifyLaunch:      {EN: "%s asks to start %s in %s: open panal to approve it", ES: "%s pide abrir %s en %s: abre panal para aprobarlo"},
	NotifyLaunchAuto:  {EN: "%s started %s in %s (approved by the project's setting)", ES: "%s abrió %s en %s (aprobado por el ajuste del proyecto)"},
	NotifyAttention:   {EN: "Needs your attention", ES: "Necesita tu atención"},

	ReviewApproved: {EN: "✅ panal review (round %d): approved", ES: "✅ Revisión de panal (ronda %d): aprobado"},
	ReviewChanges:  {EN: "✋ panal review (round %d): changes requested", ES: "✋ Revisión de panal (ronda %d): se piden cambios"},
	ReviewFindings: {EN: "To change", ES: "Por cambiar"},
	ReviewFooter:   {EN: "Reviewed at %s by %s, an agent session panal started.", ES: "Revisado en %s por %s, una sesión de agente que abrió panal."},
	ReviewTellAuthor: {EN: "The review of pull request #%d (round %d, %s) asks for these changes:",
		ES: "La revisión del pull request #%d (ronda %d, %s) pide estos cambios:"},
	ReviewTellAuthorEnd: {EN: "Make them, commit and push to the same branch.",
		ES: "Hazlos, haz commit y push a la misma rama."},
	ReviewNotifyApproved: {EN: "The reviewer approved pull request #%d (round %d)", ES: "El revisor aprobó el pull request #%d (ronda %d)"},
	ReviewNotifyChanges:  {EN: "The reviewer asked for changes in pull request #%d (round %d)", ES: "El revisor pidió cambios en el pull request #%d (ronda %d)"},
	ReviewNotifyFailed:   {EN: "The review of pull request #%d (round %d) ended without a verdict", ES: "La revisión del pull request #%d (ronda %d) terminó sin veredicto"},
	ReviewNotifyLimit: {EN: "Pull request #%d has new commits, but its %d automatic reviews are used up: review it yourself",
		ES: "El pull request #%d tiene commits nuevos, pero ya usó sus %d revisiones automáticas: revísalo tú"},
	ReviewNotifyStartFailed: {EN: "Could not start the review of pull request #%d: %s", ES: "No se pudo empezar la revisión del pull request #%d: %s"},
	ReviewStatusPending:     {EN: "Reviewing (round %d)", ES: "Revisando (ronda %d)"},
	ReviewStatusApproved:    {EN: "Approved by the reviewer (round %d)", ES: "Aprobado por el revisor (ronda %d)"},
	ReviewStatusChanges:     {EN: "Round %d asks for %d changes", ES: "La ronda %d pide %d cambios"},
	ReviewStatusFailed:      {EN: "Round %d ended without a verdict", ES: "La ronda %d terminó sin veredicto"},
	ReviewNotifyFixing:      {EN: "No session works on pull request #%d: a new one makes the changes the reviewer asked for", ES: "Ninguna sesión trabaja en el pull request #%d: una nueva hace los cambios que pidió el revisor"},
	ReviewNotifyFixFailed:   {EN: "Could not start fixing pull request #%d: %s", ES: "No se pudo empezar a corregir el pull request #%d: %s"},
	ReviewNotifyChecks: {EN: "Pull request #%d is approved but its checks fail: it is not merged",
		ES: "El pull request #%d está aprobado pero sus checks fallan: no se mergea"},
	ReviewNotifyBlocked: {EN: "Pull request #%d is approved but the host does not let it merge (conflicts or rules)",
		ES: "El pull request #%d está aprobado pero el servidor no deja mergearlo (conflictos o reglas)"},
	ReviewNotifyMerged:      {EN: "Pull request #%d was approved, its checks passed: merged", ES: "El pull request #%d fue aprobado y sus checks pasaron: mergeado"},
	ReviewNotifyQueued:      {EN: "Pull request #%d was approved: the host queued its merge", ES: "El pull request #%d fue aprobado: el servidor encoló su merge"},
	ReviewNotifyMergeFailed: {EN: "Could not merge pull request #%d: %s", ES: "No se pudo mergear el pull request #%d: %s"},
	LearningNotifyPending: {EN: "The reviewer proposed %d learning(s) for the project's agents: accept or reject them in Settings › Agents",
		ES: "El revisor propuso %d aprendizaje(s) para los agentes del proyecto: acéptalos o recházalos en Ajustes › Agentes"},
	RoleLearningNotifyPending: {EN: "The %s role proposed %d learning(s) for the project's agents: accept or reject them in Settings › Agents",
		ES: "El rol %s propuso %d aprendizaje(s) para los agentes del proyecto: acéptalos o recházalos en Ajustes › Agentes"},
	RoleLearningNotifyAuto: {EN: "%d new learning(s) from the %s role: new sessions of the project receive them",
		ES: "%d aprendizaje(s) nuevo(s) del rol %s: las sesiones nuevas del proyecto los reciben"},
	RoleNotifyGaveUp: {EN: "The %s role gave up on pull request #%d after %d attempt(s): look at it yourself",
		ES: "El rol %s se rindió en el pull request #%d después de %d intento(s): míralo tú"},
	RoleNotifyStartFailed: {EN: "Could not start the %s role on pull request #%d: %s",
		ES: "No se pudo lanzar el rol %s en el pull request #%d: %s"},
	RoleNotifyStarted: {EN: "The %s role is working on pull request #%d", ES: "El rol %s está trabajando en el pull request #%d"},
	LearningNotifyAuto: {EN: "%d new learning(s) from the reviewer: new sessions of the project receive them",
		ES: "%d aprendizaje(s) nuevo(s) del revisor: las sesiones nuevas del proyecto los reciben"},
	LearningTopicTitle: {EN: "Learnings from reviews (%s)", ES: "Aprendizajes de las revisiones (%s)"},
	LearningTopicDescription: {EN: "Kept by panal from its pull request reviews; manage them in Settings › Agents",
		ES: "Los guarda panal de sus revisiones de pull requests; adminístralos en Ajustes › Agentes"},
	LearningTopicIntro: {EN: "Lessons from earlier reviews of this project's pull requests. Follow them:",
		ES: "Lecciones de revisiones anteriores de los pull requests de este proyecto. Síguelas:"},

	MenuPreferences:  {EN: "Preferences…", ES: "Preferencias…"},
	MenuCheckUpdates: {EN: "Check for Updates…", ES: "Buscar actualizaciones…"},
	UpdatesUnavailable: {EN: "In-app updates are not available in this build.",
		ES: "Las actualizaciones integradas no están disponibles en esta compilación."},
	DialogAddProject:   {EN: "Add project", ES: "Añadir proyecto"},
	DialogCloneInto:    {EN: "Where to clone the repository", ES: "Dónde clonar el repositorio"},
	DialogExportConfig: {EN: "Export panal's configuration", ES: "Exportar la configuración de panal"},
	DialogImportConfig: {EN: "Import a panal configuration", ES: "Importar una configuración de panal"},
	DialogProjectDir:   {EN: "Folder of %s on this computer", ES: "Carpeta de %s en esta computadora"},
	AboutMessage:       {EN: "Desktop workspace for coding agents", ES: "Workspace de escritorio para agentes de código"},

	PermissionFor: {EN: "Permission for %s", ES: "Permiso para %s"},
	TermRestored:  {EN: "session restored · %s", ES: "sesión restaurada · %s"},
	MsgNudgeRead: {EN: "[panal] There are new messages for you from other sessions of this project: run `panal msg read` to read them.",
		ES: "[panal] Hay mensajes nuevos para ti de otras sesiones de este proyecto: ejecuta `panal msg read` para leerlos."},
	MsgNudgeHook: {EN: "[panal] There are new messages for you from other sessions of this project.",
		ES: "[panal] Hay mensajes nuevos para ti de otras sesiones de este proyecto."},
	TermSuspended: {EN: "suspended since %s (daemon restarted) · resume to continue", ES: "suspendida desde %s (el daemon se reinició) · reanúdala para continuar"},

	// Activity lines: "activity.<kind>" takes the target, ".bare" is used
	// without one. Keep in sync with the frontend dictionaries.
	"activity." + ActThinking:           {EN: "Thinking…", ES: "Pensando…"},
	"activity." + ActEdit:               {EN: "Editing %s", ES: "Editando %s"},
	"activity." + ActEdit + ".bare":     {EN: "Editing", ES: "Editando"},
	"activity." + ActRead:               {EN: "Reading %s", ES: "Leyendo %s"},
	"activity." + ActRead + ".bare":     {EN: "Reading", ES: "Leyendo"},
	"activity." + ActBash:               {EN: "Bash: %s", ES: "Bash: %s"},
	"activity." + ActBash + ".bare":     {EN: "Bash", ES: "Bash"},
	"activity." + ActSearch:             {EN: "Searching %s", ES: "Buscando %s"},
	"activity." + ActSearch + ".bare":   {EN: "Searching", ES: "Buscando"},
	"activity." + ActWeb:                {EN: "Web: %s", ES: "Web: %s"},
	"activity." + ActWeb + ".bare":      {EN: "Web", ES: "Web"},
	"activity." + ActSubagent:           {EN: "Subagent: %s", ES: "Subagente: %s"},
	"activity." + ActSubagent + ".bare": {EN: "Subagent", ES: "Subagente"},
	"activity." + ActTodo:               {EN: "Updating tasks", ES: "Actualizando tareas"},
	"activity." + ActMCP:                {EN: "MCP: %s", ES: "MCP: %s"},
	"activity." + ActMCP + ".bare":      {EN: "MCP", ES: "MCP"},
}

// Activity kinds (protocol activityKind): what a hook reported the agent
// doing. ActTool is any other tool (the target is its name, verbatim).
const (
	ActThinking = "thinking"
	ActEdit     = "edit"
	ActRead     = "read"
	ActBash     = "bash"
	ActSearch   = "search"
	ActWeb      = "web"
	ActSubagent = "subagent"
	ActTodo     = "todo"
	ActMCP      = "mcp"
	ActTool     = "tool"
)

// ActivityText renders a structured activity in l: "Editing main.go",
// "Leyendo go.mod". Unknown kinds (and ActTool) render the target as is.
func ActivityText(l Lang, kind, target string) string {
	key := "activity." + kind
	m, ok := messages[key]
	if !ok {
		return target
	}
	if !strings.Contains(m[EN], "%s") {
		return T(l, key)
	}
	if target == "" {
		return T(l, key+".bare")
	}
	return T(l, key, target)
}

// T renders key in l (English when l is unknown), formatting args with
// fmt verbs. Unknown keys render as the key itself.
func T(l Lang, key string, args ...any) string {
	m, ok := messages[key]
	if !ok {
		return key
	}
	s, ok := m[l]
	if !ok {
		s = m[EN]
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// parseDefaultsArray parses `defaults` plist output: ( "es-ES", en ).
func parseDefaultsArray(s string) []string {
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune("(),\n\t \"", r) }) {
		out = append(out, f)
	}
	return out
}
