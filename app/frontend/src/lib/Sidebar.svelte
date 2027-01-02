<script lang="ts">
  import { restoredSplit, sharedReason } from './daemon'
  import { IS_MAC, keyLabel } from './platform'
  import { ClipboardSetText } from '../../wailsjs/runtime/runtime'
  import { permHelp } from './permission'
  import { FIXER_ORIGIN, REVIEWER_ORIGIN, ROLE_ORIGIN, originName } from './launch'
  import {
    api,
    attentionLabel,
    changesLabel,
    needsAttention,
    rememberMode,
    displayArgs,
    errorMessage,
    rememberedMode,
    sessionTitle,
    type ForgeProjectItem,
    type Profile,
    type Project,
    type ProjectGit,
    type Session,
    type SpawnMode,
    type SpawnOptions,
    type TeardownInfo,
    type WorktreeInfo,
  } from './api'
  import { teardownChoice } from './teardown'
  import { activityText, progressOf, shortTimer, stateLabel } from './activity'
  import { hasKey, t } from './i18n.svelte'
  import GridIcon from './GridIcon.svelte'
  import PRIcon from './PRIcon.svelte'
  import ProgressBar from './ProgressBar.svelte'
  import ProjectBadge from './ProjectBadge.svelte'
  import ProjectCustomize from './ProjectCustomize.svelte'
  import { projectColor, type ProjectPatch } from './badge'
  import { dropSlot, moveTo } from './reorder'
  import { SHELL_PROFILE, folderSharers, inProjectFolder, joinNames } from './shared'
  import { arrange } from './handoff'
  import { nest, topLevelOf, type NestedRow } from './autorows'
  import { proposedMode } from './spawnmode'
  import ModelPicker from './ModelPicker.svelte'
  import AgentIcon from './AgentIcon.svelte'
  import { prettyModel } from './models'
  import {
    agentLabel,
    FIVE_HOURS,
    pct,
    peak,
    planUsage,
    totalCost,
    unusualSpan,
    until,
    usageLevel,
    usd,
    WEEK,
    type Usage,
    type UsageWindow,
  } from './usage'
  import { branchParts } from './branch'
  import { failText, sessionStage, type Stage } from './needs'
  import { prRef } from './forge'
  import { orphanList, removable } from './orphans'
  import { currentActivity, messagesAuto, sessionColor, USER, type MsgActivity } from './msgactivity'
  import { collapseAllNext, loadCollapsed, saveCollapsed } from './sidebarcollapse'
  import { clampSidebar, loadSidebarWidth, saveSidebarWidth, SIDEBAR_DEFAULT } from './sidebarwidth'
  import { portLines, portsOf } from './ports'

  /** Who started a session that the user did not: a bot, or panal's reviewer. */
  function originLabel(origin: string): string {
    if (origin === FIXER_ORIGIN) return t('session.fixer')
    if (origin === ROLE_ORIGIN) return t('session.role')
    return origin === REVIEWER_ORIGIN ? t('session.reviewer') : originName(origin)
  }
  function originTitle(origin: string): string {
    if (origin === FIXER_ORIGIN) return t('session.fixerHint')
    if (origin === ROLE_ORIGIN) return t('session.roleHint')
    return origin === REVIEWER_ORIGIN ? t('session.reviewerHint') : t('session.fromBot', { who: originName(origin) })
  }

  interface Props {
    projects: Project[]
    sessions: Session[]
    profiles: Profile[]
    selectedId: string | null
    /** Sessions shown in a split pane (the selected one included). */
    visibleIds: string[]
    currentProjectId: string | null
    onSelect: (id: string) => void
    /** Renames a session ('' resets it to the profile's name). */
    onRename: (id: string, name: string) => void
    onSelectProject: (id: string) => void
    onSpawn: (projectId: string, profileId: string, opts?: Partial<SpawnOptions>) => void
    /** panal worktrees per project (orphans are listed under it). */
    worktrees: Record<string, WorktreeInfo[]>
    /** Opens an orphaned worktree's changes (optionally with removal asked). */
    onOpenWorktree: (worktreeId: string, remove?: boolean) => void
    onKill: (id: string) => void
    /** "Continue with…" another agent. */
    onHandoff?: (id: string) => void
    /** Suspended sessions (restored after a daemon restart). */
    onResume: (id: string) => void
    onDiscard: (id: string) => void
    onResumeAll: (ids: string[]) => void
    onDiscardAll: (ids: string[]) => void
    /** Sessions a daemon restart in progress is resuming: not the user's
     * to decide. */
    resuming?: string[]
    /** Closes (kills) these sessions of a project; confirmed here first. */
    onCloseAll: (ids: string[]) => void
    onAddProject: () => void
    onRemoveProject: (id: string) => void
    /** Drag & drop: the new project order. */
    onReorderProjects: (ids: string[]) => void
    /** Renames a project or changes its badge; rejects with a message. */
    onUpdateProject: (id: string, patch: ProjectPatch) => Promise<void>
    /** Drag & drop (or ⌘⇧↑/↓): the new order of a project's sessions. */
    onReorderSessions: (projectId: string, ids: string[]) => void
    onOpenSettings: () => void
    /** Opens the past-sessions view. */
    onOpenHistory: () => void
    /** Recent messages per session (who wrote to whom, for a few seconds). */
    msgActivity?: Record<string, MsgActivity>
    /** messages.auto_deliver: the mode of projects that did not choose. */
    defaultAutoMessages?: boolean
    /** Messages waiting (held or pending) per project, for the 💬 count. */
    msgWaiting?: Record<string, number>
    /** Opens a project's conversation. */
    onOpenConversation?: (projectId: string) => void
    /** Open pull requests per project (forge.project.changed), and opening
     * the project's pull requests view. */
    prCounts?: Record<string, number>
    onOpenPRs?: (projectId: string) => void
    /** Each agent's plan usage as the daemon kept it (usage.plans), and
     * reading it again (the ⟳ of the usage line). */
    keptPlans?: Usage[]
    onRefreshUsage?: () => Promise<void>
    /** usage.enabled: the line shows (with its ⟳) before any report. */
    usageOn?: boolean
    /** Opens the grid overview (focused on a project when given). */
    onOpenGrid: (projectId?: string) => void
    /** The overview of every project is open (its row is highlighted). */
    overviewOpen?: boolean
    /** "Needs me": how many things wait for the user, panal's open and
     * merged pull requests (each session's stage), whether the view is
     * open, opening it, and opening a pull request's session changes. */
    needsCount?: number
    needOpen?: ForgeProjectItem[]
    needMerged?: ForgeProjectItem[]
    needsView?: boolean
    onOpenNeeds?: () => void
    onOpenSessionChanges?: (it: ForgeProjectItem) => void
    /** Current time (ms), ticking once per second, for the timers. */
    now: number
  }

  let {
    projects,
    sessions,
    profiles,
    selectedId,
    visibleIds,
    currentProjectId,
    onSelect,
    onRename,
    onSelectProject,
    onSpawn,
    onKill,
    onHandoff,
    onResume,
    onDiscard,
    onResumeAll,
    onDiscardAll,
    resuming = [],
    onCloseAll,
    onAddProject,
    overviewOpen = false,
    needsCount = 0,
    needOpen = [],
    needMerged = [],
    needsView = false,
    onOpenNeeds,
    onOpenSessionChanges,
    onRemoveProject,
    onReorderProjects,
    onUpdateProject,
    onReorderSessions,
    onOpenSettings,
    onOpenHistory,
    msgActivity = {},
    defaultAutoMessages = true,
    msgWaiting = {},
    onOpenConversation,
    prCounts = {},
    onOpenPRs,
    keptPlans = [],
    onRefreshUsage,
    usageOn = false,
    onOpenGrid,
    now,
    worktrees,
    onOpenWorktree,
  }: Props = $props()

  /** Collapsed projects, remembered across restarts (sidebarcollapse.ts). */
  let collapsed = $state<Record<string, boolean>>(loadCollapsed())
  $effect(() => {
    // Not before the projects load: that would forget every one of them.
    if (projects.length)
      saveCollapsed(
        collapsed,
        projects.map((p) => p.id),
      )
  })
  /** The project whose customize popover is open. */
  let customizing = $state<string | null>(null)

  function openCustomize(projectId: string, ev: MouseEvent) {
    ev.preventDefault()
    ev.stopPropagation()
    closeMenu()
    customizing = customizing === projectId ? null : projectId
  }

  /** Closes the popover and gives the focus back to the project's badge. */
  function closeCustomize() {
    const id = customizing
    customizing = null
    if (id) document.querySelector<HTMLElement>(`[data-badge="${CSS.escape(id)}"]`)?.focus()
  }
  /** The session whose name is being edited, and the text typed. */
  let renaming = $state<string | null>(null)
  let renameText = $state('')

  function startRename(s: Session) {
    renaming = s.id
    renameText = s.name ?? ''
  }

  function finishRename(save: boolean) {
    const id = renaming
    if (!id) return
    renaming = null
    const s = sessions.find((x) => x.id === id)
    const name = renameText.trim()
    if (save && s && name !== (s.name ?? '')) onRename(id, name)
  }

  function onRenameKey(e: KeyboardEvent) {
    e.stopPropagation() // keep Escape/Enter away from the window handlers
    if (e.key === 'Enter') {
      e.preventDefault()
      finishRename(true)
    } else if (e.key === 'Escape') {
      e.preventDefault()
      finishRename(false)
    }
  }

  /** Focuses and selects the rename field once it is shown. */
  function autofocus(node: HTMLInputElement) {
    node.focus()
    node.select()
  }
  let menuFor = $state<string | null>(null)
  /** Second step of the spawn menu: the profile picked, where to run it. */
  let picked = $state<Profile | null>(null)
  let projGit = $state<ProjectGit | null>(null)
  let mode = $state<SpawnMode>('same')
  let branch = $state('')
  let base = $state('')
  /** The picked agent's model ('' = its default). */
  let model = $state('')
  let defaultMode: SpawnMode = 'worktree'

  // Drag & drop: a project among projects, or a session among its project's
  // sessions. dropAt is the gap the pointer is over (see reorder.ts).
  let drag = $state<{ kind: 'project' | 'session'; id: string; projectId: string } | null>(null)
  let dropAt = $state<{ kind: 'project' | 'session'; projectId: string; slot: number } | null>(null)

  function onDragStart(ev: DragEvent, kind: 'project' | 'session', id: string, projectId: string) {
    if ((ev.target as HTMLElement).closest('button, input')) {
      ev.preventDefault()
      return
    }
    ev.stopPropagation()
    drag = { kind, id, projectId }
    ev.dataTransfer?.setData('text/plain', id)
    if (ev.dataTransfer) ev.dataTransfer.effectAllowed = 'move'
  }

  function onDragOver(ev: DragEvent, kind: 'project' | 'session', projectId: string, i: number) {
    if (!drag || drag.kind !== kind || (kind === 'session' && drag.projectId !== projectId)) return
    ev.preventDefault()
    ev.stopPropagation()
    if (ev.dataTransfer) ev.dataTransfer.dropEffect = 'move'
    dropAt = { kind, projectId, slot: dropSlot(ev.clientY, (ev.currentTarget as HTMLElement).getBoundingClientRect(), i) }
  }

  function onDrop(ev: DragEvent) {
    if (!drag || !dropAt || drag.kind !== dropAt.kind) return onDragEnd()
    ev.preventDefault()
    ev.stopPropagation()
    const { kind, id, projectId } = drag
    const slot = dropAt.slot
    onDragEnd()
    if (kind === 'project') {
      const next = moveTo(projects.map((p) => p.id), id, slot)
      if (next) onReorderProjects(next)
    } else {
      // The rows as shown (slots count them): folded earlier sessions keep their place.
      const next = moveTo(nest(arrange(byProject.get(projectId) ?? [], expanded), needOpen).map((r) => r.s.id), id, slot)
      if (next) onReorderSessions(projectId, next)
    }
  }

  function onDragEnd() {
    drag = null
    dropAt = null
  }

  /** The drop line goes before item i, or after it when it is the last. */
  const dropBefore = (kind: 'project' | 'session', projectId: string, i: number) =>
    dropAt?.kind === kind && dropAt.projectId === projectId && dropAt.slot === i
  const dropAfter = (kind: 'project' | 'session', projectId: string, i: number, n: number) =>
    dropAt?.kind === kind && dropAt.projectId === projectId && dropAt.slot === i + 1 && i === n - 1

  const byProject = $derived.by(() => {
    const m = new Map<string, Session[]>()
    for (const s of sessions) {
      const list = m.get(s.projectId) ?? []
      list.push(s)
      m.set(s.projectId, list)
    }
    return m
  })
  /** The "Projects" header's button: collapse all while any project with
   * sessions is open, otherwise expand them all. */
  const allNext = $derived(
    collapseAllNext(
      collapsed,
      projects.filter((p) => byProject.get(p.id)?.length).map((p) => p.id),
    ),
  )
  function toggleAll() {
    collapsed = allNext === 'collapse' ? Object.fromEntries(projects.map((p) => [p.id, true])) : {}
  }

  /** Sessions whose earlier ones (continued with another agent) are shown. */
  let expanded = $state<Record<string, boolean>>({})

  /** A session panal started: what for and for whom, first in its tooltip. */
  function autoTip(row: NestedRow<Session>, list: Session[]): string {
    const a = row.auto
    if (!a) return ''
    // Only what is known: without the pull request, the origin's line says it.
    if (a.number === undefined) return ''
    const parent = a.parent ? list.find((x) => x.id === a.parent) : undefined
    const kind = a.kind === 'review' ? 'Review' : a.kind === 'role' ? 'Role' : 'Fix'
    const args = { n: a.number, role: a.role ?? '' }
    return (parent ? t(`session.auto${kind}`, { ...args, name: sessionTitle(parent) }) : t(`session.auto${kind}PR`, args)) + '\n'
  }

  function badgeClass(s: Session): string {
    // Ended by panal (stop, continue…): a signal's exit code, no failure.
    if (s.state === 'exited') return s.exitCode && !s.stopped ? 'exited fail' : 'exited'
    if (needsAttention(s)) return `${s.state} attention ${s.attentionKind}`
    return s.state
  }

  // Width: drag the right edge (double-click: back to the default).
  let width = $state(loadSidebarWidth())
  let resizing: { x: number; w: number } | null = null
  function resizeStart(e: PointerEvent) {
    if (e.button !== 0) return
    e.preventDefault()
    resizing = { x: e.clientX, w: width }
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  }
  function resizeMove(e: PointerEvent) {
    if (resizing) width = clampSidebar(resizing.w + e.clientX - resizing.x)
  }
  function resizeEnd() {
    if (!resizing) return
    resizing = null
    saveSidebarWidth(width)
  }
  function resizeReset() {
    width = SIDEBAR_DEFAULT
    saveSidebarWidth(width)
  }

  /** The state word, when it says more than the dot's color: attention,
   * a wait, an exit or a suspended session. Working / idle are in the
   * tooltip. */
  function showsState(s: Session): boolean {
    return needsAttention(s) || s.state === 'waiting_input' || s.state === 'exited' || s.state === 'suspended'
  }

  /** Suspended sessions that need the user (restoredSplit, lib/daemon.ts). */
  const restored = $derived(restoredSplit(sessions, resuming))
  const failedReason = $derived(sharedReason(restored.failed))
  // The plan limits of each agent's account, from its sessions' newest report.
  const plans = $derived(planUsage(sessions, now, keptPlans))
  // What the live sessions cost so far (list price), null when none says.
  const spent = $derived(totalCost(sessions))

  // ⟳: reads the agents' usage again (spinning meanwhile).
  let usageBusy = $state(false)
  async function refreshUsage() {
    if (usageBusy || !onRefreshUsage) return
    usageBusy = true
    try {
      await onRefreshUsage()
    } finally {
      usageBusy = false
    }
  }
  function windowLine(w: UsageWindow, weekly: boolean): string {
    const left = until(w.resetsAt, now)
    const span = unusualSpan(w, weekly ? WEEK : FIVE_HOURS)
    const line = span
      ? t('usage.spanTitle', { span, pct: pct(w.usedPct) })
      : t(weekly ? 'usage.weeklyTitle' : 'usage.fiveHourTitle', { pct: pct(w.usedPct) })
    return line + (left ? ' ' + t('usage.resetsIn', { left }) : '')
  }
  function planTitle(agent: string, fiveHour?: UsageWindow, weekly?: UsageWindow): string {
    const lines = [t('usage.planTitle', { agent: agentLabel(agent) })]
    if (fiveHour) lines.push(windowLine(fiveHour, false))
    if (weekly) lines.push(windowLine(weekly, true))
    return lines.join('\n')
  }
  function sessionUsageTitle(u: Usage): string {
    const lines: string[] = []
    if (u.contextPct !== undefined) lines.push(t('usage.ctxTitle', { pct: pct(u.contextPct) }))
    if (u.costUsd !== undefined) lines.push(t('usage.costTitle', { cost: usd(u.costUsd) }))
    return lines.join('\n')
  }

  function tooltip(s: Session): string {
    let base = `${stateLabel(s)} · ${[s.cmd, displayArgs(s.args)].filter(Boolean).join(' ')} · ${s.cwd} · ${s.id}`
    if (permHelp(s.permission)) base = `${permHelp(s.permission)}\n${base}`
    if (s.origin) base = `${originTitle(s.origin)}\n${base}`
    if (s.state === 'suspended') {
      const at = s.suspendedAt ? new Date(s.suspendedAt).toLocaleString() : ''
      base = `${t('sidebar.suspendedSince', { at })}\n${base}`
      if (s.resumeError) base = `${t('sidebar.resumeFailed', { msg: s.resumeError })}\n${base}`
      return base
    }
    if (s.activity) base = `${activityText(s)}\n${base}`
    if (!s.attentionKind || s.state === 'exited') return base
    const what = attentionLabel(s.attentionKind)
    return `${what}${s.attentionMessage ? `: ${s.attentionMessage}` : ''}\n${base}`
  }

  function toggleMenu(projectId: string, ev: MouseEvent) {
    ev.stopPropagation()
    customizing = null
    if (menuFor === projectId) {
      closeMenu()
      return
    }
    menuFor = projectId
    picked = null
    projGit = null
    // What the second step needs: is it a repo, its branches, the default.
    void api
      .projectGit(projectId)
      .then((g) => menuFor === projectId && (projGit = g))
      .catch(() => menuFor === projectId && (projGit = { isRepo: false, branches: [], error: t('git.unavailable') }))
    void api
      .getSettings()
      .then((st) => (defaultMode = st.git?.defaultMode === 'same' ? 'same' : 'worktree'))
      .catch(() => {})
  }

  const canWorktree = $derived(!!projGit?.isRepo && !projGit.error)
  /** Live agents already in the folder of the project whose menu is open. */
  const menuSharers = $derived(menuFor ? folderSharers(sessions, menuFor) : [])
  /** Suggest a worktree: an agent (not a plain shell) is being started where
   * another one already works. */
  const suggestWorktree = $derived(!!picked && picked.id !== SHELL_PROFILE && menuSharers.length > 0)

  // The repo info can arrive after the profile was picked: no worktree
  // outside git, and the base it reports.
  $effect(() => {
    if (!picked || !projGit) return
    if (mode === 'worktree' && !canWorktree) mode = 'same'
    if (!base) base = projGit.defaultBase || projGit.currentBranch || ''
  })

  function names(list: Session[]): string {
    return joinNames(list.map(sessionTitle))
  }

  /** The agent a session runs, for its mark on the second line: the
   * profile's hook integration (claude, opencode…) or its id; none for a shell. */
  function sessionAgent(s: Session): { mark: string; title: string } | null {
    if (s.profileId === SHELL_PROFILE) return null
    const prof = profiles.find((p) => p.id === s.profileId)
    const name = prof?.name || s.profileId
    return {
      mark: prof?.setupHooks || s.profileId,
      title: s.model ? t('sidebar.agentModel', { agent: name, model: modelLabel(s.model) }) : name,
    }
  }

  /** A model as shown in the mark's tooltip, with its raw id when the name differs (just the id when the name is cut). */
  function modelLabel(m: string): string {
    const pretty = prettyModel(m)
    return pretty === m || pretty.endsWith('…') ? m : `${pretty} (${m})`
  }

  /** A session's stage chip: its pull request and where it stands. */
  function stageText(stage: Stage, it: ForgeProjectItem): string {
    const ref = prRef(it.pr.url.includes('/-/merge_requests/') ? 'gitlab' : 'github', it.pr.number)
    return stage === 'pr' ? ref : `${ref} · ${t(`stage.${stage}`)}`
  }
  function stageTitle(stage: Stage, it: ForgeProjectItem): string {
    const why =
      stage === 'failing'
        ? failText(it, t)
        : t(`stage.${stage}Hint`)
    return `${it.pr.title}\n${why}`
  }

  function changesTitle(s: Session): string {
    const n = s.git?.files ?? 0
    const others = inProjectFolder(s) ? folderSharers(sessions, s.projectId, s.id) : []
    return others.length ? t('sidebar.sharedTitle', { n, names: names(others) }) : t('sidebar.filesChanged', { n })
  }

  function randomSuffix(): string {
    return Math.random().toString(16).slice(2, 6)
  }

  function pick(projectId: string, prof: Profile) {
    picked = prof
    // Another agent already works in the project folder: suggest a worktree,
    // so the two don't share a branch and changes.
    const shell = prof.id === SHELL_PROFILE
    const busy = !shell && folderSharers(sessions, projectId).length > 0
    mode = proposedMode({ shell, busy, remembered: rememberedMode(projectId, defaultMode), fallback: defaultMode })
    if (mode === 'worktree' && projGit && !canWorktree) mode = 'same'
    branch = `agent/${prof.id}-${randomSuffix()}`
    base = projGit?.defaultBase || projGit?.currentBranch || ''
    model = ''
  }

  function launch(projectId: string) {
    if (!picked) return
    const wt = mode === 'worktree' && canWorktree
    // A suggested worktree (the folder was busy) is not a preference, and a
    // shell always starts in the folder.
    if (!suggestWorktree && picked.id !== SHELL_PROFILE) rememberMode(projectId, wt ? 'worktree' : 'same')
    const prof = picked
    closeMenu()
    const m = prof.takesModel ? model : ''
    onSpawn(projectId, prof.id, wt ? { mode: 'worktree', branch: branch.trim(), base, model: m } : { mode: 'same', model: m })
  }

  function closeMenu() {
    menuFor = null
    picked = null
  }

  function orphansOf(projectId: string): WorktreeInfo[] {
    return orphanList(worktrees[projectId] ?? [])
  }

  // "Remove merged (N)": the project being confirmed, then the outcome.
  let mergedAsk = $state<string | null>(null)
  let mergedTeardown = $state<TeardownInfo | null>(null)
  let mergedRunTeardown = $state(false)
  let mergedChecking = $state(false)
  let mergedBusy = $state(false)
  let mergedNote = $state<{ projectId: string; text: string; error?: boolean } | null>(null)
  let mergedNoteTimer = 0

  // "Close all sessions…" of a project: two steps, on the sessions listed
  // when it was opened (one started meanwhile isn't closed).
  let closeAsk = $state<{ projectId: string; step: 1 | 2; ids: string[] } | null>(null)
  const liveOf = (list: Session[]) => list.filter((s) => s.state !== 'exited')
  function askCloseAll(projectId: string, list: Session[]) {
    closeAsk = { projectId, step: 1, ids: liveOf(list).map((s) => s.id) }
  }
  function busy(s: Session): boolean {
    return needsAttention(s) || s.state === 'waiting_input' || s.state === 'running'
  }
  function confirmCloseAll() {
    if (!closeAsk) return
    const ids = closeAsk.ids
    closeAsk = null
    onCloseAll(ids)
  }
  // Focus Cancel, not the closing button, so Enter doesn't close anything.
  function focusCancel(node: HTMLElement) {
    node.focus()
  }

  /** Asks before removing a project's merged worktrees, with the teardown
   * they would run (from a dry run). */
  async function askMerged(projectId: string) {
    mergedAsk = projectId
    mergedTeardown = null
    mergedChecking = true
    try {
      const r = await api.removeMergedWorktrees(projectId, { dryRun: true })
      if (mergedAsk !== projectId) return
      mergedTeardown = r.teardown ?? null
      mergedRunTeardown = !!r.teardown?.trusted
    } catch {
      // the removal itself reports what is wrong
    } finally {
      if (mergedAsk === projectId) mergedChecking = false
    }
  }

  async function removeMerged(projectId: string) {
    mergedBusy = true
    try {
      const r = await api.removeMergedWorktrees(projectId, teardownChoice(mergedTeardown, mergedRunTeardown))
      let text = r.skipped.length
        ? t('sidebar.removedMergedSkipped', {
            n: r.removed.length,
            m: r.skipped.length,
            why: r.skipped.map((s) => `${s.worktree.branch}: ${s.reason}`).join('; '),
          })
        : t('sidebar.removedMerged', { n: r.removed.length })
      if (r.teardownFailed?.length)
        text += ' ' + t('sidebar.teardownFailed', { why: r.teardownFailed.map((f) => `${f.worktree.branch}: ${f.reason}`).join('; ') })
      mergedNote = { projectId, text, error: !!r.teardownFailed?.length }
    } catch (e) {
      mergedNote = { projectId, text: errorMessage(e), error: true }
    } finally {
      mergedBusy = false
      mergedAsk = null
    }
    clearTimeout(mergedNoteTimer)
    mergedNoteTimer = window.setTimeout(() => (mergedNote = null), 8000)
  }

  function reopen(projectId: string, w: WorktreeInfo) {
    const shell = profiles.find((p) => p.id === 'shell') ?? profiles[0]
    if (!shell) return
    onSpawn(projectId, shell.id, { worktreeId: w.id })
  }

  function branchTitle(s: Session): string {
    let out = t('sidebar.worktreeOn', { branch: s.git?.head || s.branch || '' })
    if (s.git?.head && s.branch && s.git.head !== s.branch) out += ` (${t('changes.startedOn', { branch: s.branch }).replace(/^· /, '')})`
    if (s.base) out += t('sidebar.worktreeFrom', { base: s.base })
    if (s.git) {
      out += `\n${t('sidebar.filesChanged', { n: s.git.files })} · ${t('git.uncommitted', { n: s.git.uncommitted })} · ${t('git.commitsAhead', { n: s.git.ahead })}`
    }
    return out
  }

  /** Why worktrees are unavailable, in the UI language when known. */
  function gitReason(g: ProjectGit | null): string {
    const key = `git.${g?.errorCode ?? ''}`
    if (g?.errorCode && hasKey(key)) return t(key)
    return g?.error || t('git.not_a_repo')
  }
</script>

{#snippet branchText(branch: string)}
  {@const p = branchParts(branch)}
  <span class="bh">⎇ {p.head}</span>{#if p.tail}<span class="bt">{p.tail}</span>{/if}
{/snippet}

<svelte:window
  onclick={() => {
    closeMenu()
    customizing = null
  }}
  onkeydown={(e) => {
    if (e.key !== 'Escape') return
    if (menuFor) closeMenu()
    if (customizing) closeCustomize()
  }}
/>

<aside class="sidebar" style:width="{width}px" style:min-width="{width}px">
  <div class="titlebar drag">
    <span class="brand">panal</span>
  </div>

  <div class="nav">
    <button class="overview" class:active={overviewOpen} title={t('sidebar.overview')} onclick={() => onOpenGrid()}>
      <span class="overview-icon"><GridIcon size={13} /></span>
      <span class="overview-label">{t('sidebar.overviewLabel')}</span>
      <kbd>{keyLabel('⌘0')}</kbd>
    </button>
    {#if onOpenNeeds}
      <button class="overview needs" class:active={needsView} title={t('needs.hint')} onclick={() => onOpenNeeds()}>
        <span class="overview-icon">◎</span>
        <span class="overview-label">{t('needs.title')}</span>
        {#if needsCount}<span class="needs-count">{needsCount}</span>{/if}
      </button>
    {/if}
  </div>

  {#if restored.resumable.length}
    <div class="restored" role="status">
      <span>{t('sidebar.restoredBanner', { n: restored.resumable.length })}</span>
      <span class="restored-actions">
        <button onclick={() => onResumeAll(restored.resumable.map((s) => s.id))}>{t('sidebar.resumeAll')}</button>
        <button class="danger" onclick={() => onDiscardAll(restored.resumable.map((s) => s.id))}>{t('sidebar.discardAll')}</button>
      </span>
    </div>
  {/if}
  {#if restored.failed.length}
    <div class="restored failed" role="status" title={restored.failed.map((s) => `${s.name || s.id}: ${s.resumeError}`).join('\n')}>
      <span
        >{failedReason
          ? t('sidebar.restoredFailedWhy', { n: restored.failed.length, why: t(`sidebar.restoredWhy.${failedReason}`) })
          : t('sidebar.restoredFailed', { n: restored.failed.length })}</span
      >
      <span class="restored-actions">
        <button class="danger" onclick={() => onDiscardAll(restored.failed.map((s) => s.id))}>{t('sidebar.discardAll')}</button>
      </span>
    </div>
  {/if}

  <div class="projects">
    {#if projects.length >= 2 || sessions.length}
      <div class="projects-head">
        <span>{t('sidebar.projects')}</span>
        {#if sessions.length}<button
          class="collapse-all"
          title={t(allNext === 'collapse' ? 'sidebar.collapseAll' : 'sidebar.expandAll')}
          aria-label={t(allNext === 'collapse' ? 'sidebar.collapseAll' : 'sidebar.expandAll')}
          onclick={toggleAll}
        >
          <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
            {#if allNext === 'collapse'}
              <path d="M3.5 1.5 6 4l2.5-2.5M3.5 10.5 6 8l2.5 2.5" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" />
            {:else}
              <path d="M3.5 4 6 1.5 8.5 4M3.5 8 6 10.5 8.5 8" fill="none" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" />
            {/if}
          </svg>
        </button>{/if}
      </div>
    {/if}
    {#each projects as p, pi (p.id)}
      {@const list = byProject.get(p.id) ?? []}
      {@const pending = list.filter(needsAttention).length}
      <section class="project" class:current={p.id === currentProjectId}>
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div
          class="project-row"
          class:dragging={drag?.kind === 'project' && drag.id === p.id}
          class:drop-before={dropBefore('project', '', pi)}
          class:drop-after={dropAfter('project', '', pi, projects.length)}
          title={p.path}
          draggable={customizing !== p.id}
          ondragstart={(e) => onDragStart(e, 'project', p.id, '')}
          ondragover={(e) => onDragOver(e, 'project', '', pi)}
          ondrop={onDrop}
          ondragend={onDragEnd}
          onclick={() => onSelectProject(p.id)}
          oncontextmenu={(e) => openCustomize(p.id, e)}
        >
          <button
            class="chevron"
            class:closed={collapsed[p.id]}
            aria-label={collapsed[p.id] ? t('sidebar.expand') : t('sidebar.collapse')}
            onclick={(e) => {
              e.stopPropagation()
              collapsed[p.id] = !collapsed[p.id]
            }}>▾</button
          >
          <button
            class="badge-btn"
            data-badge={p.id}
            aria-expanded={customizing === p.id}
            title={t('sidebar.customizeProject')}
            aria-label={t('project.customize')}
            onclick={(e) => openCustomize(p.id, e)}><ProjectBadge project={p} /></button
          >
          <span class="project-name">{p.name}</span>
          {#if list.length >= 2 || p.messages}
            {@const auto = messagesAuto(p, defaultAutoMessages)}
            <button
              class="msg-mode"
              class:manual={!auto}
              title={auto ? t('sidebar.msgAutoTitle') : t('sidebar.msgManualTitle')}
              onclick={(e) => {
                e.stopPropagation()
                void onUpdateProject(p.id, { messages: auto ? 'manual' : 'auto' })
              }}>{auto ? '⇄' : '⏸'}</button
            >
          {/if}
          {#if onOpenPRs}
            <button
              class="prs-btn"
              class:has={!!prCounts[p.id]}
              title={t('sidebar.pullRequests', { n: prCounts[p.id] ?? 0 })}
              aria-label={t('sidebar.pullRequests', { n: prCounts[p.id] ?? 0 })}
              onclick={(e) => {
                e.stopPropagation()
                onOpenPRs(p.id)
              }}
              ><PRIcon size={11} />{#if prCounts[p.id]}<span>{prCounts[p.id]}</span>{/if}</button
            >
          {/if}
          {#if onOpenConversation && (list.length >= 2 || msgWaiting[p.id])}
            <button
              class="convo"
              class:waiting={!!msgWaiting[p.id]}
              title={t('sidebar.conversation')}
              aria-label={t('sidebar.conversation')}
              onclick={(e) => {
                e.stopPropagation()
                onOpenConversation(p.id)
              }}
              >💬{#if msgWaiting[p.id]}<span>{msgWaiting[p.id]}</span>{/if}</button
            >
          {/if}
          {#if pending}
            <span class="attn-count" title={t('sidebar.needAttention', { n: pending })}
              >{pending}</span
            >
          {:else if list.length}<span class="count">{topLevelOf(list, needOpen).length}</span>{/if}
          <span class="row-actions">
            <button class="icon" title={t('sidebar.projectOverview')} aria-label={t('sidebar.projectOverview')} onclick={(e) => {
              e.stopPropagation()
              onOpenGrid(p.id)
            }}><GridIcon size={12} /></button>
            {#if liveOf(list).length}
              <button class="icon" title={t('sidebar.closeAllTitle')} aria-label={t('sidebar.closeAllTitle')} onclick={(e) => {
                e.stopPropagation()
                askCloseAll(p.id, list)
              }}>⏻</button>
            {/if}
            <button class="icon" title={t('sidebar.removeProject')} onclick={(e) => {
              e.stopPropagation()
              onRemoveProject(p.id)
            }}>−</button>
            <button class="icon" title={t('sidebar.newSession')} onclick={(e) => toggleMenu(p.id, e)}>+</button>
          </span>
          {#if customizing === p.id}
            <!-- svelte-ignore a11y_click_events_have_key_events -->
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <div
              class="menu wide"
              role="dialog"
              aria-label={t('project.customize')}
              tabindex="-1"
              title=""
              onclick={(e) => e.stopPropagation()}
              oncontextmenu={(e) => e.stopPropagation()}
            >
              <ProjectCustomize
                project={p}
                onSave={(patch) => onUpdateProject(p.id, patch)}
                onClose={closeCustomize}
              />
            </div>
          {/if}
          {#if menuFor === p.id}
            <!-- svelte-ignore a11y_click_events_have_key_events -->
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <div class="menu" class:wide={!!picked} onclick={(e) => e.stopPropagation()}>
              {#if !picked}
                {#each profiles as prof (prof.id)}
                  <button class="menu-item" title={prof.path ?? prof.cmd} onclick={() => pick(p.id, prof)}>
                    <span>{prof.name || prof.id}</span>
                    <span class="menu-cmd">{prof.id}</span>
                  </button>
                {:else}
                  <div class="menu-empty">{t('sidebar.noAgents')}</div>
                {/each}
                <div class="menu-sep"></div>
                <button
                  class="menu-item muted"
                  onclick={() => {
                    closeMenu()
                    onOpenSettings()
                  }}><span>{t('sidebar.chooseAgents')}</span><span class="menu-cmd">{keyLabel('⌘,')}</span></button
                >
              {:else}
                <form
                  class="spawn-form"
                  onsubmit={(e) => {
                    e.preventDefault()
                    launch(p.id)
                  }}
                >
                  <div class="spawn-head">
                    <button type="button" class="icon back" title={t('sidebar.back')} onclick={() => (picked = null)}>‹</button>
                    <b>{picked.name || picked.id}</b>
                  </div>
                  <label class="opt">
                    <input type="radio" bind:group={mode} value="same" />
                    <span><b>{t('sidebar.sameFolder')}</b><em>{p.path}</em></span>
                  </label>
                  <label
                    class="opt"
                    class:disabled={!canWorktree}
                    title={!projGit ? t('sidebar.checkingRepo') : canWorktree ? '' : t('sidebar.unavailable', { reason: gitReason(projGit) })}
                  >
                    <input type="radio" bind:group={mode} value="worktree" disabled={!canWorktree} />
                    <span
                      ><b>{t('sidebar.newWorktree')}</b><em
                        >{!projGit ? t('sidebar.checkingGit') : canWorktree ? t('sidebar.ownBranch') : gitReason(projGit)}</em
                      ></span
                    >
                  </label>
                  {#if suggestWorktree && canWorktree}
                    <p class="shared-hint" class:warn={mode === 'same'}>
                      {t('sidebar.sharedHint', { n: menuSharers.length, names: names(menuSharers) })}
                    </p>
                  {/if}
                  {#if mode === 'worktree' && canWorktree}
                    <label class="fld">
                      <span>{t('sidebar.branch')}</span>
                      <input bind:value={branch} spellcheck="false" placeholder="agent/…" />
                    </label>
                    <label class="fld">
                      <span>{t('sidebar.base')}</span>
                      <select bind:value={base}>
                        {#each projGit?.branches ?? [] as b (b)}
                          <option value={b}>{b}{b === projGit?.currentBranch ? t('sidebar.current') : ''}</option>
                        {/each}
                      </select>
                    </label>
                  {/if}
                  {#if picked.takesModel}
                    <div class="fld">
                      <span>{t('sidebar.modelField')}</span>
                      <ModelPicker profileId={picked.id} value={model} onChange={(m) => (model = m)} />
                    </div>
                  {/if}
                  <div class="spawn-actions">
                    <button type="submit" class="launch">{t('sidebar.launch')}</button>
                  </div>
                </form>
              {/if}
            </div>
          {/if}
        </div>

        {#if closeAsk?.projectId === p.id}
          {@const ask = closeAsk}
          {@const closing = ask.ids.map((id) => list.find((s) => s.id === id)).filter((s) => !!s)}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div class="merged-ask close-ask" onkeydown={(e) => e.key === 'Escape' && (closeAsk = null)}>
            {#if ask.step === 1}
              <p>{t('sidebar.closeAllAsk', { n: closing.length })}</p>
              <ul>
                {#each closing as s (s.id)}
                  <li class:busy={busy(s)}>
                    {s.name || s.profileId}<span class="close-state">{' · '}{stateLabel(s)}</span>{#if s.git?.uncommitted}<span
                        class="close-dirty">{' · '}{t('sidebar.closeAllUncommitted', { n: s.git.uncommitted })}</span
                      >{/if}
                  </li>
                {/each}
              </ul>
              <p class="close-note">{t('sidebar.closeAllHistory')}</p>
              <div class="merged-ask-actions">
                <button class="danger" onclick={() => (closeAsk = { ...ask, step: 2 })}>{t('sidebar.closeAllContinue')}</button>
                <button use:focusCancel onclick={() => (closeAsk = null)}>{t('sidebar.cancel')}</button>
              </div>
            {:else}
              <p><b>{t('sidebar.closeAllSure', { n: closing.length })}</b></p>
              <div class="merged-ask-actions">
                <button class="danger strong" onclick={confirmCloseAll}>{t('sidebar.closeAllConfirm', { n: closing.length })}</button>
                <button use:focusCancel onclick={() => (closeAsk = null)}>{t('sidebar.cancel')}</button>
              </div>
            {/if}
          </div>
        {/if}

        {#if !collapsed[p.id]}
          {@const rows = nest(arrange(list, expanded), needOpen)}
          <ul class="sessions" style:--c={`var(--${projectColor(p)})`}>
            {#each rows as row, i (row.s.id)}
              {@const s = row.s}
              {@const timer = shortTimer(s, now)}
              {@const prog = s.state !== 'exited' ? progressOf(s) : undefined}
              {@const head = s.mode === 'worktree' && s.branch ? s.git?.head || s.branch : s.git?.head}
              {@const stg = s.state === 'exited' ? null : sessionStage(s, needOpen, needMerged)}
              {@const agent = sessionAgent(s)}
              <li class:child={row.child} class:under={!!row.under} class:auto={!!row.auto}>
                <!-- svelte-ignore a11y_click_events_have_key_events -->
                <!-- svelte-ignore a11y_no_static_element_interactions -->
                <div
                  class="session"
                  class:dragging={drag?.kind === 'session' && drag.id === s.id}
                  class:drop-before={dropBefore('session', p.id, i)}
                  class:drop-after={dropAfter('session', p.id, i, rows.length)}
                  draggable={renaming !== s.id && !row.under}
                  ondragstart={(e) => onDragStart(e, 'session', s.id, p.id)}
                  ondragover={(e) => onDragOver(e, 'session', p.id, i)}
                  ondrop={onDrop}
                  ondragend={onDragEnd}
                  class:selected={s.id === selectedId}
                  class:shown={s.id !== selectedId && visibleIds.includes(s.id)}
                  class:needs={needsAttention(s)}
                  class:talking={!!currentActivity(msgActivity, s.id, now)}
                  style:--talk={`var(--${sessionColor(s.id) || 'blue'})`}
                  title={autoTip(row, list) + tooltip(s)}
                  onclick={() => renaming !== s.id && onSelect(s.id)}
                  oncontextmenu={(e) => {
                    e.preventDefault()
                    startRename(s)
                  }}
                >
                  <div class="line">
                    {#if row.auto}
                      <span class="mark {badgeClass(s)}" aria-hidden="true">
                        {#if row.auto.kind === 'review'}
                          <svg viewBox="0 0 12 12" width="11" height="11"
                            ><circle cx="5" cy="5" r="3.4" fill="none" stroke="currentColor" stroke-width="1.5" /><path
                              d="M7.6 7.6 10.8 10.8"
                              stroke="currentColor"
                              stroke-width="1.6"
                              stroke-linecap="round"
                            /></svg
                          >
                        {:else if row.auto.kind === 'role'}
                          <svg viewBox="0 0 12 12" width="11" height="11"
                            ><path
                              d="M6 1.2 10.2 3.6v4.8L6 10.8 1.8 8.4V3.6z"
                              fill="none"
                              stroke="currentColor"
                              stroke-width="1.3"
                              stroke-linejoin="round"
                            /><circle cx="6" cy="6" r="1.3" fill="currentColor" /></svg
                          >
                        {:else}
                          <svg viewBox="0 0 12 12" width="11" height="11"
                            ><path
                              d="M8.6 1.2a2.6 2.6 0 0 0-2.4 3.5L1.6 9.3a1 1 0 0 0 1.4 1.4l4.6-4.6a2.6 2.6 0 0 0 3.5-2.4l-1.5 1.5-1.4-.4-.4-1.4z"
                              fill="none"
                              stroke="currentColor"
                              stroke-width="1.2"
                              stroke-linejoin="round"
                            /></svg
                          >
                        {/if}
                      </span>
                    {:else}
                      <span class="dot {badgeClass(s)}"></span>
                    {/if}
                    {#if renaming === s.id}
                      <input
                        class="rename"
                        bind:value={renameText}
                        placeholder={s.profileId}
                        maxlength="80"
                        spellcheck="false"
                        aria-label={t('sidebar.renameLabel')}
                        {@attach autofocus}
                        onkeydown={onRenameKey}
                        onblur={() => finishRename(true)}
                        onclick={(e) => e.stopPropagation()}
                        ondblclick={(e) => e.stopPropagation()}
                      />
                    {:else}
                      <!-- svelte-ignore a11y_no_static_element_interactions -->
                      <span
                        class="session-name"
                        title={t('sidebar.renameHint')}
                        ondblclick={(e) => {
                          e.stopPropagation()
                          startRename(s)
                        }}>{sessionTitle(s)}</span
                      >
                    {/if}
                    {#if row.child}<span class="earlier-tag">{t('sidebar.earlierTag')}</span>{/if}
                    {#if row.earlier}
                      <button
                        class="earlier"
                        class:open={expanded[s.id]}
                        title={t(expanded[s.id] ? 'sidebar.earlierHide' : 'sidebar.earlierShow', { name: row.from ? sessionTitle(row.from) : '' })}
                        onclick={(e) => {
                          e.stopPropagation()
                          expanded = { ...expanded, [s.id]: !expanded[s.id] }
                        }}>⇠ {row.from ? sessionTitle(row.from) : ''}{row.earlier > 1 ? ` +${row.earlier - 1}` : ''}</button
                      >
                    {/if}
                    {#if s.permission === 'bypass'}<span class="perm" title={permHelp(s.permission)}>⚠</span>{/if}
                    {#if s.origin && !row.auto}<span class="origin" title={originTitle(s.origin)}>{originLabel(s.origin)}</span>{/if}
                    {#if s.git && s.git.files > 0}
                      <span class="changes" title={changesTitle(s)}>{changesLabel(s.git)}</span>
                    {/if}
                    {#if s.msgPending}
                      <span class="mail" title={t('sidebar.msgPending', { n: s.msgPending })}
                        ><svg viewBox="0 0 12 9" width="11" height="9" aria-hidden="true"
                          ><rect x="0.6" y="0.6" width="10.8" height="7.8" rx="1.3" fill="none" stroke="currentColor" stroke-width="1.2" /><path
                            d="M1 1.2 6 5l5-3.8"
                            fill="none"
                            stroke="currentColor"
                            stroke-width="1.2"
                            stroke-linejoin="round"
                          /></svg
                        >{s.msgPending}</span
                      >
                    {/if}
                    <span class="grow"></span>
                    {#if showsState(s)}<span class="state {badgeClass(s)}">{stateLabel(s)}</span>{/if}
                    {#if timer.text}<span class="timer" class:stalled={timer.stalled}>{timer.text}</span>{/if}
                    {#if s.state === 'suspended'}
                      <button
                        class="resume"
                        title={t(`sidebar.resumeTitle.${s.resumeMode === 'agent' || s.resumeMode === 'args' ? s.resumeMode : 'fresh'}`)}
                        onclick={(e) => {
                          e.stopPropagation()
                          onResume(s.id)
                        }}>▶ {t('sidebar.resume')}</button
                      >
                      <button
                        class="icon kill"
                        title={t('sidebar.discard')}
                        onclick={(e) => {
                          e.stopPropagation()
                          onDiscard(s.id)
                        }}>×</button
                      >
                    {:else}
                      {#if row.n >= 0 && row.n < 9 && p.id === currentProjectId && s.id === selectedId}<span class="kbd">{keyLabel(`⌘${row.n + 1}`)}</span>{/if}
                      {#if onHandoff && s.state !== 'exited' && s.profileId !== SHELL_PROFILE}
                        <button
                          class="icon handoff"
                          title={t('sidebar.handoff')}
                          onclick={(e) => {
                            e.stopPropagation()
                            onHandoff(s.id)
                          }}>⇢</button
                        >
                      {/if}
                      <button
                        class="icon kill"
                        title={s.state === 'exited' ? t('sidebar.removeFromList') : t('sidebar.stopSession')}
                        onclick={(e) => {
                          e.stopPropagation()
                          onKill(s.id)
                        }}>×</button
                      >
                    {/if}
                  </div>
                  {#if stg || head || agent || s.port || s.browserUrl || s.usage?.contextPct !== undefined || s.usage?.costUsd !== undefined}
                    <div class="sub">
                      {#if s.mode === 'worktree' && s.branch}
                        <span class="chip" title={branchTitle(s)}>{@render branchText(s.git?.head || s.branch)}</span>
                      {:else if s.git?.head}
                        <span class="chip same" title={t('sidebar.folderBranch', { branch: s.git.head })}>{@render branchText(s.git.head)}</span>
                      {/if}
                      {#if stg}
                        <button
                          class="stage st-{stg.stage}"
                          title={stageTitle(stg.stage, stg.item)}
                          onclick={(e) => {
                            e.stopPropagation()
                            onOpenSessionChanges?.(stg.item)
                          }}>{stageText(stg.stage, stg.item)}</button
                        >
                      {/if}
                      {#if agent}<span class="agent" role="img" aria-label={agent.title} title={agent.title}><AgentIcon agent={agent.mark} size={13} /></span>{/if}
                      <span class="grow"></span>
                      {#if s.usage && (s.usage.contextPct !== undefined || s.usage.costUsd !== undefined)}
                        {@const u = s.usage}
                        <span class="ctx" class:warn={u.contextPct !== undefined && usageLevel(u.contextPct) !== 'ok'} title={sessionUsageTitle(u)}
                          >{[u.contextPct !== undefined ? t('usage.ctxShort', { pct: pct(u.contextPct) }) : '', u.costUsd !== undefined ? usd(u.costUsd) : '']
                            .filter(Boolean)
                            .join(' · ')}</span
                        >
                      {/if}
                      {#if s.port}
                        {@const ps = portsOf(s)}
                        <button
                          class="port"
                          title={t('sidebar.ports', { list: portLines(ps), port: s.port })}
                          onclick={(e) => {
                            e.stopPropagation()
                            void ClipboardSetText(`localhost:${s.port}`)
                          }}>:{s.port}{ps.length > 1 ? ` +${ps.length - 1}` : ''}</button
                        >
                      {/if}
                      {#if s.browserUrl}
                        <button
                          class="browser"
                          title={t('sidebar.browser', { url: s.browserUrl })}
                          onclick={(e) => {
                            e.stopPropagation()
                            if (e.altKey) void api.closeBrowser(s.id)
                            else void ClipboardSetText(s.browserUrl ?? '')
                          }}>🌐</button
                        >
                      {/if}
                    </div>
                  {/if}
                  {#if currentActivity(msgActivity, s.id, now)}
                    {@const act = currentActivity(msgActivity, s.id, now)!}
                    {@const c = sessionColor(act.peer)}
                    <div class="msg-act" class:held={act.held} title={act.text}>
                      <span class="msg-dir">{act.dir === 'out' ? '→' : '←'}</span>
                      <span class="msg-peer" style:--c={c ? `var(--${c})` : 'var(--fg-dim)'}
                        >{act.peer === USER ? t('msg.you') : act.peerName || act.peer}</span
                      >{#if act.held}<span class="msg-held" title={t('sidebar.msgHeld')}>⏸</span>{/if}
                      <span class="msg-text">{act.text}</span>
                    </div>
                  {/if}
                  {#if prog}<div class="row-progress"><ProgressBar progress={prog} /></div>{/if}
                </div>
              </li>
            {:else}
              <li class="no-sessions">{t('sidebar.noSessions')}</li>
            {/each}
          </ul>
          {@const orphans = orphansOf(p.id)}
          {@const done = orphans.filter(removable)}
          {#if orphans.length}
            <div class="orphans">
              <div class="orphans-head">
                <span class="orphans-title" title={t('sidebar.orphansTitle')}>{t('sidebar.orphans')}</span>
                {#if done.length && mergedAsk !== p.id}
                  <button class="remove-merged" title={t('sidebar.removeMergedTitle')} onclick={() => askMerged(p.id)}
                    >{t('sidebar.removeMerged', { n: done.length })}</button
                  >
                {/if}
              </div>
              {#if mergedAsk === p.id && done.length}
                <div class="merged-ask">
                  <p>{t('sidebar.removeMergedAsk', { n: done.length })}</p>
                  <ul>
                    {#each done as w (w.id)}<li>{@render branchText(w.branch)}</li>{/each}
                  </ul>
                  {#if mergedTeardown?.error}
                    <p class="teardown">{t('changes.teardownUnreadable', { err: mergedTeardown.error })}</p>
                  {:else if mergedTeardown}
                    <label class="teardown" title={t('changes.teardownWhy', { file: mergedTeardown.file })}
                      ><input type="checkbox" bind:checked={mergedRunTeardown} />
                      {mergedTeardown.trusted ? t('sidebar.teardownRun') : t('sidebar.teardownTrust')} <code>{mergedTeardown.command}</code></label
                    >
                  {/if}
                  <div class="merged-ask-actions">
                    <button class="danger" disabled={mergedBusy || mergedChecking} onclick={() => removeMerged(p.id)}>{t('sidebar.remove')}</button>
                    <button disabled={mergedBusy} onclick={() => (mergedAsk = null)}>{t('sidebar.cancel')}</button>
                  </div>
                </div>
              {/if}
              {#if mergedNote?.projectId === p.id}
                <div class="merged-note" class:error={mergedNote.error}>{mergedNote.text}</div>
              {/if}
              {#each orphans as w (w.id)}
                <div class="orphan" title={t('sidebar.orphanTitle', { path: w.path, branch: w.branch, base: w.base })}>
                  <div class="line">
                    <span class="chip" title={w.branch}>{@render branchText(w.branch)}</span>
                    {#if removable(w)}
                      <span class="merged" title={t('sidebar.mergedTitle', { base: w.base })}>{t('sidebar.merged')}</span>
                    {:else if w.git}<span class="changes">{changesLabel(w.git)}{w.git.ahead ? ` ↑${w.git.ahead}` : ''}</span>{/if}
                  </div>
                  <div class="orphan-actions">
                    <button onclick={() => onOpenWorktree(w.id)}>{t('sidebar.viewChanges')}</button>
                    <button onclick={() => reopen(p.id, w)}>{t('sidebar.openShell')}</button>
                    <button class="danger" onclick={() => onOpenWorktree(w.id, true)}>{t('sidebar.remove')}</button>
                  </div>
                </div>
              {/each}
            </div>
          {/if}
        {/if}
      </section>
    {/each}
  </div>

  {#if plans.length || spent !== null || (usageOn && onRefreshUsage)}
    <div class="usage">
      <span class="used" title={spent !== null ? `${t('usage.totalCost', { cost: usd(spent) })}\n${t('usage.totalCostTitle')}` : ''}
        >{t('usage.used')}</span
      >
      {#each plans as p (p.agent)}
        {@const top = peak(p)}
        {#if top}
          <span
            class="plan {usageLevel(top.w.usedPct)}"
            role="img"
            aria-label={`${agentLabel(p.agent)} ${pct(top.w.usedPct)}`}
            title={planTitle(p.agent, p.fiveHour, p.weekly)}
          >
            <AgentIcon agent={p.agent} />
            <b>{Math.round(Math.min(Math.max(top.w.usedPct, 0), 100))}</b><small>%</small>
          </span>
        {/if}
      {/each}
      {#if onRefreshUsage}
        <button
          class="usage-refresh"
          class:busy={usageBusy}
          title={t('usage.refresh')}
          aria-label={t('usage.refresh')}
          disabled={usageBusy}
          onclick={refreshUsage}
          ><svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true"
            ><path
              d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3h-3"
              fill="none"
              stroke="currentColor"
              stroke-width="1.4"
              stroke-linecap="round"
              stroke-linejoin="round"
            /></svg
          ></button
        >
      {/if}
    </div>
  {/if}
  <div class="footer">
    <button class="add-project" onclick={onAddProject}>{t('sidebar.addProject')}</button>
    <button
      class="gear"
      title={t('sidebar.history', { key: IS_MAC ? '⌘⇧F' : 'Ctrl+Shift+H' })}
      aria-label={t('sidebar.historyLabel')}
      onclick={onOpenHistory}
      ><svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true"
        ><circle cx="8" cy="8" r="6.2" fill="none" stroke="currentColor" stroke-width="1.4" /><path
          d="M8 4.6V8l2.4 1.5"
          fill="none"
          stroke="currentColor"
          stroke-width="1.4"
          stroke-linecap="round"
        /></svg
      ></button
    >
    <button class="gear" title={t('sidebar.settings')} aria-label={t('sidebar.settingsLabel')} onclick={onOpenSettings}>⚙</button>
  </div>
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    class="resizer"
    title={t('sidebar.resizeHint')}
    onpointerdown={resizeStart}
    onpointermove={resizeMove}
    onpointerup={resizeEnd}
    onpointercancel={resizeEnd}
    ondblclick={resizeReset}
  ></div>
</aside>

<style>
  .sidebar {
    position: relative;
    display: flex;
    flex-direction: column;
    background: var(--sidebar-bg);
    border-right: 1px solid var(--border);
    user-select: none;
  }
  .titlebar {
    height: 38px;
    flex: none;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    padding: 0 12px 0 80px; /* room for the traffic lights */
  }
  .brand {
    font-size: 11px;
    letter-spacing: 0.08em;
    color: var(--muted);
    text-transform: lowercase;
  }
  /* The overview row: lined up with the project rows below (its icon in
   * the chevrons' column). */
  .nav {
    flex: none;
    padding: 2px 6px 6px;
    border-bottom: 1px solid var(--border);
  }
  .overview {
    display: flex;
    align-items: center;
    gap: 4px;
    width: 100%;
    height: 28px;
    padding: 0 6px 0 4px;
    border-radius: 6px;
    color: var(--fg-dim);
    text-align: left;
  }
  .overview:hover {
    background: var(--hover);
    color: var(--fg);
  }
  .overview.active {
    background: var(--accent-bg);
    color: var(--fg);
  }
  .overview-icon {
    width: 16px;
    display: flex;
    justify-content: center;
    color: var(--muted);
  }
  .overview:hover .overview-icon,
  .overview.active .overview-icon {
    color: var(--fg);
  }
  .overview-label {
    flex: 1;
    font-weight: 500;
  }
  .overview kbd {
    font: inherit;
    font-size: 11px;
    color: var(--muted);
  }
  .needs-count {
    min-width: 16px;
    padding: 0 5px;
    border-radius: 8px;
    font-size: 11px;
    font-weight: 600;
    text-align: center;
    color: var(--amber);
    background: color-mix(in srgb, var(--amber) 16%, transparent);
  }
  .stage {
    flex: none;
    padding: 0 5px;
    border-radius: 4px;
    font-size: 10.5px;
    white-space: nowrap;
    color: var(--fg-dim);
    background: var(--hover);
  }
  .stage:hover {
    text-decoration: underline;
  }
  .stage.st-failing {
    color: var(--red);
    background: color-mix(in srgb, var(--red) 12%, transparent);
  }
  .stage.st-review {
    color: var(--amber);
    background: color-mix(in srgb, var(--amber) 12%, transparent);
  }
  .stage.st-ready {
    color: var(--green);
    background: color-mix(in srgb, var(--green) 12%, transparent);
  }
  .stage.st-merged {
    color: var(--purple, var(--accent));
  }
  .projects {
    flex: 1;
    overflow-y: auto;
    /* Never sideways: overflow-y alone makes overflow-x auto too, and a
       row a bit too wide let a trackpad swipe slide the whole list. Rows
       fit instead (.sub shrinks its parts). */
    overflow-x: hidden;
    overscroll-behavior-x: none;
    padding: 4px 6px 8px;
  }
  /* Above the list: "Projects" and the collapse/expand-all button; stays
     in view while the list scrolls. */
  .projects-head {
    position: sticky;
    top: -4px;
    z-index: 2;
    display: flex;
    align-items: center;
    justify-content: space-between;
    height: 22px;
    margin: -4px -6px 2px;
    padding: 0 10px 0 12px;
    background: var(--sidebar-bg);
    font-size: 10px;
    letter-spacing: 0.08em;
    text-transform: uppercase;
    color: var(--muted);
  }
  .collapse-all {
    display: flex;
    padding: 3px;
    border-radius: 4px;
    color: var(--muted);
  }
  .collapse-all:hover {
    color: var(--fg);
    background: var(--hover);
  }
  /* Projects read as headers: a soft band, and a rule between projects. */
  .project + .project {
    position: relative;
    margin-top: 11px;
  }
  .project + .project::before {
    content: '';
    position: absolute;
    top: -6px;
    left: 4px;
    right: 4px;
    height: 1px;
    background: var(--border);
  }
  .project-row {
    position: relative;
    display: flex;
    align-items: center;
    gap: 4px;
    height: 30px;
    padding: 0 4px;
    border-radius: 6px;
    cursor: default;
    color: var(--fg-dim);
    font-weight: 600;
    font-size: 12px;
    background: color-mix(in srgb, var(--fg) 4%, transparent);
  }
  .project-row:hover {
    background: var(--hover);
  }
  /* Drag & drop: the dragged row fades and a line marks where it goes. */
  .dragging {
    opacity: 0.4;
  }
  .drop-before::before,
  .drop-after::after {
    content: '';
    position: absolute;
    left: 4px;
    right: 4px;
    height: 2px;
    border-radius: 1px;
    background: var(--blue);
    pointer-events: none;
  }
  .drop-before::before {
    top: -1px;
  }
  .drop-after::after {
    bottom: -1px;
  }
  .project.current > .project-row {
    color: var(--fg);
  }
  .chevron {
    width: 16px;
    color: var(--muted);
    font-size: 10px;
    transition: transform 0.12s;
  }
  .chevron.closed {
    transform: rotate(-90deg);
  }
  .badge-btn {
    display: flex;
    padding: 0;
    border-radius: 4px;
  }
  .badge-btn:focus-visible {
    outline: 2px solid var(--blue);
    outline-offset: 1px;
  }
  .project-name {
    flex: 1;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .count {
    color: var(--muted);
    font-weight: 400;
    font-size: 11px;
  }
  .row-actions {
    display: flex;
    gap: 2px;
  }
  .row-actions .icon:not(:last-child) {
    visibility: hidden;
  }
  .project-row:hover .row-actions .icon:not(:last-child) {
    visibility: visible;
  }
  .icon {
    width: 20px;
    height: 20px;
    border-radius: 4px;
    color: var(--muted);
    font-size: 15px;
    line-height: 1;
  }
  .icon :global(svg) {
    margin: auto;
  }
  .icon:hover {
    background: var(--hover-strong);
    color: var(--fg);
  }
  .menu {
    position: absolute;
    top: 28px;
    right: 4px;
    z-index: 10;
    min-width: 180px;
    padding: 4px;
    background: var(--menu-bg);
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    box-shadow: 0 8px 24px var(--shadow);
    font-weight: 400;
  }
  .menu-item {
    display: flex;
    justify-content: space-between;
    gap: 12px;
    width: 100%;
    padding: 6px 8px;
    border-radius: 5px;
    color: var(--fg);
    text-align: left;
  }
  .menu-item:hover {
    background: var(--accent-bg);
  }
  .menu-cmd {
    color: var(--muted);
    font-family: var(--mono);
    font-size: 11px;
  }
  .menu-empty {
    padding: 6px 8px;
    color: var(--muted);
  }
  /* A session hangs from its project: a line in the project's color under
     the chevron. */
  .sessions {
    list-style: none;
    margin: 2px 0 0 11px;
    padding: 0 0 0 1px;
    border-left: 1.5px solid color-mix(in srgb, var(--c, var(--border)) 45%, transparent);
  }
  .session {
    position: relative;
    display: flex;
    flex-direction: column;
    justify-content: center;
    min-height: 26px;
    padding: 2px 4px 2px 8px;
    border-radius: 6px;
    color: var(--fg-dim);
    cursor: default;
  }
  .line {
    display: flex;
    align-items: center;
    gap: 7px;
    height: 22px;
  }
  .sub {
    display: flex;
    align-items: center;
    gap: 5px;
    margin: -2px 0 2px 14px;
    font-size: 10.5px;
    color: var(--muted);
    min-width: 0;
    overflow: hidden;
  }
  /* Pushes what follows to the row's right edge. */
  .grow {
    flex: 1;
    min-width: 0;
  }
  .timer {
    flex: none;
    font-size: 10.5px;
    color: var(--muted);
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .timer.stalled {
    color: var(--amber);
    font-weight: 600;
  }
  .row-progress {
    margin: 0 0 2px 14px;
  }
  .session:hover {
    background: var(--hover);
  }
  .session.selected {
    background: var(--accent-bg);
    color: var(--fg);
  }
  /* Shown in another split pane. */
  .session.shown {
    box-shadow: inset 2px 0 0 color-mix(in srgb, var(--blue) 60%, transparent);
    color: var(--fg);
  }
  .rename {
    flex: 0 1 60%;
    min-width: 0;
    padding: 0 4px;
    font: inherit;
    color: var(--fg);
    background: var(--bg);
    border: 1px solid var(--blue);
    border-radius: 4px;
    outline: none;
  }
  /* Second line: the branch chip takes the room and shrinks first; the
     agent's mark keeps its own (the timer is on the first line). */
  .agent {
    flex: none;
    display: inline-flex;
    align-items: center;
    color: var(--muted);
  }
  .session-name {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .state {
    flex: none;
    font-size: 10.5px;
    color: var(--muted);
  }
  .state.waiting_input,
  .state.attention {
    color: var(--amber);
    font-weight: 600;
  }
  .state.attention.done {
    color: var(--green);
  }
  .state.attention.error {
    color: var(--red);
  }
  .session.needs {
    color: var(--fg);
    background: color-mix(in srgb, var(--amber) 9%, transparent);
    box-shadow: inset 2px 0 0 var(--amber);
  }
  .session.needs.selected {
    background: var(--accent-bg);
  }
  .attn-count {
    min-width: 16px;
    height: 16px;
    padding: 0 5px;
    border-radius: 8px;
    background: var(--amber);
    color: #1d1f24;
    font-size: 10.5px;
    font-weight: 700;
    line-height: 16px;
    text-align: center;
  }
  .state.exited.fail {
    color: var(--red);
  }
  .restored {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    margin: 6px 8px 2px;
    padding: 6px 8px;
    border-radius: 6px;
    background: color-mix(in srgb, var(--amber) 12%, transparent);
    font-size: 11.5px;
  }
  .restored-actions {
    display: flex;
    gap: 6px;
  }
  .restored button,
  .session .resume {
    font-size: 10.5px;
    padding: 1px 6px;
  }
  .restored.failed {
    background: color-mix(in srgb, var(--red) 10%, transparent);
  }
  .restored .danger {
    color: var(--red);
  }
  .dot.suspended {
    background: transparent;
    box-shadow: inset 0 0 0 1.5px var(--grey);
  }
  .kbd {
    font-size: 10px;
    color: var(--muted);
    opacity: 0.7;
  }
  .session .kill,
  .session .handoff {
    display: none;
  }
  .session:hover .kill,
  .session:hover .handoff {
    display: inline-block;
  }
  .session:hover .kbd {
    display: none;
  }
  .mail {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 3px;
    font-size: 11px;
    font-variant-numeric: tabular-nums;
    color: var(--muted);
  }
  .dot {
    flex: none;
    width: 7px;
    height: 7px;
    border-radius: 50%;
    background: var(--grey);
  }
  .dot.running {
    background: var(--blue);
    animation: pulse 1.2s ease-in-out infinite;
  }
  .dot.waiting_input {
    background: var(--amber);
    box-shadow: 0 0 6px var(--amber);
  }
  .dot.idle {
    background: var(--green);
  }
  .dot.attention {
    background: var(--amber);
    animation: attn 1.4s ease-in-out infinite;
  }
  .dot.attention.done {
    background: var(--green);
    animation: none;
    box-shadow: 0 0 6px var(--green);
  }
  .dot.attention.error {
    background: var(--red);
    animation: none;
    box-shadow: 0 0 6px var(--red);
  }
  @keyframes attn {
    0%,
    100% {
      box-shadow: 0 0 0 0 color-mix(in srgb, var(--amber) 70%, transparent);
    }
    50% {
      box-shadow: 0 0 0 4px color-mix(in srgb, var(--amber) 0%, transparent);
    }
  }
  .dot.exited {
    background: var(--grey);
  }
  .dot.exited.fail {
    background: var(--red);
  }
  @keyframes pulse {
    0%,
    100% {
      opacity: 1;
      box-shadow: 0 0 0 0 rgba(97, 175, 239, 0.6);
    }
    50% {
      opacity: 0.55;
      box-shadow: 0 0 0 3px rgba(97, 175, 239, 0);
    }
  }
  .no-sessions {
    padding: 4px 8px 6px;
    color: var(--muted);
    font-size: 11.5px;
  }
  .usage {
    flex: none;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px 12px;
    padding: 6px 12px;
    font-size: 12px;
    color: var(--muted);
  }
  .used {
    cursor: default;
  }
  .plan {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    color: var(--fg);
    cursor: default;
    font-variant-numeric: tabular-nums;
  }
  .plan b {
    font-weight: 600;
  }
  .plan small {
    margin-left: -4px;
    font-size: 9.5px;
    opacity: 0.8;
  }
  .plan.warn b,
  .plan.warn small {
    color: var(--amber);
  }
  .plan.high b,
  .plan.high small {
    color: var(--red);
  }
  .usage-refresh {
    display: inline-grid;
    place-items: center;
    width: 20px;
    height: 20px;
    padding: 0;
    border: 0;
    border-radius: 5px;
    background: none;
    color: var(--muted);
    cursor: pointer;
  }
  .usage-refresh:hover:not(:disabled) {
    color: var(--fg);
    background: var(--hover);
  }
  .usage-refresh.busy svg {
    animation: usage-spin 0.8s linear infinite;
  }
  @keyframes usage-spin {
    to {
      transform: rotate(360deg);
    }
  }
  .merged-ask.close-ask ul {
    font-size: 11px;
    font-family: inherit;
    color: inherit;
  }
  .close-state,
  .close-dirty {
    color: var(--muted);
  }
  .close-ask li.busy,
  .close-ask .close-dirty {
    color: var(--amber);
  }
  .close-note {
    color: var(--muted);
  }
  .merged-ask .teardown {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 4px;
    margin: 4px 0;
    font-size: 11px;
    color: var(--fg-dim);
  }
  .merged-ask .teardown code {
    word-break: break-all;
  }
  .merged-ask-actions .danger.strong {
    font-weight: 600;
  }
  .win.warn,
  .ctx.warn {
    color: var(--amber);
  }
  .win.high {
    color: var(--red);
    font-weight: 600;
  }
  /* Shrinks (with an ellipsis) before the timer does: its title has it all. */
  .ctx {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 10.5px;
    color: var(--muted);
    cursor: default;
  }
  .footer {
    flex: none;
    display: flex;
    gap: 6px;
    padding: 8px;
    border-top: 1px solid var(--border);
  }
  .gear {
    flex: none;
    width: 28px;
    height: 28px;
    border-radius: 6px;
    color: var(--muted);
    font-size: 15px;
  }
  .gear:hover {
    color: var(--fg);
    background: var(--hover);
  }
  /* As wide as the project row: wider would spill past the sidebar's
     left edge (and be clipped by its scroller). */
  .menu.wide {
    left: 0;
    right: 0;
    min-width: 0;
  }
  .spawn-form {
    display: flex;
    flex-direction: column;
    gap: 2px;
    padding: 2px;
  }
  .spawn-head {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 2px 2px 6px;
    color: var(--fg);
  }
  .back {
    font-size: 16px;
  }
  .opt {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 5px 6px;
    border-radius: 5px;
    color: var(--fg);
  }
  .opt:hover:not(.disabled) {
    background: var(--hover);
  }
  .opt.disabled {
    opacity: 0.5;
  }
  .opt input {
    margin-top: 2px;
    accent-color: var(--blue);
  }
  .opt span {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .opt b {
    font-weight: 500;
  }
  .opt em {
    font-style: normal;
    font-size: 11px;
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 200px;
  }
  .shared-hint {
    margin: 2px 6px 4px 28px;
    font-size: 11px;
    line-height: 1.35;
    color: var(--muted);
    max-width: 260px;
  }
  .shared-hint.warn {
    color: var(--amber);
  }
  .fld {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 3px 6px 3px 28px;
    font-size: 11.5px;
    color: var(--fg-dim);
  }
  .fld span {
    width: 34px;
  }
  .fld input,
  .fld select {
    flex: 1;
    min-width: 0;
    font: 11.5px var(--mono);
    color: var(--fg);
    background: var(--bg);
    border: 1px solid var(--border-strong);
    border-radius: 4px;
    padding: 3px 5px;
  }
  .spawn-actions {
    display: flex;
    justify-content: flex-end;
    padding: 6px 2px 2px;
  }
  .launch {
    padding: 4px 12px;
    border-radius: 5px;
    background: var(--accent-bg);
    color: var(--fg);
    border: 1px solid var(--border-strong);
  }
  .launch:hover {
    background: var(--hover-strong);
  }
  .chip {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 0 5px;
    border-radius: 8px;
    font: 10px var(--mono);
    line-height: 15px;
    color: var(--blue);
    background: color-mix(in srgb, var(--blue) 12%, transparent);
  }
  /* The project folder's own branch (not a worktree of the session's). */
  .chip {
    display: inline-flex;
  }
  .chip .bh {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .chip .bt {
    flex: none;
  }
  .chip.same {
    color: var(--fg-dim);
    background: color-mix(in srgb, var(--fg-dim) 10%, transparent);
  }
  .port {
    flex: none;
    padding: 0 4px;
    border-radius: 6px;
    font: 10px var(--mono);
    color: var(--teal);
    background: color-mix(in srgb, var(--teal) 12%, transparent);
  }
  .port:hover {
    background: color-mix(in srgb, var(--teal) 24%, transparent);
  }
  .browser {
    flex: none;
    padding: 0 3px;
    border-radius: 6px;
    font-size: 10px;
    line-height: 1.4;
  }
  .browser:hover {
    background: color-mix(in srgb, var(--blue) 18%, transparent);
  }
  li.child .session {
    margin-left: 14px;
    opacity: 0.75;
  }
  li.under .session {
    margin-left: 14px;
  }
  li.auto .session-name {
    color: var(--muted);
  }
  /* A session panal started: a magnifier (reviewer) or a wrench (fixer) in
     place of the dot, in the dot's color for its state. */
  .mark {
    flex: none;
    display: inline-flex;
    width: 11px;
    height: 11px;
    margin: 0 -2px;
    color: var(--grey);
  }
  .mark.running {
    color: var(--blue);
    animation: pulse 1.2s ease-in-out infinite;
  }
  .mark.idle,
  .mark.attention.done {
    color: var(--green);
  }
  .mark.waiting_input,
  .mark.attention {
    color: var(--amber);
  }
  .mark.attention.error,
  .mark.exited.fail {
    color: var(--red);
  }
  li.child .session-name {
    color: var(--muted);
  }
  .earlier-tag {
    flex: none;
    font-size: 10px;
    color: var(--muted);
  }
  .earlier {
    flex: none;
    max-width: 10em;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    padding: 0 4px;
    border-radius: 6px;
    font-size: 10px;
    color: var(--muted);
    border: 1px solid var(--border);
  }
  .earlier:hover,
  .earlier.open {
    color: var(--fg-dim);
    background: var(--hover);
  }
  .origin {
    flex: none;
    padding: 0 4px;
    border-radius: 4px;
    border: 1px solid var(--border);
    font-size: 9px;
    color: var(--muted);
  }
  .perm {
    flex: none;
    font-size: 10px;
    color: var(--amber);
  }
  .changes {
    flex: none;
    font: 10px var(--mono);
    color: var(--amber);
  }
  .orphans {
    margin: 2px 0 4px 10px;
    padding: 4px 0 2px;
    border-top: 1px dashed var(--border-strong);
  }
  .msg-mode {
    flex: none;
    font-size: 10px;
    padding: 0 4px;
    border-radius: 8px;
    color: var(--green);
    border: 1px solid color-mix(in srgb, var(--green) 45%, transparent);
    line-height: 14px;
  }
  .msg-mode.manual {
    color: var(--amber);
    border-color: color-mix(in srgb, var(--amber) 45%, transparent);
  }
  .msg-mode:hover {
    background: var(--hover-strong);
  }
  .prs-btn {
    flex: none;
    display: inline-flex;
    align-items: center;
    gap: 2px;
    font-size: 9.5px;
    line-height: 14px;
    padding: 0 3px;
    border-radius: 5px;
    color: var(--muted);
    opacity: 0.55;
  }
  .prs-btn:hover,
  .prs-btn.has {
    opacity: 1;
  }
  .prs-btn.has {
    color: var(--green);
  }
  .convo {
    flex: none;
    font-size: 11px;
    line-height: 14px;
    padding: 0 3px;
    border-radius: 5px;
    opacity: 0.6;
  }
  .convo:hover,
  .convo.waiting {
    opacity: 1;
  }
  .convo span {
    margin-left: 2px;
    font-size: 9.5px;
    color: var(--amber);
  }
  .msg-act {
    display: flex;
    gap: 4px;
    align-items: baseline;
    margin-top: 1px;
    font-size: 10.5px;
    color: var(--fg-dim);
    overflow: hidden;
    white-space: nowrap;
    animation: msg-in 0.25s ease-out;
  }
  .msg-dir {
    color: var(--muted);
  }
  .msg-peer {
    flex: none;
    font-weight: 600;
    color: var(--c);
  }
  .msg-held {
    flex: none;
    color: var(--amber);
  }
  .msg-text {
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .session.talking {
    box-shadow: inset 2px 0 0 var(--talk);
  }
  @keyframes msg-in {
    from {
      opacity: 0;
      transform: translateY(-2px);
    }
  }
  .orphans-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 6px;
    padding-right: 6px;
  }
  .remove-merged {
    font-size: 10.5px;
    color: var(--muted);
    white-space: nowrap;
  }
  .remove-merged:hover {
    color: var(--red);
    text-decoration: underline;
  }
  .merged-ask,
  .merged-note {
    margin: 2px 6px 4px 8px;
    padding: 6px 8px;
    border: 1px solid var(--border-strong);
    border-radius: 6px;
    font-size: 11px;
  }
  .merged-ask p {
    margin: 0 0 4px;
  }
  .merged-ask ul {
    margin: 0 0 6px;
    padding-left: 14px;
    font: 10.5px var(--mono);
    color: var(--muted);
  }
  .merged-ask-actions {
    display: flex;
    gap: 10px;
  }
  .merged-ask-actions button:hover {
    text-decoration: underline;
  }
  .merged-ask-actions .danger {
    color: var(--red);
  }
  .merged-note {
    color: var(--muted);
  }
  .merged-note.error {
    color: var(--red);
  }
  .merged {
    flex: none;
    font-size: 10px;
    color: var(--green);
  }
  .orphans-title {
    padding: 0 8px 2px;
    font-size: 10px;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--muted);
  }
  .orphan {
    padding: 2px 4px 4px 8px;
    border-radius: 6px;
  }
  .orphan:hover {
    background: var(--hover);
  }
  .orphan .line {
    height: 20px;
  }
  .orphan .chip {
    max-width: 150px;
  }
  .orphan-actions {
    display: flex;
    gap: 8px;
    font-size: 10.5px;
  }
  .orphan-actions button {
    color: var(--muted);
  }
  .orphan-actions button:hover {
    color: var(--fg);
    text-decoration: underline;
  }
  .orphan-actions .danger:hover {
    color: var(--red);
  }
  .menu-sep {
    height: 1px;
    margin: 4px 2px;
    background: var(--border-strong);
  }
  .menu-item.muted {
    color: var(--fg-dim);
  }
  .add-project {
    flex: 1;
    height: 28px;
    border-radius: 6px;
    color: var(--fg-dim);
    border: 1px dashed var(--border-strong);
  }
  .add-project:hover {
    color: var(--fg);
    background: var(--hover);
  }
  /* The right edge, dragged to resize the sidebar. */
  .resizer {
    position: absolute;
    top: 0;
    right: -4px;
    bottom: 0;
    width: 8px;
    cursor: col-resize;
    z-index: 5;
  }
</style>
