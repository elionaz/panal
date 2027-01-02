<script lang="ts">
  import { keyLabel } from './platform'
  import { onMount } from 'svelte'
  import ConfigImport from './ConfigImport.svelte'
  import { installCommand } from './install'
  import { needsHermesCheck } from './hermes'
  import { reviewAgents } from './forge'
  import ModelPicker from './ModelPicker.svelte'
  import type { ProjectPatch } from './badge'
  import {
    ALL_REVIEW_FIELDS,
    GENERAL,
    hasOwnReview,
    mergeGuards,
    ownValue,
    resolveReview,
    reviewDefaults,
    reviewPatch,
    type ReviewDefaults,
  } from './reviewcfg'
  import { BrowserOpenURL, ClipboardSetText } from '../../wailsjs/runtime/runtime'
  import {
    api,
    errorMessage,
    joinArgs,
    launchable,
    splitArgs,
    type InstructionTopic,
    type Instructions,
    type BrowserStatus,
    type HermesStatus,
    type Learning,
    type ProjectRoles,
    type Profile,
    type Project,
    type ProfileEntry,
    type ConfigBundle,
    type Settings,
    type UpdaterState,
  } from './api'
  import { langSetting, locale, setLangSetting, systemLang, t, th, type LangSetting } from './i18n.svelte'
  import { appearance, setAppearance, setTermPrefs, termPrefs, type Appearance } from './prefs.svelte'
  import { MAX_FONT_SIZE, MIN_FONT_SIZE, defaultPrefs, themeLabels, themeNames, themeOf, type TermPrefs } from './themes'
  import {
    blankTopic,
    byteLength,
    liveProjects,
    openSuggestions,
    receivers,
    type Load,
    type Suggestion,
  } from './instructions'
  import { availableUpdate, setAvailableUpdate, updateDownloading, updateNow } from './updates.svelte'

  interface Props {
    profiles: Profile[]
    onProfiles: (ps: Profile[]) => void
    /** For the Instructions tab (projectId: the one selected first). */
    projects?: Project[]
    projectId?: string | null
    /** Settings were saved (the app keeps git.default_mode). */
    onSettings?: (s: Settings) => void
    /** Install a catalog agent (the app opens a terminal session for it). */
    onInstall?: (profileId: string) => void
    onClose: () => void
    /** The tab it opens on (default: General, the first). */
    initialTab?: Tab
    /** Bumped on learning.changed: the learnings list reloads. */
    learnStamp?: number
  }

  type Tab = 'general' | 'appearance' | 'agents' | 'instructions' | 'notify' | 'git'

  let { profiles, onProfiles, onSettings, onInstall, onClose, projects = [], projectId = null, initialTab = 'general', learnStamp = 0 }: Props = $props()
  /** The agent whose install command is being confirmed. */
  let installAsk = $state<string | null>(null)

  type Mode = 'edit' | 'new' | 'variant'
  interface Form {
    id: string
    name: string
    extends: string
    cmd: string
    args: string
    env: string
    status: string
    setupHooks: string
    idle: string
    patterns: string
    enabled: boolean
  }

  // initialTab is only the tab it opens on.
  // svelte-ignore state_referenced_locally
  let tab = $state<Tab>(initialTab)
  let editing = $state<{ mode: Mode; form: Form } | null>(null)
  let formError = $state<string | null>(null)
  let listError = $state<string | null>(null)
  let confirmFor = $state<string | null>(null)
  let busy = $state(false)
  let scanning = $state(false)
  let dragId = $state<string | null>(null)
  let dropAt = $state<number | null>(null)

  /** The notification toggles, one per attention kind, in this order. */
  const KINDS = [
    { field: 'notifyOnApproval', key: 'approval' },
    { field: 'notifyOnQuestion', key: 'question' },
    { field: 'notifyOnDone', key: 'done' },
    { field: 'notifyOnError', key: 'error' },
    { field: 'notifyOnStall', key: 'stall' },
  ] as const
  const DETECTION_URL = 'https://github.com/elionaz/panal/blob/main/docs/attention-and-activity.md#where-the-signals-come-from'
  let notify = $state<Settings['notify'] | null>(null)
  /** macOS's permission for panal (re-read when the tab opens and when
   * the window comes back, e.g. from System Settings). */
  let perm = $state<{ state: string; detail?: string } | null>(null)
  let permBusy = $state(false)
  let testResult = $state<{ ok: boolean; text: string } | null>(null)
  async function loadPerm() {
    try {
      perm = await api.notificationStatus()
    } catch {
      perm = { state: 'unknown' }
    }
  }
  async function askPerm() {
    permBusy = true
    try {
      await api.requestNotifications()
    } finally {
      permBusy = false
      await loadPerm()
    }
  }
  async function sendTest() {
    testResult = null
    try {
      await api.testNotification('panal', t('settings.n.testBody'))
      testResult = { ok: true, text: t('settings.n.testSent') }
    } catch (e) {
      testResult = { ok: false, text: errorMessage(e) }
    }
    await loadPerm()
  }
  $effect(() => {
    if (tab !== 'notify') return
    void loadPerm()
    // Back from System Settings: show the new permission.
    const onFocus = () => void loadPerm()
    window.addEventListener('focus', onFocus)
    return () => window.removeEventListener('focus', onFocus)
  })
  /** activity.stall_seconds as typed (validated on save). */
  let stallSeconds = $state('')
  let savedNotify = $state<string>('')
  let notifyError = $state<string | null>(null)
  let notifySaved = $state(false)

  /** The Instructions tab: the topics, the one being edited and the
   * project whose sessions the preview shows. */
  let instr = $state<Instructions | null>(null)
  // svelte-ignore state_referenced_locally
  let previewPid = $state<string>(projectId ?? projects[0]?.id ?? '')
  /** Slug of the topic in the editor ('' for a new one). */
  let sel = $state<string | null>(null)
  let draft = $state<InstructionTopic | null>(null)
  let draftSome = $state(false)
  let draftSaved = $state('')
  let draftHint = $state<Suggestion['key'] | null>(null)
  let confirmDelete = $state(false)
  let instrError = $state<string | null>(null)
  let instrSaved = $state(false)
  let instrBusy = $state(false)
  const topics = $derived(instr?.topics ?? [])
  const projectIds = $derived(projects.map((p) => p.id))
  const instrWho = $derived(receivers(profiles, instr?.codexOwn ?? false))
  const instrMax = $derived(instr?.maxBytes ?? 16384)
  const composedBytes = $derived(byteLength(instr?.composed ?? ''))
  const suggestions = $derived(openSuggestions(topics, (sg) => t(`settings.i.sug.${sg.key}`)))
  const previewName = $derived(projects.find((p) => p.id === previewPid)?.name ?? '')
  const draftBytes = $derived(byteLength(draft?.body ?? ''))
  const draftDirty = $derived(draft != null && draftKey(draft, draftSome) !== draftSaved)

  /** The draft as it would be saved (scope "all" sends no projects). */
  function draftOut(d: InstructionTopic, some: boolean): InstructionTopic {
    return { ...d, title: d.title.trim(), description: (d.description ?? '').trim(), projects: some ? liveProjects(d, projectIds) : [] }
  }
  function draftKey(d: InstructionTopic, some: boolean): string {
    return JSON.stringify(draftOut(d, some))
  }
  function scopeLabel(tp: InstructionTopic): string {
    const ids = liveProjects(tp, projectIds)
    if (!tp.projects?.length) return t('settings.i.scopeAll')
    if (!ids.length) return t('settings.i.scopeNone')
    const names = ids.map((id) => projects.find((p) => p.id === id)?.name ?? id)
    return names.length <= 2 ? names.join(', ') : t('settings.i.scopeN', { n: names.length })
  }
  function kib(n: number): string {
    return n < 1024 ? `${n} B` : `${(n / 1024).toFixed(1)} KiB`
  }

  async function loadInstr(pid: string) {
    try {
      instr = await api.instructions(pid)
      instrError = null
    } catch (e) {
      instrError = errorMessage(e)
    }
  }
  function editTopic(tp: InstructionTopic, isNew = false, hint: Suggestion['key'] | null = null) {
    draft = { ...tp, description: tp.description ?? '', projects: [...(tp.projects ?? [])] }
    draftSome = (tp.projects?.length ?? 0) > 0
    draftSaved = isNew ? '' : draftKey(draft, draftSome)
    sel = isNew ? '' : tp.slug
    draftHint = hint
    confirmDelete = false
    instrSaved = false
    instrError = null
  }
  function newTopic(sg?: Suggestion) {
    if (!sg) return editTopic(blankTopic(), true)
    editTopic(blankTopic(t(`settings.i.sug.${sg.key}`), sg.load, t(`settings.i.sugDesc.${sg.key}`)), true, sg.key)
  }
  function toggleProject(id: string, on: boolean) {
    if (!draft) return
    const ids = (draft.projects ?? []).filter((x) => x !== id)
    draft.projects = on ? [...ids, id] : ids
  }
  async function instrCall(fn: () => Promise<Instructions>): Promise<Instructions | null> {
    instrBusy = true
    instrError = null
    try {
      const r = await fn()
      instr = r
      return r
    } catch (e) {
      instrError = errorMessage(e)
      return null
    } finally {
      instrBusy = false
    }
  }
  async function saveTopic() {
    if (!draft) return
    const before = new Set(topics.map((x) => x.slug))
    const out = draftOut(draft, draftSome)
    const r = await instrCall(() => api.saveInstruction(out, sel ?? '', previewPid))
    if (!r) return
    const saved = sel ? r.topics.find((x) => x.slug === sel) : r.topics.find((x) => !before.has(x.slug))
    if (saved) editTopic(saved)
    instrSaved = true
  }
  async function toggleTopic(tp: InstructionTopic) {
    const r = await instrCall(() => api.saveInstruction({ ...tp, enabled: !tp.enabled }, tp.slug, previewPid))
    const now = r?.topics.find((x) => x.slug === tp.slug)
    if (now && sel === tp.slug && draft) {
      draft.enabled = now.enabled
      draftSaved = draftKey(draft, draftSome)
    }
  }
  async function moveTopic(i: number, by: number) {
    const slugs = topics.map((x) => x.slug)
    const j = i + by
    if (j < 0 || j >= slugs.length) return
    ;[slugs[i], slugs[j]] = [slugs[j], slugs[i]]
    await instrCall(() => api.reorderInstructions(slugs, previewPid))
  }
  async function deleteTopic() {
    if (!sel) return
    const slug = sel
    if (await instrCall(() => api.deleteInstruction(slug, previewPid))) {
      draft = null
      sel = null
    }
  }
  function loadLabel(l: string): string {
    return l === 'on_demand' ? t('settings.i.loadDemand') : t('settings.i.loadAlways')
  }
  $effect(() => {
    if (tab !== 'instructions') return
    void loadInstr(previewPid)
  })

  /** git.* as edited in the Git tab. */
  let git = $state<Settings['git'] | null>(null)
  let savedGit = ''
  let gitError = $state<string | null>(null)
  let gitSaved = $state(false)
  const gitDirty = $derived(git != null && JSON.stringify(git) !== savedGit)

  const installedCount = $derived(profiles.filter((p) => p.installed).length)
  /** What ⌘N launches: the first enabled, installed, valid profile. */
  const firstId = $derived(launchable(profiles)[0]?.id)

  /** ui.language as selected (applied right away, then saved). */
  let language = $state<LangSetting>(langSetting())
  let languageError = $state<string | null>(null)

  async function saveLanguage(v: LangSetting) {
    const prev = langSetting()
    language = v
    setLangSetting(v)
    languageError = null
    try {
      const s = await api.saveSettings({ ui: { language: v } })
      setLangSetting(s.ui?.language)
      language = langSetting()
      onSettings?.(s)
    } catch (e) {
      setLangSetting(prev)
      language = prev
      languageError = errorMessage(e)
    }
  }
  /** sessions.restore (saved right away). */
  let restore = $state<'ask' | 'always' | 'never'>('ask')
  let restoreError = $state<string | null>(null)

  async function saveRestore(v: 'ask' | 'always' | 'never') {
    const prev = restore
    restore = v
    restoreError = null
    try {
      const s = await api.saveSettings({ sessions: { restore: v } })
      onSettings?.(s)
    } catch (e) {
      restore = prev
      restoreError = errorMessage(e)
    }
  }

  /** Messages between sessions (messages.enabled, messages.auto_deliver). */
  let messagesOn = $state(true)
  let autoDeliver = $state(false)
  let messagesError = $state<string | null>(null)
  /** ui.suggestCommands (saved right away). */
  let suggestOn = $state(true)
  let suggestError = $state<string | null>(null)
  async function saveSuggest(on: boolean) {
    const prev = suggestOn
    suggestOn = on
    suggestError = null
    try {
      onSettings?.(await api.saveSettings({ ui: { suggestCommands: on } }))
    } catch (e) {
      suggestOn = prev
      suggestError = errorMessage(e)
    }
  }

  async function saveMessages(on: boolean, auto: boolean) {
    const prev = { on: messagesOn, auto: autoDeliver }
    messagesOn = on
    autoDeliver = auto
    messagesError = null
    try {
      // The section is saved whole: send both fields.
      const s = await api.saveSettings({ messages: { enabled: on, autoDeliver: auto } })
      onSettings?.(s)
    } catch (e) {
      messagesOn = prev.on
      autoDeliver = prev.auto
      messagesError = errorMessage(e)
    }
  }

  /** The archive of ended sessions (history.*): saved whole, right away. */
  let historyCfg = $state<Settings['history'] | null>(null)
  let historyError = $state<string | null>(null)
  async function saveHistory(patch: Partial<Settings['history']>) {
    if (!historyCfg) return
    const prev = { ...historyCfg }
    historyCfg = { ...historyCfg, ...patch }
    historyError = null
    try {
      historyCfg = (await api.saveSettings({ history: historyCfg })).history
    } catch (e) {
      historyCfg = prev
      historyError = errorMessage(e)
    }
  }

  /** Claude Code's usage through panal's status line (usage.enabled), and
   * the context guard (usage.context_guard / context_threshold). */
  let usageOn = $state(true)
  let ctxGuard = $state('off')
  let ctxThreshold = $state(75)
  let usageError = $state<string | null>(null)
  const ctxThresholds = $derived([...new Set([50, 60, 70, 75, 80, 85, 90, ctxThreshold])].sort((a, b) => a - b))
  async function saveUsage(patch: { enabled?: boolean; contextGuard?: string; contextThreshold?: number }) {
    const prev = { enabled: usageOn, contextGuard: ctxGuard, contextThreshold: ctxThreshold }
    const next = { ...prev, ...patch }
    ;({ enabled: usageOn, contextGuard: ctxGuard, contextThreshold: ctxThreshold } = next)
    usageError = null
    try {
      const u = (await api.saveSettings({ usage: next })).usage
      usageOn = u?.enabled ?? next.enabled
      ctxGuard = u?.contextGuard || next.contextGuard
      ctxThreshold = u?.contextThreshold || next.contextThreshold
    } catch (e) {
      ;({ enabled: usageOn, contextGuard: ctxGuard, contextThreshold: ctxThreshold } = prev)
      usageError = errorMessage(e)
    }
  }

  /** Grok Bot: the skill it saves (once) to use panal through its CLI. */
  let grokSkill = $state<string | null>(null)
  let grokCopied = $state(false)
  async function copyGrokPrompt() {
    const g = await api.grokBot()
    await ClipboardSetText(g.prompt)
    grokCopied = true
    setTimeout(() => (grokCopied = false), 2500)
  }
  /** Projects where Grok Bot's launches start without asking. */
  let grokAutoError = $state('')
  async function setGrokAuto(id: string, on: boolean) {
    grokAutoError = ''
    try {
      await api.updateProject(id, { autoApproveBots: on })
    } catch (e) {
      grokAutoError = errorMessage(e)
    }
  }
  /** Each project's pull request reviewer (project.Review). */
  let reviewError = $state('')
  async function setReview(id: string, patch: ProjectPatch) {
    reviewError = ''
    try {
      await api.updateProject(id, patch)
    } catch (e) {
      reviewError = errorMessage(e)
    }
  }
  const reviewers = $derived(reviewAgents(profiles))
  /** What Require on GitHub said, per project. */
  let requireNote = $state<Record<string, string>>({})
  async function requireReview(id: string) {
    reviewError = ''
    try {
      const r = await api.requireReview(id)
      requireNote = { ...requireNote, [id]: t(r.added ? 'settings.reviewRequired' : 'settings.reviewRequiredAlready', { branch: r.branch }) }
    } catch (e) {
      reviewError = errorMessage(e)
    }
  }
  /** The reviewer's general settings (settings.yaml review:), which a
   * project follows field by field unless it sets its own. */
  let reviewDef = $state<ReviewDefaults>(reviewDefaults(null))
  const guards = $derived(mergeGuards(projects, reviewDef))
  const ROUNDS = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10]
  const LEARN_MODES = ['approve', 'auto', 'off']
  const FIX_MODES = ['off', 'ask', 'auto']
  async function saveReviewDefaults(patch: Partial<ReviewDefaults>) {
    reviewError = ''
    const prev = reviewDef
    reviewDef = { ...reviewDef, ...patch }
    try {
      // The section is saved whole.
      const s = await api.saveSettings({ review: reviewDef })
      reviewDef = reviewDefaults(s.review)
      onSettings?.(s)
    } catch (e) {
      reviewDef = prev
      reviewError = errorMessage(e)
    }
  }
  const onOffLabel = (on: boolean) => (on ? t('settings.reviewYes') : t('settings.reviewNo'))
  const agentLabel = (id: string) => (id ? (reviewers.find((a) => a.id === id)?.name ?? id) : t('settings.reviewSameAgent'))
  /** A reviewer agent whose model can be chosen. */
  const takesModel = (id: string) => !!id && !!profiles.find((p) => p.id === id)?.takesModel
  const learnLabel = (m: string) =>
    m === 'auto' ? t('settings.learnAuto') : m === 'off' ? t('settings.learnOff') : t('settings.learnApprove')
  const fixLabel = (m: string) => (m === 'auto' ? t('settings.fixAuto') : m === 'ask' ? t('settings.fixAsk') : t('settings.fixOff'))
  const fixAgentLabel = (id: string) => (id ? (reviewers.find((a) => a.id === id)?.name ?? id) : t('settings.fixSameAgent'))

  /** Lessons reviewers proposed (learning.*): pending ones to decide,
   * accepted ones (they make up each project's learnings topic). */
  let learnings = $state<Learning[]>([])
  let learnLoaded = $state(false)
  let editingLearning = $state<{ id: string; text: string } | null>(null)
  async function loadLearnings() {
    try {
      learnings = await api.learnings()
    } catch (e) {
      reviewError = errorMessage(e)
    }
  }
  /** Each project's roles (.panal.yaml, docs/roles.md): only the ones
   * that have some (or left some out). */
  let roleList = $state<ProjectRoles[]>([])
  let roleError = $state('')
  async function loadRoles() {
    const out: ProjectRoles[] = []
    for (const p of projects) {
      try {
        const r = await api.roles(p.id)
        if (r.roles.length || r.errors?.length) out.push(r)
      } catch {
        // a folder that is not a repository, or gone: no roles
      }
    }
    roleList = out
  }
  async function trustRoles(projectId: string) {
    roleError = ''
    try {
      const r = await api.roleTrust(projectId)
      roleList = roleList.map((x) => (x.projectId === projectId ? r : x))
    } catch (e) {
      roleError = errorMessage(e)
    }
  }
  let learnSeen = -1
  $effect(() => {
    if (tab === 'agents' && (!learnLoaded || learnStamp !== learnSeen)) {
      learnLoaded = true
      learnSeen = learnStamp
      void loadLearnings()
      void loadRoles()
    }
  })
  async function decideLearning(id: string, accept: boolean, text = '', remove = false) {
    reviewError = ''
    try {
      await api.learningDecide(id, accept, text, remove)
      editingLearning = null
    } catch (e) {
      reviewError = errorMessage(e)
    }
    await loadLearnings()
  }
  const projectName = (id: string) => projects.find((p) => p.id === id)?.name ?? id
  const shownLearnings = $derived(learnings.filter((l) => l.state !== 'rejected'))

  async function toggleGrokSkill() {
    grokSkill = grokSkill === null ? (await api.grokBot()).skill : null
  }

  /** Hermes Agent's hooks, in its own config.yaml (connected by the user). */
  let hermes = $state<HermesStatus | null>(null)
  /** status was asked once already (a failure is not retried by itself). */
  let hermesChecked = $state(false)
  let hermesAsk = $state(false)
  let hermesBusy = $state(false)
  let hermesError = $state<string | null>(null)
  async function hermesHooks(action: 'status' | 'connect' | 'disconnect') {
    hermesBusy = true
    hermesError = null
    try {
      hermes = await api.hermesHooks(action)
    } catch (e) {
      hermesError = errorMessage(e)
    } finally {
      hermesBusy = false
      hermesAsk = false
    }
  }
  $effect(() => {
    if (needsHermesCheck(tab, hermesChecked, profiles)) {
      hermesChecked = true
      void hermesHooks('status')
    }
  })

  /** panal's MCP server for agents (mcp.enabled). */
  let mcpOn = $state(true)
  let mcpError = $state<string | null>(null)
  async function saveMCP(enabled: boolean) {
    const prev = mcpOn
    mcpOn = enabled
    mcpError = null
    try {
      mcpOn = (await api.saveSettings({ mcp: { enabled } })).mcp?.enabled ?? enabled
    } catch (e) {
      mcpOn = prev
      mcpError = errorMessage(e)
    }
  }

  /** The agents' browser (browser.*): saved whole, right away. */
  let browserCfg = $state<Settings['browser'] | null>(null)
  let browserInfo = $state<BrowserStatus | null>(null)
  let browserError = $state<string | null>(null)
  async function loadBrowser() {
    try {
      browserInfo = await api.browserStatus()
    } catch {
      browserInfo = null
    }
  }
  async function saveBrowser(patch: Partial<Settings['browser']>) {
    if (!browserCfg) return
    const prev = { ...browserCfg }
    browserCfg = { ...browserCfg, ...patch }
    browserError = null
    try {
      const s = await api.saveSettings({ browser: browserCfg })
      browserCfg = s.browser
      onSettings?.(s)
      await loadBrowser()
    } catch (e) {
      browserCfg = prev
      browserError = errorMessage(e)
    }
  }
  $effect(() => {
    if (tab === 'general') void loadBrowser()
  })

  /** In-app updates (General tab). */
  let updater = $state<UpdaterState | null>(null)
  let updaterError = $state<string | null>(null)

  async function loadUpdater() {
    try {
      updater = await api.updaterState()
      if (updater.available) setAvailableUpdate(updater.available)
      // Settings opened while the updater is still starting: ask again.
      if (updater.reason === 'starting') setTimeout(loadUpdater, 500)
    } catch (e) {
      updaterError = errorMessage(e)
    }
  }

  async function setUpdater(fn: () => Promise<UpdaterState>) {
    updaterError = null
    try {
      updater = await fn()
    } catch (e) {
      updaterError = errorMessage(e)
    }
  }

  let checking = $state(false)
  async function checkNow() {
    updaterError = null
    checking = true
    try {
      await api.checkForUpdates()
    } catch (e) {
      updaterError = errorMessage(e)
    } finally {
      checking = false
    }
    // The check runs in Sparkle's window; refresh "last checked" later.
    setTimeout(() => void loadUpdater(), 3000)
  }

  async function installUpdate() {
    updaterError = null
    try {
      await updateNow()
    } catch (e) {
      updaterError = errorMessage(e)
    }
  }

  const updaterHintKey = $derived(
    updater?.reason === 'nokey' || updater?.reason === 'nobundle' || updater?.reason === 'unsupported'
      ? 'settings.updates.unavailable'
      : 'settings.updates.error',
  )

  /** Appearance tab: everything applies at once and is saved shortly after. */
  let appearanceError = $state<string | null>(null)
  let termError = $state<string | null>(null)
  let termSaved = $state(false)
  let termTimer: number | undefined
  /** terminal.font_family as typed (applied on change). */
  let fontFamily = $state(termPrefs().fontFamily)
  const term = $derived(termPrefs())
  const previewTheme = $derived(themeOf(term.theme).colors)

  async function saveAppearance(v: Appearance) {
    const prev = appearance()
    setAppearance(v)
    appearanceError = null
    try {
      const s = await api.saveSettings({ ui: { appearance: v } })
      setAppearance(s.ui?.appearance)
    } catch (e) {
      setAppearance(prev)
      appearanceError = errorMessage(e)
    }
  }

  function updateTerm(patch: Partial<TermPrefs>) {
    setTermPrefs({ ...termPrefs(), ...patch })
    fontFamily = termPrefs().fontFamily
    termSaved = false
    clearTimeout(termTimer)
    termTimer = window.setTimeout(saveTerm, 400)
  }

  async function saveTerm() {
    try {
      const s = await api.saveSettings({ terminal: termPrefs() })
      setTermPrefs(s.terminal)
      termError = null
      termSaved = true
    } catch (e) {
      termError = errorMessage(e)
    }
  }

  const notifyDirty = $derived(notify != null && JSON.stringify([notify, stallSeconds.trim()]) !== savedNotify)

  function sourceLabel(p: Profile): string {
    if (p.extends) return t('settings.source.variant', { id: p.extends })
    switch (p.source) {
      case 'catalog':
        return t('settings.source.catalog')
      case 'override':
        return t('settings.source.override')
      default:
        return t('settings.source.custom')
    }
  }

  function fromProfile(p: Profile): Form {
    return {
      id: p.id,
      name: p.name,
      extends: p.extends ?? '',
      cmd: p.cmd,
      args: joinArgs(p.args),
      env: Object.entries(p.env ?? {})
        .map(([k, v]) => `${k}=${v}`)
        .join('\n'),
      status: p.status || 'heuristic',
      setupHooks: p.setupHooks || 'none',
      idle: p.idleSeconds ? String(p.idleSeconds) : '',
      patterns: (p.attentionPatterns ?? []).join('\n'),
      enabled: p.enabled,
    }
  }

  function lines(s: string): string[] {
    return s
      .split('\n')
      .map((l) => l.trim())
      .filter((l) => l !== '')
  }

  function toEntry(f: Form): ProfileEntry {
    const env: Record<string, string> = {}
    for (const l of lines(f.env)) {
      const i = l.indexOf('=')
      if (i <= 0) throw new Error(t('settings.err.env', { line: l }))
      env[l.slice(0, i).trim()] = l.slice(i + 1)
    }
    let idle = 0
    if (f.idle.trim() !== '') {
      idle = Number(f.idle.replace(',', '.'))
      if (!Number.isFinite(idle) || idle <= 0) throw new Error(t('settings.err.idle'))
    }
    return {
      id: f.id.trim(),
      name: f.name.trim() || undefined,
      extends: f.extends || undefined,
      enabled: f.enabled,
      cmd: f.cmd.trim() || undefined,
      args: splitArgs(f.args),
      env,
      status: f.status,
      setupHooks: f.setupHooks,
      idleSeconds: idle || undefined,
      attentionPatterns: lines(f.patterns),
    }
  }

  function uniqueId(base: string): string {
    const taken = new Set(profiles.map((p) => p.id))
    for (let n = 2; ; n++) {
      const id = `${base}-${n}`
      if (!taken.has(id)) return id
    }
  }

  function startEdit(p: Profile) {
    confirmFor = null
    formError = null
    editing = { mode: 'edit', form: fromProfile(p) }
  }

  function startVariant(p: Profile) {
    confirmFor = null
    formError = null
    editing = {
      mode: 'variant',
      form: { ...fromProfile(p), id: uniqueId(p.id), name: t('settings.variantName', { name: p.name }), extends: p.id, enabled: true },
    }
  }

  function startNew() {
    confirmFor = null
    formError = null
    editing = {
      mode: 'new',
      form: {
        id: '',
        name: '',
        extends: '',
        cmd: '',
        args: '',
        env: '',
        status: 'heuristic',
        setupHooks: 'none',
        idle: '',
        patterns: '',
        enabled: true,
      },
    }
  }

  async function run(op: () => Promise<Profile[]>, onError: (msg: string) => void): Promise<boolean> {
    busy = true
    try {
      onProfiles(await op())
      return true
    } catch (e) {
      onError(errorMessage(e))
      return false
    } finally {
      busy = false
    }
  }

  async function submit(ev: SubmitEvent) {
    ev.preventDefault()
    if (!editing) return
    let entry: ProfileEntry
    try {
      entry = toEntry(editing.form)
    } catch (e) {
      formError = errorMessage(e)
      return
    }
    if (editing.mode !== 'edit' && profiles.some((p) => p.id === entry.id)) {
      formError = t('settings.err.exists', { id: entry.id })
      return
    }
    formError = null
    if (await run(() => api.saveProfile(entry), (m) => (formError = m))) editing = null
  }

  async function toggle(p: Profile) {
    listError = null
    let entry: ProfileEntry
    try {
      entry = toEntry({ ...fromProfile(p), enabled: !p.enabled })
    } catch (e) {
      listError = errorMessage(e)
      return
    }
    await run(() => api.saveProfile(entry), (m) => (listError = `${p.id}: ${m}`))
  }

  async function remove(p: Profile) {
    confirmFor = null
    listError = null
    if (editing?.form.id === p.id) editing = null
    await run(() => api.deleteProfile(p.id), (m) => (listError = `${p.id}: ${m}`))
  }

  async function reorder(ids: string[]) {
    listError = null
    await run(() => api.reorderProfiles(ids), (m) => (listError = m))
  }

  function move(i: number, delta: number) {
    const j = i + delta
    if (j < 0 || j >= profiles.length) return
    const ids = profiles.map((p) => p.id)
    ;[ids[i], ids[j]] = [ids[j], ids[i]]
    void reorder(ids)
  }

  function onDragStart(ev: DragEvent, id: string) {
    dragId = id
    ev.dataTransfer?.setData('text/plain', id)
    if (ev.dataTransfer) ev.dataTransfer.effectAllowed = 'move'
  }

  function onDragOver(ev: DragEvent, i: number) {
    if (!dragId) return
    ev.preventDefault()
    const el = ev.currentTarget as HTMLElement
    const r = el.getBoundingClientRect()
    dropAt = ev.clientY < r.top + r.height / 2 ? i : i + 1
  }

  function onDrop(ev: DragEvent) {
    ev.preventDefault()
    const from = profiles.findIndex((p) => p.id === dragId)
    const at = dropAt
    dragId = null
    dropAt = null
    if (from < 0 || at == null) return
    const ids = profiles.map((p) => p.id)
    const [id] = ids.splice(from, 1)
    ids.splice(at > from ? at - 1 : at, 0, id)
    if (ids.join() !== profiles.map((p) => p.id).join()) void reorder(ids)
  }

  function onDragEnd() {
    dragId = null
    dropAt = null
  }

  async function rescan() {
    scanning = true
    listError = null
    await run(() => api.rescanProfiles(), (m) => (listError = m))
    scanning = false
  }

  async function loadSettings() {
    try {
      const s = await api.getSettings()
      applySettings(s)
      notifyError = null
    } catch (e) {
      notifyError = errorMessage(e)
    }
  }

  function applySettings(s: Settings) {
    notify = {
      ...s.notify,
      notifyOnApproval: s.notify.notifyOnApproval ?? true,
      notifyOnQuestion: s.notify.notifyOnQuestion ?? true,
      notifyOnError: s.notify.notifyOnError ?? true,
      notifyOnStall: s.notify.notifyOnStall ?? true,
      fallback: s.notify.fallback === 'osascript' ? 'osascript' : 'none',
    }
    stallSeconds = String(s.activity?.stallSeconds ?? 180)
    savedNotify = JSON.stringify([notify, stallSeconds.trim()])
    git = {
      editor: s.git?.editor ?? '',
      worktreeDir: s.git?.worktreeDir ?? '',
      defaultMode: s.git?.defaultMode === 'same' ? 'same' : 'worktree',
    }
    savedGit = JSON.stringify(git)
    setLangSetting(s.ui?.language)
    language = langSetting()
    const r = s.sessions?.restore
    restore = r === 'always' || r === 'never' ? r : 'ask'
    messagesOn = s.messages?.enabled ?? true
    autoDeliver = s.messages?.autoDeliver ?? true
    suggestOn = s.ui?.suggestCommands ?? true
    browserCfg = s.browser ?? { enabled: true, headless: true, path: '' }
    mcpOn = s.mcp?.enabled ?? true
    usageOn = s.usage?.enabled ?? true
    ctxGuard = s.usage?.contextGuard || 'off'
    ctxThreshold = s.usage?.contextThreshold || 75
    historyCfg = s.history ?? { enabled: true, keep: 300 }
    reviewDef = reviewDefaults(s.review)
    setAppearance(s.ui?.appearance)
    setTermPrefs(s.terminal)
    fontFamily = termPrefs().fontFamily
  }

  async function saveGit() {
    if (!git) return
    gitSaved = false
    const dir = git.worktreeDir.trim()
    if (dir && !dir.startsWith('/') && !dir.startsWith('~/')) {
      gitError = t('settings.err.worktreeDir')
      return
    }
    try {
      const s = await api.saveSettings({ git: { editor: git.editor.trim(), worktreeDir: dir, defaultMode: git.defaultMode } })
      applySettings(s)
      onSettings?.(s)
      gitError = null
      gitSaved = true
    } catch (e) {
      gitError = errorMessage(e)
    }
  }

  async function saveNotify() {
    if (!notify) return
    notifySaved = false
    const secs = Number(stallSeconds.trim())
    if (stallSeconds.trim() === '' || !Number.isInteger(secs) || secs < 0) {
      notifyError = t('settings.err.stall')
      return
    }
    try {
      const s = await api.saveSettings({ notify: { ...notify }, activity: { stallSeconds: secs } })
      applySettings(s)
      notifyError = null
      notifySaved = true
    } catch (e) {
      notifyError = errorMessage(e)
    }
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key !== 'Escape') return
    e.preventDefault()
    if (confirmFor) confirmFor = null
    else if (editing) editing = null
    else onClose()
  }

  // Export / import of the configuration (docs/configuration.md).
  let cfgBundle = $state<ConfigBundle | null>(null)
  let cfgNote = $state<string | null>(null)
  let cfgError = $state<string | null>(null)
  async function exportConfig() {
    cfgError = cfgNote = null
    try {
      const file = await api.exportConfig()
      if (file) cfgNote = t('config.exported', { file })
    } catch (e) {
      cfgError = errorMessage(e)
    }
  }
  async function importConfig() {
    cfgError = cfgNote = null
    try {
      cfgBundle = await api.pickConfigFile()
    } catch (e) {
      cfgError = errorMessage(e)
    }
  }
  /** After an import: what this window shows comes from the files again. */
  async function configImported() {
    try {
      const s = await api.getSettings()
      applySettings(s)
      setLangSetting(s.ui?.language)
      language = langSetting()
      onSettings?.(s)
    } catch (e) {
      cfgError = errorMessage(e)
    }
    if (instr) void loadInstr(previewPid)
  }

  onMount(() => {
    void loadSettings()
    void loadUpdater()
  })
</script>

<svelte:window onkeydown={onKeydown} />

{#if cfgBundle}
  <ConfigImport
    bundle={cfgBundle}
    onClose={() => (cfgBundle = null)}
    onDone={() => void configImported()}
  />
{/if}

{#snippet editor(f: Form, mode: Mode)}
  <form class="editor" onsubmit={submit}>
    <div class="grid">
      {#if mode !== 'edit'}
        <label>
          <span>{t('settings.f.id')}</span>
          <!-- svelte-ignore a11y_autofocus -->
          <input class="mono" bind:value={f.id} placeholder={t('settings.f.idPlaceholder')} autofocus required spellcheck="false" />
        </label>
      {/if}
      <label>
        <span>{t('settings.f.name')}</span>
        <input bind:value={f.name} placeholder={f.id || t('settings.f.namePlaceholder')} />
      </label>
      {#if f.extends}
        <label>
          <span>{t('settings.f.variantOf')}</span>
          <input class="mono" value={f.extends} disabled />
        </label>
      {/if}
      <label>
        <span>{t('settings.f.cmd')}</span>
        <input class="mono" bind:value={f.cmd} placeholder={t('settings.f.cmdPlaceholder')} spellcheck="false" required={!f.extends} />
      </label>
      <label class="wide">
        <span>{t('settings.f.args')}</span>
        <input class="mono" bind:value={f.args} placeholder={t('settings.f.argsPlaceholder')} spellcheck="false" />
      </label>
      <label class="wide">
        <span>{t('settings.f.env')} <em>{t('settings.f.envHelp')}</em></span>
        <textarea class="mono" rows="2" bind:value={f.env} spellcheck="false"></textarea>
      </label>
      <label>
        <span>{t('settings.f.status')}</span>
        <select bind:value={f.status}>
          <option value="heuristic">{t('settings.f.statusHeuristic')}</option>
          <option value="hooks">{t('settings.f.statusHooks')}</option>
        </select>
      </label>
      <label>
        <span>{t('settings.f.hooks')}</span>
        <select bind:value={f.setupHooks}>
          <option value="none">{t('settings.f.hooksNone')}</option>
          <option value="claude">claude</option>
          <option value="codex">codex</option>
          <option value="gemini">gemini</option>
          <option value="opencode">opencode</option>
          <option value="cursor">cursor</option>
          <option value="hermes">hermes</option>
        </select>
      </label>
      <label>
        <span>{t('settings.f.idle')}</span>
        <input bind:value={f.idle} inputmode="decimal" placeholder={t('settings.f.idlePlaceholder')} />
      </label>
      <label class="wide">
        <span>{t('settings.f.patterns')} <em>{t('settings.f.patternsHelp')}</em></span>
        <textarea class="mono" rows="2" bind:value={f.patterns} spellcheck="false" placeholder={'\\(y/n\\)'}></textarea>
      </label>
    </div>
    {#if formError}<div class="error">{formError}</div>{/if}
    <div class="editor-actions">
      <button type="button" class="btn" onclick={() => (editing = null)}>{t('settings.cancel')}</button>
      <button type="submit" class="btn primary" disabled={busy}>
        {mode === 'edit' ? t('settings.save') : t('settings.create')}
      </button>
    </div>
  </form>
{/snippet}

<div class="settings">
  <header class="titlebar drag">
    <span class="title">{t('settings.title')}</span>
    <nav class="tabs">
      <button class:active={tab === 'general'} onclick={() => (tab = 'general')}>{t('settings.tab.general')}</button>
      <button class:active={tab === 'appearance'} onclick={() => (tab = 'appearance')}>{t('settings.tab.appearance')}</button>
      <button class:active={tab === 'agents'} onclick={() => (tab = 'agents')}>{t('settings.tab.agents')}</button>
      <button class:active={tab === 'instructions'} onclick={() => (tab = 'instructions')}>{t('settings.tab.instructions')}</button>
      <button class:active={tab === 'notify'} onclick={() => (tab = 'notify')}>{t('settings.tab.notify')}</button>
      <button class:active={tab === 'git'} onclick={() => (tab = 'git')}>{t('settings.tab.git')}</button>
    </nav>
    <button class="close" title={t('settings.close')} onclick={onClose}>×</button>
  </header>

  <div class="body">
    {#if tab === 'general'}
      <section class="pane narrow">
        <label class="field">
          <span>
            <b>{t('settings.language')}</b>
            <em>{t('settings.languageHelp')}</em>
          </span>
          <select
            class="lang"
            value={language}
            onchange={(e) => saveLanguage((e.currentTarget as HTMLSelectElement).value as LangSetting)}
          >
            <option value="auto">{t('settings.languageAuto', { lang: systemLang() === 'es' ? 'Español' : 'English' })}</option>
            <option value="en">English</option>
            <option value="es">Español</option>
          </select>
        </label>
        {#if languageError}<div class="error">{languageError}</div>{/if}
        <p class="hint">{@html th('settings.languageHint')}</p>
        <label class="field">
          <span>
            <b>{t('settings.restore')}</b>
            <em>{t('settings.restoreHelp')}</em>
          </span>
          <select
            class="lang"
            value={restore}
            onchange={(e) => saveRestore((e.currentTarget as HTMLSelectElement).value as 'ask' | 'always' | 'never')}
          >
            <option value="ask">{t('settings.restore.ask')}</option>
            <option value="always">{t('settings.restore.always')}</option>
            <option value="never">{t('settings.restore.never')}</option>
          </select>
        </label>
        {#if restoreError}<div class="error">{restoreError}</div>{/if}
        <label class="check">
          <input
            type="checkbox"
            checked={messagesOn}
            onchange={(e) => saveMessages((e.currentTarget as HTMLInputElement).checked, autoDeliver)}
          />
          <span>
            <b>{t('settings.messages')}</b>
            <em>{t('settings.messagesHelp')}</em>
          </span>
        </label>
        <label class="check" class:dim={!messagesOn}>
          <input
            type="checkbox"
            checked={autoDeliver}
            disabled={!messagesOn}
            onchange={(e) => saveMessages(messagesOn, (e.currentTarget as HTMLInputElement).checked)}
          />
          <span>
            <b>{t('settings.autoDeliver')}</b>
            <em>{t('settings.autoDeliverHelp')}</em>
          </span>
        </label>
        {#if messagesError}<div class="error">{messagesError}</div>{/if}
        <label class="check">
          <input type="checkbox" checked={suggestOn} onchange={(e) => void saveSuggest(e.currentTarget.checked)} />
          <span>
            <b>{t('settings.suggest')}</b>
            <em>{t('settings.suggestHelp')}</em>
          </span>
        </label>
        {#if suggestError}<div class="error">{suggestError}</div>{/if}
        <label class="check">
          <input type="checkbox" checked={mcpOn} onchange={(e) => void saveMCP(e.currentTarget.checked)} />
          <span>
            <b>{t('settings.mcp.enabled')}</b>
            <em>{@html th('settings.mcp.enabledHelp')}</em>
          </span>
        </label>
        {#if mcpError}<div class="error">{mcpError}</div>{/if}
        <label class="check">
          <input type="checkbox" checked={usageOn} onchange={(e) => void saveUsage({ enabled: e.currentTarget.checked })} />
          <span>
            <b>{t('settings.usage.enabled')}</b>
            <em>{@html th('settings.usage.enabledHelp')}</em>
          </span>
        </label>
        <label class="field">
          <span>
            <b>{t('settings.ctxGuard')}</b>
            <em>{t('settings.ctxGuardHelp')}</em>
          </span>
          <select class="lang" value={ctxGuard} disabled={!usageOn} onchange={(e) => void saveUsage({ contextGuard: e.currentTarget.value })}>
            <option value="off">{t('settings.ctxGuard.off')}</option>
            <option value="warn">{t('settings.ctxGuard.warn')}</option>
            <option value="compact">{t('settings.ctxGuard.compact')}</option>
          </select>
        </label>
        {#if ctxGuard !== 'off'}
          <label class="field">
            <span>
              <b>{t('settings.ctxThreshold')}</b>
              <em>{t('settings.ctxThresholdHelp')}</em>
            </span>
            <select
              class="lang"
              value={String(ctxThreshold)}
              disabled={!usageOn}
              onchange={(e) => void saveUsage({ contextThreshold: Number(e.currentTarget.value) })}
            >
              {#each ctxThresholds as n (n)}<option value={String(n)}>{n}%</option>{/each}
            </select>
          </label>
        {/if}
        {#if usageError}<div class="error">{usageError}</div>{/if}

        <h3 class="group">{t('settings.b.head')}</h3>
        {#if browserCfg}
          <label class="check">
            <input type="checkbox" checked={browserCfg.enabled} onchange={(e) => saveBrowser({ enabled: e.currentTarget.checked })} />
            <span>
              <b>{t('settings.b.enabled')}</b>
              <em>{@html th('settings.b.enabledHelp')}</em>
            </span>
          </label>
          <label class="check" class:dim={!browserCfg.enabled}>
            <input
              type="checkbox"
              checked={browserCfg.headless}
              disabled={!browserCfg.enabled}
              onchange={(e) => saveBrowser({ headless: e.currentTarget.checked })}
            />
            <span>
              <b>{t('settings.b.headless')}</b>
              <em>{t('settings.b.headlessHelp')}</em>
            </span>
          </label>
          {#if browserInfo && browserCfg.enabled}
            <div class="bstatus">
              <span class:ok={!!browserInfo.exe} class:bad={!browserInfo.exe}>
                {browserInfo.exe ? t('settings.b.found', { path: browserInfo.exe }) : t('settings.b.noChrome')}
              </span>
              <span class:ok={!!browserInfo.npx} class:bad={!browserInfo.npx}>
                {browserInfo.npx ? t('settings.b.npx', { mcp: browserInfo.mcp }) : t('settings.b.noNpx')}
              </span>
            </div>
          {/if}
        {/if}
        {#if browserError}<div class="error">{browserError}</div>{/if}

        <h3 class="group">{t('settings.h.head')}</h3>
        {#if historyCfg}
          <label class="check">
            <input type="checkbox" checked={historyCfg.enabled} onchange={(e) => saveHistory({ enabled: e.currentTarget.checked })} />
            <span>
              <b>{t('settings.h.enabled')}</b>
              <em>{t('settings.h.enabledHelp', { n: historyCfg.keep })}</em>
            </span>
          </label>
        {/if}
        {#if historyError}<div class="error">{historyError}</div>{/if}

        <h3 class="group">{t('settings.updates')}</h3>
        {#if updater}
          <div class="field">
            <span>
              <b>{t('settings.updates.version', { version: updater.version })}</b>
              <em>
                {updater.lastCheck
                  ? t('settings.updates.lastCheck', { when: new Date(updater.lastCheck).toLocaleString(locale()) })
                  : updater.enabled || updater.reason === 'manual'
                    ? t('settings.updates.neverChecked')
                    : ''}
              </em>
            </span>
            {#if updater.enabled || updater.reason === 'manual'}
              <button class="btn" disabled={!updater.canCheck || checking} onclick={checkNow}>
                {checking ? t('settings.updates.checking') : t('settings.updates.check')}
              </button>
            {/if}
          </div>
          {#if availableUpdate()}
            {@const u = availableUpdate()!}
            <div class="field">
              <span>
                <b>{t('settings.updates.available', { version: u.version })}</b>
                <em>
                  {u.ready ? t('settings.updates.availableReady') : t('settings.updates.availableHelp')}
                </em>
              </span>
              <button class="btn" disabled={updateDownloading()} onclick={installUpdate}>
                {updateDownloading()
                  ? t('banner.updateDownloadingButton')
                  : u.ready
                    ? t('banner.updateRestart')
                    : u.url
                      ? t('banner.download')
                      : t('banner.update')}
              </button>
            </div>
          {/if}
          {#if updater.enabled}
            <label class="check">
              <input
                type="checkbox"
                checked={updater.automaticChecks}
                onchange={(e) => {
                  const on = (e.currentTarget as HTMLInputElement).checked
                  void setUpdater(() => api.setAutomaticChecks(on))
                }}
              />
              <span>
                <b>{t('settings.updates.auto')}</b>
                <em>{t('settings.updates.autoHelp')}</em>
              </span>
            </label>
            <label class="check" class:dim={!updater.automaticChecks}>
              <input
                type="checkbox"
                checked={updater.automaticDownloads}
                disabled={!updater.automaticChecks}
                onchange={(e) => {
                  const on = (e.currentTarget as HTMLInputElement).checked
                  void setUpdater(() => api.setAutomaticDownloads(on))
                }}
              />
              <span>
                <b>{t('settings.updates.download')}</b>
                <em>{t('settings.updates.downloadHelp')}</em>
              </span>
            </label>
          {:else if updater.reason === 'manual'}
            <p class="hint updates">{t('settings.updates.manual')}</p>
          {:else if updater.reason !== 'starting'}
            <p class="hint updates">{@html th(updaterHintKey)}</p>
          {/if}
        {/if}
        {#if updaterError}<div class="error">{updaterError}</div>{/if}

        <h3 class="group">{t('config.head')}</h3>
        <div class="field">
          <span><em>{t('config.help')}</em></span>
          <span class="cfg-actions">
            <button class="btn" onclick={exportConfig}>{t('config.export')}</button>
            <button class="btn" onclick={importConfig}>{t('config.import')}</button>
          </span>
        </div>
        {#if cfgNote}<p class="hint">{cfgNote}</p>{/if}
        {#if cfgError}<div class="error">{cfgError}</div>{/if}

        <h3 class="group">{t('settings.about')}</h3>
        <p class="hint">
          {t('settings.about.by')}
          <button class="link" onclick={() => BrowserOpenURL('https://github.com/elionaz')}>@elionaz</button>
          ·
          <button class="link" onclick={() => BrowserOpenURL('https://github.com/elionaz/panal')}>github.com/elionaz/panal</button>
        </p>
      </section>
    {:else if tab === 'appearance'}
      <section class="pane narrow">
        <label class="field">
          <span>
            <b>{t('settings.a.appearance')}</b>
            <em>{t('settings.a.appearanceHelp')}</em>
          </span>
          <select
            class="lang"
            value={appearance()}
            onchange={(e) => saveAppearance((e.currentTarget as HTMLSelectElement).value as Appearance)}
          >
            <option value="system">{t('settings.a.system')}</option>
            <option value="dark">{t('settings.a.dark')}</option>
            <option value="light">{t('settings.a.light')}</option>
          </select>
        </label>
        {#if appearanceError}<div class="error">{appearanceError}</div>{/if}

        <div class="field col">
          <span><b>{t('settings.a.theme')}</b></span>
          <div class="themes" role="radiogroup" aria-label={t('settings.a.theme')}>
            {#each themeNames as name (name)}
              {@const c = themeOf(name).colors}
              <button
                class="theme"
                class:on={term.theme === name}
                role="radio"
                aria-checked={term.theme === name}
                style:background={c.background}
                style:color={c.foreground}
                onclick={() => updateTerm({ theme: name })}
              >
                <span class="theme-name">{themeLabels[name] ?? name}</span>
                <span class="swatches">
                  {#each [c.red, c.green, c.yellow, c.blue, c.magenta, c.cyan] as sw, i (i)}
                    <i style:background={sw}></i>
                  {/each}
                </span>
              </button>
            {/each}
          </div>
        </div>

        <label class="field">
          <span>
            <b>{t('settings.a.font')}</b>
            <em>{t('settings.a.fontHelp')}</em>
          </span>
          <input
            class="text mono"
            bind:value={fontFamily}
            placeholder={defaultPrefs.fontFamily}
            spellcheck="false"
            onchange={() => updateTerm({ fontFamily })}
          />
        </label>
        <div class="field">
          <span>
            <b>{t('settings.a.fontSize')}</b>
            <em>{@html th('settings.a.fontSizeHelp')}</em>
          </span>
          <span class="stepper">
            <button class="btn" disabled={term.fontSize <= MIN_FONT_SIZE} aria-label="−" onclick={() => updateTerm({ fontSize: term.fontSize - 1 })}>−</button>
            <span class="num-value">{term.fontSize}</span>
            <button class="btn" disabled={term.fontSize >= MAX_FONT_SIZE} aria-label="+" onclick={() => updateTerm({ fontSize: term.fontSize + 1 })}>+</button>
          </span>
        </div>
        <label class="field">
          <span>
            <b>{t('settings.a.lineHeight')}</b>
          </span>
          <span class="range">
            <input
              type="range"
              min="1"
              max="2"
              step="0.05"
              value={term.lineHeight}
              oninput={(e) => updateTerm({ lineHeight: Number((e.currentTarget as HTMLInputElement).value) })}
            />
            <span class="num-value">{term.lineHeight.toFixed(2)}</span>
          </span>
        </label>
        <div class="field">
          <span><b>{t('settings.a.cursor')}</b></span>
          <span class="radios inline">
            {#each ['block', 'bar', 'underline'] as const as c (c)}
              <label><input type="radio" name="cursor" checked={term.cursorStyle === c} onchange={() => updateTerm({ cursorStyle: c })} /> {t(`settings.a.cursor.${c}`)}</label>
            {/each}
          </span>
        </div>

        <div class="field col">
          <span><b>{t('settings.a.preview')}</b></span>
          <div
            class="preview"
            style:background={previewTheme.background}
            style:color={previewTheme.foreground}
            style:font-family={term.fontFamily}
            style:font-size="{term.fontSize}px"
            style:line-height={term.lineHeight}
          >
            <div><span style:color={previewTheme.green}>~/web</span> <span style:color={previewTheme.blue}>main</span> <span style:color={previewTheme.magenta}>❯</span> git status --short</div>
            <div><span style:color={previewTheme.yellow}>&nbsp;M</span> src/app.ts</div>
            <div><span style:color={previewTheme.red}>??</span> notes.md</div>
            <div><span style:color={previewTheme.cyan}>info</span> build finished in <span style:color={previewTheme.brightWhite}>1.2s</span> <span style:color={previewTheme.brightBlack}># ok</span></div>
            <div>
              <span style:color={previewTheme.magenta}>❯</span>
              <span
                class="cursor {term.cursorStyle}"
                style:--cursor={previewTheme.cursor}
                style:color={term.cursorStyle === 'block' ? previewTheme.cursorAccent : undefined}>&nbsp;</span
              >
            </div>
          </div>
        </div>

        <div class="editor-actions left">
          <button class="btn" onclick={() => updateTerm({ ...defaultPrefs })}>{t('settings.a.reset')}</button>
          {#if termSaved}<span class="saved">{t('settings.saved')}</span>{/if}
        </div>
        {#if termError}<div class="error">{termError}</div>{/if}
        <p class="hint">{@html th('settings.a.hint')}</p>
      </section>
    {:else if tab === 'agents'}
      <section class="pane">
        <div class="toolbar">
          <p class="hint">
            {@html th('settings.agentsHint', { installed: installedCount, total: profiles.length })}
          </p>
          <button class="btn" onclick={rescan} disabled={scanning}>{scanning ? t('settings.scanning') : t('settings.rescan')}</button>
          <button class="btn" onclick={startNew}>{t('settings.customAgent')}</button>
        </div>
        {#if listError}<div class="error">{listError}</div>{/if}

        {#if editing?.mode === 'new'}
          <div class="card editing">
            <div class="card-title">{t('settings.newAgent')}</div>
            {@render editor(editing.form, 'new')}
          </div>
        {/if}

        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <ul class="list" ondrop={onDrop} ondragover={(e) => dragId && e.preventDefault()}>
          {#each profiles as p, i (p.id)}
            <li
              class="row"
              class:off={!p.enabled || !p.installed}
              class:dragging={dragId === p.id}
              class:drop-before={dropAt === i && dragId !== p.id}
              class:drop-after={dropAt === i + 1 && i === profiles.length - 1}
              ondragover={(e) => onDragOver(e, i)}
            >
              <div class="row-main">
                <span
                  class="handle"
                  title={t('settings.drag')}
                  draggable="true"
                  role="button"
                  tabindex="-1"
                  ondragstart={(e) => onDragStart(e, p.id)}
                  ondragend={onDragEnd}>⋮⋮</span
                >
                <span class="order">
                  <button class="mini" title={t('settings.up')} disabled={i === 0 || busy} onclick={() => move(i, -1)}>▲</button>
                  <button class="mini" title={t('settings.down')} disabled={i === profiles.length - 1 || busy} onclick={() => move(i, 1)}
                    >▼</button
                  >
                </span>
                <div class="who">
                  <div class="name">
                    {p.name}
                    {#if p.id === firstId}<span class="tag first">{keyLabel('⌘N')}</span>{/if}
                    <span class="tag">{sourceLabel(p)}</span>
                  </div>
                  <div class="cmd" title={p.path ?? ''}>
                    <span class="id">{p.id}</span> · {p.cmd}{#if p.args?.length}&nbsp;{joinArgs(p.args)}{/if}
                  </div>
                </div>
                {#if p.error}
                  <span class="badge err" title={p.error}>{t('settings.badgeError')}</span>
                {:else if p.installed}
                  <span class="badge ok" title={p.path ?? ''}>{t('settings.installed')}</span>
                {:else}
                  <span class="badge missing">{t('settings.notFound')}</span>
                {/if}
                <button
                  class="switch"
                  class:on={p.enabled}
                  role="switch"
                  aria-checked={p.enabled}
                  aria-label={p.enabled ? t('settings.disable') : t('settings.enable')}
                  title={p.enabled ? t('settings.enabledTitle') : t('settings.disabledTitle')}
                  disabled={busy}
                  onclick={() => toggle(p)}><span></span></button
                >
                <span class="actions">
                  {#if confirmFor === p.id}
                    <span class="confirm">
                      {p.source === 'override' ? t('settings.confirmReset') : t('settings.confirmDelete')}
                      <button class="btn danger" onclick={() => remove(p)}>{t('settings.yes')}</button>
                      <button class="btn" onclick={() => (confirmFor = null)}>{t('settings.no')}</button>
                    </span>
                  {:else}
                    <button class="link" onclick={() => (editing?.form.id === p.id && editing.mode === 'edit' ? (editing = null) : startEdit(p))}
                      >{t('settings.edit')}</button
                    >
                    <button class="link" onclick={() => startVariant(p)}>{t('settings.duplicate')}</button>
                    {#if p.source === 'custom'}
                      <button class="link danger" onclick={() => (confirmFor = p.id)}>{t('settings.delete')}</button>
                    {:else if p.source === 'override'}
                      <button class="link" onclick={() => (confirmFor = p.id)}>{t('settings.reset')}</button>
                    {/if}
                  {/if}
                </span>
              </div>
              {#if p.error}
                <div class="row-note err">{p.error}</div>
              {:else if !p.installed}
                <div class="row-note">
                  {#if p.install}
                    {@const ic = installCommand(p.install)}
                    {#if installAsk === p.id}
                      <span class="install-ask">
                        {t('settings.installAsk')} <code>{ic.cmd}</code>
                        <button class="btn primary" onclick={() => ((installAsk = null), onInstall?.(p.id))}>{t('settings.installRun')}</button>
                        <button class="btn" onclick={() => (installAsk = null)}>{t('settings.cancel')}</button>
                      </span>
                    {:else}
                      {t('settings.install')} <code>{ic.cmd}</code>{#if ic.alt}<span class="alt">{t('settings.installOr', { alt: ic.alt })}</span>{/if}
                      {#if onInstall && p.source !== 'custom'}
                        <button class="btn" onclick={() => (installAsk = p.id)}>{t('settings.installButton')}</button>
                      {/if}
                    {/if}
                  {:else}{@html th('settings.notInPath', { cmd: p.cmd })}{/if}
                  {#if p.homepage}
                    <button class="link" onclick={() => BrowserOpenURL(p.homepage!)}>{t('settings.web')}</button>
                  {/if}
                </div>
              {:else if p.setupHooks === 'hermes' && (hermes || hermesError)}
                <div class="row-note">
                  {#if !hermes}
                    <span class="err">{hermesError}</span>
                    <button class="btn" disabled={hermesBusy} onclick={() => hermesHooks('status')}>{t('settings.hermesRetry')}</button>
                  {:else if hermesAsk}
                    <span class="install-ask">
                      {t('settings.hermesAsk', { path: hermes.configPath })}
                      <button class="btn primary" disabled={hermesBusy} onclick={() => hermesHooks('connect')}>{t('settings.hermesConnectRun')}</button>
                      <button class="btn" disabled={hermesBusy} onclick={() => (hermesAsk = false)}>{t('settings.cancel')}</button>
                    </span>
                  {:else if hermes.current}
                    {t('settings.hermesConnected')}
                    <button class="btn" disabled={hermesBusy} onclick={() => hermesHooks('disconnect')}>{t('settings.hermesDisconnect')}</button>
                  {:else if hermes.connected}
                    {t('settings.hermesStale')}
                    <button class="btn" disabled={hermesBusy} onclick={() => hermesHooks('connect')}>{t('settings.hermesUpdate')}</button>
                  {:else}
                    {t('settings.hermesOff')}
                    <button class="btn" disabled={hermesBusy} onclick={() => (hermesAsk = true)}>{t('settings.hermesConnect')}</button>
                  {/if}
                  {#if hermes && hermesError}<span class="err">{hermesError}</span>{/if}
                </div>
              {/if}
              {#if editing && editing.mode !== 'new' && (editing.mode === 'edit' ? editing.form.id === p.id : editing.form.extends === p.id)}
                <div class="card editing">
                  {#if editing.mode === 'variant'}<div class="card-title">{t('settings.newVariant', { name: p.name })}</div>{/if}
                  {@render editor(editing.form, editing.mode)}
                </div>
              {/if}
            </li>
          {/each}
        </ul>
        <p class="hint foot">
          {@html th('settings.agentsFoot')}
        </p>
        <div class="card grokbot">
          <div class="card-title">Grok Bot</div>
          <p class="hint">{t('settings.grokbotInfo')}</p>
          <p class="hint">{t('settings.grokbotHow')}</p>
          <div class="editor-actions left">
            <button class="btn primary" onclick={copyGrokPrompt}>{t('settings.grokbotCopy')}</button>
            <button class="btn" onclick={toggleGrokSkill}>{t(grokSkill === null ? 'settings.grokbotShow' : 'settings.grokbotHide')}</button>
            {#if grokCopied}<span class="saved">{t('settings.grokbotCopied')}</span>{/if}
          </div>
          {#if grokSkill !== null}<pre class="skill">{grokSkill}</pre>{/if}
          {#if projects.length}
            <div class="row grok-auto">
              <span>{t('settings.grokbotAuto')}</span>
              <span class="projects">
                {#each projects as p (p.id)}
                  <label>
                    <input
                      type="checkbox"
                      checked={!!p.autoApproveBots}
                      onchange={(e) => setGrokAuto(p.id, e.currentTarget.checked)}
                    />
                    {p.name}
                  </label>
                {/each}
              </span>
            </div>
            <p class="hint">{t('settings.grokbotAutoHint', { n: 3 })}</p>
            {#if grokAutoError}<div class="error">{grokAutoError}</div>{/if}
          {/if}
        </div>
        <div class="card reviewer">
          <div class="card-title">{t('settings.reviewTitle')}</div>
          <p class="hint">{t('settings.reviewInfo')}</p>
          <table class="review-table">
            <thead>
              <tr>
                <th>{t('settings.reviewProject')}</th>
                <th>{t('settings.reviewAuto')}</th>
                <th>{t('settings.reviewAgent')}</th>
                <th>{t('settings.reviewRounds')}</th>
                <th>{t('settings.reviewMerge')}</th>
                <th>{t('settings.reviewLearnings')}</th>
                <th title={t('settings.reviewFixTitle')}>{t('settings.reviewFix')}</th>
                <th>{t('settings.reviewFixAgent')}</th>
                <th title={t('settings.reviewBlockTitle')}>{t('settings.reviewBlock')}</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              <tr class="general">
                <td title={t('settings.reviewGeneralTitle')}>{t('settings.reviewGeneralRow')}</td>
                <td>
                  <input type="checkbox" aria-label={t('settings.reviewAuto')} checked={reviewDef.auto}
                    onchange={(e) => saveReviewDefaults({ auto: e.currentTarget.checked })} />
                </td>
                <td>
                  <select value={reviewDef.agent} onchange={(e) => saveReviewDefaults({ agent: e.currentTarget.value, model: '' })}>
                    <option value="">{t('settings.reviewSameAgent')}</option>
                    {#each reviewers as a (a.id)}<option value={a.id}>{a.name || a.id}</option>{/each}
                  </select>
                  {#if takesModel(reviewDef.agent)}
                    <ModelPicker profileId={reviewDef.agent} value={reviewDef.model} onChange={(m) => saveReviewDefaults({ model: m })} />
                  {/if}
                </td>
                <td>
                  <select value={String(reviewDef.rounds)} onchange={(e) => saveReviewDefaults({ rounds: Number(e.currentTarget.value) })}>
                    {#each ROUNDS as n (n)}<option value={String(n)}>{n}</option>{/each}
                  </select>
                </td>
                <td>
                  <input type="checkbox" aria-label={t('settings.reviewMerge')} checked={reviewDef.merge}
                    onchange={(e) => saveReviewDefaults({ merge: e.currentTarget.checked })} />
                </td>
                <td>
                  <select value={reviewDef.learnings} onchange={(e) => saveReviewDefaults({ learnings: e.currentTarget.value })}>
                    {#each LEARN_MODES as m (m)}<option value={m}>{learnLabel(m)}</option>{/each}
                  </select>
                </td>
                <td>
                  <select value={reviewDef.fix} onchange={(e) => saveReviewDefaults({ fix: e.currentTarget.value })}>
                    {#each FIX_MODES as m (m)}<option value={m}>{fixLabel(m)}</option>{/each}
                  </select>
                </td>
                <td>
                  <select value={reviewDef.fixAgent} onchange={(e) => saveReviewDefaults({ fixAgent: e.currentTarget.value })}>
                    <option value="">{t('settings.fixSameAgent')}</option>
                    {#each reviewers as a (a.id)}<option value={a.id}>{a.name || a.id}</option>{/each}
                  </select>
                </td>
                <td>
                  <input type="checkbox" aria-label={t('settings.reviewBlock')} checked={reviewDef.block}
                    onchange={(e) => saveReviewDefaults({ block: e.currentTarget.checked })} />
                </td>
                <td></td>
              </tr>
              {#each projects as p (p.id)}
                {@const eff = resolveReview(p.review, reviewDef)}
                <tr>
                  <td>{p.name}</td>
                  <td>
                    <select class:own={ownValue(p.review, 'auto') !== GENERAL} value={ownValue(p.review, 'auto')}
                      onchange={(e) => setReview(p.id, reviewPatch('auto', e.currentTarget.value))}>
                      <option value={GENERAL}>{t('settings.reviewGeneral', { v: onOffLabel(reviewDef.auto) })}</option>
                      <option value="on">{onOffLabel(true)}</option>
                      <option value="off">{onOffLabel(false)}</option>
                    </select>
                  </td>
                  <td>
                    <select class:own={ownValue(p.review, 'agent') !== GENERAL} value={ownValue(p.review, 'agent')}
                      onchange={(e) => setReview(p.id, reviewPatch('agent', e.currentTarget.value))}>
                      <option value={GENERAL}>{t('settings.reviewGeneral', { v: agentLabel(reviewDef.agent) })}</option>
                      <option value="">{t('settings.reviewSameAgent')}</option>
                      {#each reviewers as a (a.id)}<option value={a.id}>{a.name || a.id}</option>{/each}
                    </select>
                    {#if takesModel(eff.agent)}
                      <ModelPicker profileId={eff.agent} value={eff.model} onChange={(m) => setReview(p.id, reviewPatch('model', m))} />
                    {/if}
                  </td>
                  <td>
                    <select class:own={ownValue(p.review, 'rounds') !== GENERAL} value={ownValue(p.review, 'rounds')}
                      onchange={(e) => setReview(p.id, reviewPatch('rounds', e.currentTarget.value))}>
                      <option value={GENERAL}>{t('settings.reviewGeneral', { v: String(reviewDef.rounds) })}</option>
                      {#each ROUNDS as n (n)}<option value={String(n)}>{n}</option>{/each}
                    </select>
                  </td>
                  <td>
                    <select class:own={ownValue(p.review, 'merge') !== GENERAL} value={ownValue(p.review, 'merge')}
                      onchange={(e) => setReview(p.id, reviewPatch('merge', e.currentTarget.value))}>
                      <option value={GENERAL}>{t('settings.reviewGeneral', { v: onOffLabel(reviewDef.merge) })}</option>
                      <option value="on">{onOffLabel(true)}</option>
                      <option value="off">{onOffLabel(false)}</option>
                    </select>
                  </td>
                  <td>
                    <select class:own={ownValue(p.review, 'learnings') !== GENERAL} value={ownValue(p.review, 'learnings')}
                      onchange={(e) => setReview(p.id, reviewPatch('learnings', e.currentTarget.value))}>
                      <option value={GENERAL}>{t('settings.reviewGeneral', { v: learnLabel(reviewDef.learnings) })}</option>
                      {#each LEARN_MODES as m (m)}<option value={m}>{learnLabel(m)}</option>{/each}
                    </select>
                  </td>
                  <td>
                    <select class:own={ownValue(p.review, 'fix') !== GENERAL} value={ownValue(p.review, 'fix')}
                      onchange={(e) => setReview(p.id, reviewPatch('fix', e.currentTarget.value))}>
                      <option value={GENERAL}>{t('settings.reviewGeneral', { v: fixLabel(reviewDef.fix) })}</option>
                      {#each FIX_MODES as m (m)}<option value={m}>{fixLabel(m)}</option>{/each}
                    </select>
                  </td>
                  <td>
                    <select class:own={ownValue(p.review, 'fixAgent') !== GENERAL} value={ownValue(p.review, 'fixAgent')}
                      onchange={(e) => setReview(p.id, reviewPatch('fixAgent', e.currentTarget.value))}>
                      <option value={GENERAL}>{t('settings.reviewGeneral', { v: fixAgentLabel(reviewDef.fixAgent) })}</option>
                      <option value="">{t('settings.fixSameAgent')}</option>
                      {#each reviewers as a (a.id)}<option value={a.id}>{a.name || a.id}</option>{/each}
                    </select>
                  </td>
                  <td>
                    <select class:own={ownValue(p.review, 'block') !== GENERAL} value={ownValue(p.review, 'block')}
                      onchange={(e) => setReview(p.id, reviewPatch('block', e.currentTarget.value))}>
                      <option value={GENERAL}>{t('settings.reviewGeneral', { v: onOffLabel(reviewDef.block) })}</option>
                      <option value="on">{onOffLabel(true)}</option>
                      <option value="off">{onOffLabel(false)}</option>
                    </select>
                  </td>
                  <td>
                    {#if hasOwnReview(p.review)}
                      <button class="icon reset" title={t('settings.reviewReset')} aria-label={t('settings.reviewReset')}
                        onclick={() => setReview(p.id, { reviewReset: ALL_REVIEW_FIELDS })}>↺</button>
                    {:else}
                      <span class="eff" title={t('settings.reviewFollows')}>{eff.auto ? '●' : '○'}</span>
                    {/if}
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
            {#if guards.unguarded.length}
              <div class="guard warn">
                <p>{t('settings.reviewUnguarded', { names: guards.unguarded.map((p) => p.name).join(', ') })}</p>
                <div class="guard-actions">
                  {#each guards.unguarded as p (p.id)}
                    <button class="btn" onclick={() => setReview(p.id, reviewPatch('block', 'on'))}>{t('settings.reviewBlockOn', { name: p.name })}</button>
                  {/each}
                </div>
              </div>
            {/if}
            {#if guards.guarded.length}
              <div class="guard">
                <p class="hint">{t('settings.reviewRequireHelp')}</p>
                <div class="guard-actions">
                  {#each guards.guarded as p (p.id)}
                    <button class="btn" onclick={() => requireReview(p.id)}>{t('settings.reviewRequire', { name: p.name })}</button>
                    {#if requireNote[p.id]}<span class="hint">{requireNote[p.id]}</span>{/if}
                  {/each}
                </div>
              </div>
            {/if}
            <p class="hint">{t('settings.reviewHint')}</p>
            <p class="hint">{t('settings.learnHint')}</p>
            {#if shownLearnings.length}
              <div class="card-title learn-title">{t('settings.learnTitle')}</div>
              <ul class="learnings">
                {#each shownLearnings as l (l.id)}
                  <li class:pending={l.state === 'pending'}>
                    <span class="learn-meta"
                      >{projectName(l.projectId)}{l.number ? ` · #${l.number}` : ''}{l.role ? ` · ${t('settings.learnFromRole', { role: l.role })}` : ''}{l.topic
                        ? ` · ${l.topic}`
                        : ''}</span
                    >
                    {#if editingLearning?.id === l.id}
                      <input class="learn-edit" type="text" bind:value={editingLearning.text} />
                      <button class="btn primary" onclick={() => editingLearning && decideLearning(l.id, true, editingLearning.text)}>{t('settings.learnSave')}</button>
                      <button class="btn" onclick={() => (editingLearning = null)}>{t('settings.cancel')}</button>
                    {:else}
                      <span class="learn-text" title={l.dropped ? t('settings.learnDropped') : ''} class:dropped={l.dropped}>{l.text}</span>
                      {#if l.state === 'pending'}
                        <button class="btn primary" onclick={() => decideLearning(l.id, true)}>{t('settings.learnAccept')}</button>
                        <button class="btn" onclick={() => (editingLearning = { id: l.id, text: l.text })}>{t('settings.learnEdit')}</button>
                        <button class="btn" onclick={() => decideLearning(l.id, false)}>{t('settings.learnReject')}</button>
                      {:else}
                        <button class="btn" onclick={() => (editingLearning = { id: l.id, text: l.text })}>{t('settings.learnEdit')}</button>
                        <button class="btn" onclick={() => decideLearning(l.id, false, '', true)}>{t('settings.learnRemove')}</button>
                      {/if}
                    {/if}
                  </li>
                {/each}
              </ul>
            {/if}
            {#if reviewError}<div class="error">{reviewError}</div>{/if}
        </div>
        <div class="card roles">
          <div class="card-title">{t('settings.rolesTitle')}</div>
          <p class="hint">{t('settings.rolesInfo')}</p>
          {#each roleList as r (r.projectId)}
            <div class="role-project">
              <div class="role-head">
                <span class="role-name">{projectName(r.projectId)}</span>
                {#if r.trusted}
                  <span class="chip ok">{t('settings.rolesTrusted')}</span>
                {:else}
                  <span class="chip warn">{t('settings.rolesUntrusted')}</span>
                  <button class="btn primary" onclick={() => trustRoles(r.projectId)}>{t('settings.rolesTrust')}</button>
                {/if}
              </div>
              <table class="role-table">
                <tbody>
                  {#each r.roles as x (x.name)}
                    <tr title={x.task}>
                      <td class="mono">{x.name}</td>
                      <td>{x.on}</td>
                      <td>{x.agent || t('settings.rolesSessionAgent')}</td>
                      <td>{t('settings.rolesAttempts', { n: x.attempts })}</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
              {#each r.errors ?? [] as e (e)}<p class="hint warn-text">{t('settings.rolesLeftOut', { why: e })}</p>{/each}
              {#if r.runs.length}
                <ul class="role-runs">
                  {#each r.runs.slice(0, 5) as run (run.id)}
                    <li>
                      <span class="learn-meta">#{run.number} · {run.role} · {t(`settings.roleRun.${run.state}` as 'settings.roleRun.done')}</span>
                      <span class="role-sum">{run.summary || run.error || ''}</span>
                    </li>
                  {/each}
                </ul>
              {/if}
            </div>
          {:else}
            <p class="hint">{t('settings.rolesNone')}</p>
          {/each}
          {#if roleError}<div class="error">{roleError}</div>{/if}
        </div>
      </section>
    {:else if tab === 'notify'}
      <section class="pane narrow">
        {#if perm}
          <div class="perm">
            <div class="perm-line">
              <span class="perm-dot" class:ok={perm.state === 'authorized'} class:bad={perm.state === 'denied'}></span>
              <span>
                <b>{t('settings.n.perm')}</b>
                <em>{t(`settings.n.perm.${['authorized', 'denied', 'not-determined', 'off', 'unsupported'].includes(perm.state) ? perm.state : 'unknown'}` as 'settings.n.perm.unknown')}</em>
                {#if perm.detail && (perm.state === 'denied' || perm.state === 'unknown' || perm.state === 'not-determined')}<em class="perm-detail">{perm.detail}</em>{/if}
              </span>
            </div>
            <div class="editor-actions left">
              {#if perm.state === 'not-determined' || perm.state === 'unknown'}
                <button class="btn primary" disabled={permBusy} onclick={askPerm}>{t('settings.n.permAsk')}</button>
              {/if}
              {#if perm.state !== 'off' && perm.state !== 'unsupported'}
                <button class="btn" onclick={() => void api.openNotificationSettings()}>{t('settings.n.permOpen')}</button>
                <button class="btn" onclick={sendTest}>{t('settings.n.test')}</button>
              {/if}
              {#if testResult}<span class={testResult.ok ? 'saved' : 'perm-err'}>{testResult.text}</span>{/if}
            </div>
          </div>
        {/if}
        {#if notify}
          <label class="check">
            <input type="checkbox" bind:checked={notify.enabled} />
            <span>
              <b>{t('settings.n.enabled')}</b>
              <em>{t('settings.n.enabledHelp')}</em>
            </span>
          </label>
          <label class="check" class:dim={!notify.enabled}>
            <input type="checkbox" bind:checked={notify.sound} disabled={!notify.enabled} />
            <span>
              <b>{t('settings.n.sound')}</b>
              <em>{t('settings.n.soundHelp')}</em>
            </span>
          </label>
          <div class="kinds" class:dim={!notify.enabled}>
            <div class="kinds-head">
              <b>{t('settings.n.kinds')}</b>
              <button class="link" onclick={() => BrowserOpenURL(DETECTION_URL)}>{t('settings.n.howDetected')}</button>
            </div>
            {#each KINDS as k (k.field)}
              <label class="check">
                <input type="checkbox" bind:checked={notify[k.field]} disabled={!notify.enabled} />
                <span>
                  <b>{t(`settings.n.kind.${k.key}`)}</b>
                  <em>{t(`settings.n.kind.${k.key}Help`)}</em>
                </span>
              </label>
            {/each}
          </div>
          <label class="check" class:dim={!notify.enabled}>
            <input
              type="checkbox"
              checked={notify.fallback === 'osascript'}
              onchange={(e) => {
                if (notify) notify.fallback = e.currentTarget.checked ? 'osascript' : 'none'
              }}
              disabled={!notify.enabled}
            />
            <span>
              <b>{t('settings.n.fallback')}</b>
              <em>{t('settings.n.fallbackHelp')}</em>
            </span>
          </label>
          <label class="field">
            <span>
              <b>{t('settings.n.stallSeconds')}</b>
              <em>{t('settings.n.stallSecondsHelp')}</em>
            </span>
            <input class="num" bind:value={stallSeconds} inputmode="numeric" placeholder="180" />
          </label>
          <div class="editor-actions left">
            <button class="btn primary" disabled={!notifyDirty} onclick={saveNotify}>{t('settings.save')}</button>
            {#if notifySaved && !notifyDirty}<span class="saved">{t('settings.saved')}</span>{/if}
          </div>
          <p class="hint">{@html th('settings.n.hint')}</p>
        {/if}
        {#if notifyError}
          <div class="error">{notifyError}</div>
          <button class="btn" onclick={loadSettings}>{t('settings.retry')}</button>
        {/if}
      </section>
    {:else if tab === 'instructions'}
      <section class="pane narrow">
        <p class="hint">{@html th('settings.i.intro')}</p>
        <div class="who">
          {#if instrWho.yes.length}
            <span><b>{t('settings.i.yes')}</b> {instrWho.yes.join(', ')}</span>
          {/if}
          {#if instrWho.no.length}
            <span><b>{t('settings.i.no')}</b> {instrWho.no.join(', ')} <em>{@html th('settings.i.noHelp')}</em></span>
          {/if}
        </div>
        {#if instr?.codexOwn}
          <div class="note">{@html th('settings.i.codexOwn')}</div>
        {/if}
        {#each instr?.errors ?? [] as e (e)}<div class="error">{e}</div>{/each}

        <h3 class="group">{t('settings.i.topics')}</h3>
        {#if topics.length}
          <ul class="topics">
            {#each topics as tp, i (tp.slug)}
              <li class:sel={sel === tp.slug} class:off={!tp.enabled}>
                <input
                  type="checkbox"
                  checked={tp.enabled}
                  title={t('settings.i.enabled')}
                  disabled={instrBusy || (sel === tp.slug && draftDirty)}
                  onchange={() => toggleTopic(tp)}
                />
                <button class="topic" onclick={() => editTopic(tp)} disabled={draftDirty && sel !== tp.slug}>
                  <b>{tp.title}</b>
                  <span class="chips">
                    <span class="chip" class:demand={tp.load === 'on_demand'}>{loadLabel(tp.load)}</span>
                    <span class="chip">{scopeLabel(tp)}</span>
                    <em>{kib(byteLength(tp.body))}</em>
                  </span>
                </button>
                <span class="moves">
                  <button class="icon" title={t('settings.i.up')} disabled={instrBusy || i === 0} onclick={() => moveTopic(i, -1)}>↑</button>
                  <button class="icon" title={t('settings.i.down')} disabled={instrBusy || i === topics.length - 1} onclick={() => moveTopic(i, 1)}>↓</button>
                </span>
              </li>
            {/each}
          </ul>
        {:else}
          <p class="hint">{t('settings.i.empty')}</p>
        {/if}
        <div class="editor-actions left wrap">
          <button class="btn" disabled={draftDirty} onclick={() => newTopic()}>{t('settings.i.new')}</button>
          {#each suggestions as sg (sg.key)}
            <button class="btn sug" disabled={draftDirty} onclick={() => newTopic(sg)}>+ {t(`settings.i.sug.${sg.key}`)}</button>
          {/each}
        </div>

        {#if draft}
          <form
            class="topic-editor"
            onsubmit={(e) => {
              e.preventDefault()
              void saveTopic()
            }}
          >
            <label class="row">
              <span>{t('settings.i.title')}</span>
              <input bind:value={draft.title} maxlength="80" placeholder={t('settings.i.titlePlaceholder')} />
            </label>
            <label class="row">
              <span>{t('settings.i.description')} <em>{t('settings.i.descriptionHelp')}</em></span>
              <input bind:value={draft.description} maxlength="200" placeholder={t('settings.i.descriptionPlaceholder')} />
            </label>
            <div class="row">
              <span>{t('settings.i.load')}</span>
              <span class="radios col">
                {#each ['always', 'on_demand'] as Load[] as l (l)}
                  <label>
                    <input type="radio" bind:group={draft.load} value={l} />
                    <span class="opt">
                      <b>{loadLabel(l)}</b>
                      <em>{t(l === 'always' ? 'settings.i.loadAlwaysHelp' : 'settings.i.loadDemandHelp')}</em>
                    </span>
                  </label>
                {/each}
              </span>
            </div>
            <div class="row">
              <span>{t('settings.i.scope')}</span>
              <span class="radios col">
                <label><input type="radio" bind:group={draftSome} value={false} /> {t('settings.i.scopeAll')}</label>
                <label><input type="radio" bind:group={draftSome} value={true} disabled={!projects.length} /> {t('settings.i.scopeSome')}</label>
                {#if draftSome}
                  <span class="projects">
                    {#each projects as p (p.id)}
                      <label>
                        <input
                          type="checkbox"
                          checked={draft.projects?.includes(p.id)}
                          onchange={(e) => toggleProject(p.id, e.currentTarget.checked)}
                        />
                        {p.name}
                      </label>
                    {/each}
                  </span>
                {/if}
              </span>
            </div>
            <label class="row inline">
              <input type="checkbox" bind:checked={draft.enabled} />
              <span>{t('settings.i.enabled')}</span>
            </label>
            <textarea
              class="instr"
              rows="10"
              bind:value={draft.body}
              aria-label={t('settings.i.body')}
              placeholder={t(draftHint ? `settings.i.ph.${draftHint}` : 'settings.i.ph')}
            ></textarea>
            <div class="editor-actions left">
              <button
                type="submit"
                class="btn primary"
                disabled={instrBusy || !draftDirty || !draft.title.trim() || draftBytes > instrMax || (draftSome && !liveProjects(draft, projectIds).length)}
              >
                {sel ? t('settings.save') : t('settings.create')}
              </button>
              <button type="button" class="btn" onclick={() => ((draft = null), (sel = null))}>{t(draftDirty ? 'settings.cancel' : 'settings.i.close')}</button>
              {#if instrSaved && !draftDirty}<span class="saved">{t('settings.saved')}</span>{/if}
              <em class:perm-err={draftBytes > instrMax}>{kib(draftBytes)}{draftBytes > instrMax ? ' · ' + t('settings.i.tooLong', { max: kib(instrMax) }) : ''}</em>
              <span class="spacer"></span>
              {#if sel}
                {#if confirmDelete}
                  <span class="perm-err">{t('settings.i.deleteAsk')}</span>
                  <button type="button" class="btn danger" disabled={instrBusy} onclick={deleteTopic}>{t('settings.delete')}</button>
                  <button type="button" class="btn" onclick={() => (confirmDelete = false)}>{t('settings.cancel')}</button>
                {:else}
                  <button type="button" class="link danger" onclick={() => (confirmDelete = true)}>{t('settings.delete')}</button>
                {/if}
              {/if}
            </div>
          </form>
        {/if}

        <h3 class="group">{t('settings.i.previewHead')}</h3>
        {#if projects.length}
          <label class="row">
            <span>{t('settings.i.previewFor')}</span>
            <select bind:value={previewPid}>
              {#each projects as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
            </select>
          </label>
        {/if}
        {#if instr?.composed}
          <details class="preview">
            <summary>
              {t('settings.i.preview', { name: previewName })} · {kib(composedBytes)}
              {#if composedBytes > 8192}<span class="perm-err"> · {t('settings.i.big')}</span>{/if}
            </summary>
            <pre>{instr.composed}</pre>
          </details>
        {:else}
          <p class="hint">{t('settings.i.previewNone')}</p>
        {/if}
        <p class="hint foot">{@html th('settings.i.when', { dir: instr?.dir ?? '' })}</p>
        {#if instrError}<div class="error">{instrError}</div>{/if}
      </section>
    {:else}
      <section class="pane narrow">
        {#if git}
          <div class="check">
            <span>
              <b>{t('settings.g.mode')}</b>
              <em>{@html th('settings.g.modeHelp')}</em>
              <span class="radios">
                <label><input type="radio" bind:group={git.defaultMode} value="same" /> {t('settings.g.same')}</label>
                <label><input type="radio" bind:group={git.defaultMode} value="worktree" /> {t('settings.g.worktree')}</label>
              </span>
            </span>
          </div>
          <label class="field">
            <span>
              <b>{t('settings.g.editor')}</b>
              <em>{@html th('settings.g.editorHelp')}</em>
            </span>
            <input class="text" bind:value={git.editor} placeholder="code" spellcheck="false" />
          </label>
          <label class="field">
            <span>
              <b>{t('settings.g.dir')}</b>
              <em>{@html th('settings.g.dirHelp')}</em>
            </span>
            <input class="text" bind:value={git.worktreeDir} placeholder="~/.panal/worktrees" spellcheck="false" />
          </label>
          <div class="editor-actions left">
            <button class="btn primary" disabled={!gitDirty} onclick={saveGit}>{t('settings.save')}</button>
            {#if gitSaved && !gitDirty}<span class="saved">{t('settings.saved')}</span>{/if}
          </div>
          <p class="hint">{@html th('settings.g.hint')}</p>
        {/if}
        {#if gitError}
          <div class="error">{gitError}</div>
        {/if}
        {#if notifyError && !git}
          <div class="error">{notifyError}</div>
          <button class="btn" onclick={loadSettings}>{t('settings.retry')}</button>
        {/if}
      </section>
    {/if}
  </div>
</div>

<style>
  .settings {
    position: absolute;
    inset: 0;
    z-index: 20;
    display: flex;
    flex-direction: column;
    background: var(--bg);
  }
  .titlebar {
    height: 38px;
    flex: none;
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 0 8px 0 14px;
    border-bottom: 1px solid var(--border);
  }
  .title {
    font-weight: 600;
  }
  .tabs {
    display: flex;
    gap: 2px;
    flex: 1;
  }
  .tabs button {
    padding: 3px 10px;
    border-radius: 5px;
    color: var(--fg-dim);
  }
  .tabs button:hover {
    background: var(--hover);
  }
  .tabs button.active {
    background: var(--accent-bg);
    color: var(--fg);
  }
  .close {
    width: 24px;
    height: 24px;
    border-radius: 5px;
    color: var(--muted);
    font-size: 17px;
    line-height: 1;
  }
  .close:hover {
    background: var(--hover-strong);
    color: var(--fg);
  }
  .body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
  }
  .pane {
    max-width: 860px;
    margin: 0 auto;
    padding: 16px 20px 28px;
  }
  .pane.narrow {
    max-width: 560px;
  }
  .who {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin: 10px 0 0;
    font-size: 12px;
  }
  .who em {
    font-size: 12px;
  }
  .note {
    margin: 10px 0 0;
    padding: 6px 10px;
    border-radius: 6px;
    border: 1px solid var(--border-strong);
    font-size: 12px;
    color: var(--fg-dim);
  }
  textarea.instr {
    display: block;
    width: 100%;
    box-sizing: border-box;
    margin-top: 8px;
    font-family: var(--mono);
    font-size: 12px;
    line-height: 1.45;
  }
  .bstatus {
    display: flex;
    flex-direction: column;
    gap: 3px;
    padding: 8px 0 8px 23px;
    font-size: 11.5px;
    color: var(--fg-dim);
    border-bottom: 1px solid var(--border);
    user-select: text;
  }
  .bstatus .ok::before {
    content: '✓ ';
    color: var(--green);
  }
  .bstatus .bad::before {
    content: '✕ ';
    color: var(--red);
  }
  .topics {
    list-style: none;
    margin: 8px 0 0;
    padding: 0;
    border: 1px solid var(--border);
    border-radius: 6px;
  }
  .topics li {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 6px 8px;
    border-bottom: 1px solid var(--border);
  }
  .topics li:last-child {
    border-bottom: none;
  }
  .topics li.sel {
    background: color-mix(in srgb, var(--blue) 10%, transparent);
  }
  .topics li.off .topic b {
    color: var(--muted);
    text-decoration: line-through;
  }
  .topics input[type='checkbox'] {
    accent-color: var(--blue);
  }
  .topic {
    flex: 1;
    min-width: 0;
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 10px;
    text-align: left;
    font-size: 12.5px;
  }
  .topic b {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .chips {
    display: flex;
    gap: 6px;
    align-items: baseline;
    flex-shrink: 0;
  }
  .chips em {
    font-size: 11px;
  }
  .chip {
    font-size: 10.5px;
    padding: 1px 6px;
    border-radius: 8px;
    border: 1px solid var(--border-strong);
    color: var(--fg-dim);
    white-space: nowrap;
  }
  .chip.demand {
    border-color: color-mix(in srgb, var(--blue) 50%, transparent);
    color: var(--blue);
  }
  .moves {
    display: flex;
    gap: 2px;
  }
  .moves .icon {
    width: 20px;
    height: 20px;
    border-radius: 4px;
    color: var(--fg-dim);
  }
  .moves .icon:hover:not(:disabled) {
    background: var(--border);
  }
  .moves .icon:disabled {
    opacity: 0.3;
  }
  .editor-actions.wrap {
    flex-wrap: wrap;
  }
  .btn.sug {
    color: var(--fg-dim);
  }
  .topic-editor {
    margin-top: 14px;
    padding: 12px 14px;
    border: 1px solid var(--border-strong);
    border-radius: 8px;
  }
  .topic-editor .row,
  .pane > .row {
    display: grid;
    grid-template-columns: 130px 1fr;
    gap: 10px;
    align-items: baseline;
    padding: 6px 0;
    font-size: 12.5px;
  }
  .row > span:first-child {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .row em {
    font-size: 11.5px;
  }
  .row.inline {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .radios.col {
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .radios.col label {
    display: flex;
    gap: 6px;
    align-items: baseline;
  }
  .radios.col {
    flex-direction: column !important;
    gap: 6px !important;
    margin-top: 0;
  }
  .radios.col .opt {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }
  .projects {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 12px;
    padding-left: 20px;
  }
  .projects label {
    display: flex;
    gap: 4px;
    align-items: center;
  }
  .spacer {
    flex: 1;
  }
  .btn.danger {
    color: var(--danger-fg);
    border-color: var(--danger-border);
  }
  .preview {
    margin-top: 16px;
    font-size: 12px;
  }
  .preview summary {
    cursor: pointer;
    color: var(--fg-dim);
  }
  .preview pre {
    margin: 8px 0 0;
    padding: 8px 10px;
    max-height: 260px;
    overflow: auto;
    white-space: pre-wrap;
    border: 1px solid var(--border);
    border-radius: 6px;
    background: var(--bg);
    font-family: var(--mono);
    font-size: 11.5px;
    user-select: text;
  }
  .toolbar {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 12px;
  }
  .hint {
    flex: 1;
    margin: 0;
    color: var(--muted);
    font-size: 12px;
  }
  .hint.foot {
    margin-top: 12px;
  }
  .group {
    margin: 22px 0 2px;
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--muted);
  }
  .hint.updates {
    padding-top: 8px;
  }
  /* :global: also styles the markup of {@html th(...)} strings. */
  .settings :global(kbd),
  .settings :global(code) {
    font-family: var(--mono);
    font-size: 11px;
  }
  .settings :global(kbd) {
    padding: 0 4px;
    border: 1px solid var(--border-strong);
    border-radius: 4px;
  }
  .settings :global(code) {
    color: var(--fg-dim);
    user-select: text;
  }
  .btn {
    flex: none;
    padding: 4px 11px;
    border-radius: 6px;
    border: 1px solid var(--border-strong);
    color: var(--fg);
    background: var(--hover);
    white-space: nowrap;
  }
  .btn:hover:not(:disabled) {
    background: var(--hover-strong);
  }
  .btn:disabled {
    opacity: 0.45;
  }
  .btn.primary {
    background: var(--accent-bg);
    border-color: color-mix(in srgb, var(--blue) 40%, transparent);
  }
  .btn.primary:hover:not(:disabled) {
    background: color-mix(in srgb, var(--blue) 30%, var(--accent-bg));
  }
  .btn.danger {
    color: var(--red);
    border-color: color-mix(in srgb, var(--red) 40%, transparent);
  }
  .link {
    color: var(--blue);
    font-size: 12px;
  }
  .link:hover {
    text-decoration: underline;
  }
  .link.danger {
    color: var(--red);
  }
  .error {
    margin: 8px 0;
    padding: 6px 10px;
    border-radius: 6px;
    background: var(--danger-bg);
    color: var(--danger-fg);
    border: 1px solid var(--danger-border);
    font-size: 12px;
    user-select: text;
  }
  .list {
    list-style: none;
    margin: 0;
    padding: 0;
    border: 1px solid var(--border);
    border-radius: 8px;
    overflow: hidden;
  }
  .row {
    position: relative;
    border-top: 1px solid var(--border);
    background: var(--sidebar-bg);
  }
  .row:first-child {
    border-top: none;
  }
  .row.dragging {
    opacity: 0.4;
  }
  .row.drop-before::before,
  .row.drop-after::after {
    content: '';
    position: absolute;
    left: 0;
    right: 0;
    height: 2px;
    background: var(--blue);
  }
  .row.drop-before::before {
    top: -1px;
  }
  .row.drop-after::after {
    bottom: -1px;
  }
  /* Narrow windows: the actions wrap under the row instead of overlapping. */
  .row-main {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
    min-height: 48px;
    padding: 6px 12px 6px 6px;
  }
  .row.off .who {
    opacity: 0.55;
  }
  .handle {
    color: var(--muted);
    font-size: 11px;
    letter-spacing: -2px;
    cursor: grab;
    padding: 4px 2px;
  }
  .order {
    display: flex;
    flex-direction: column;
  }
  .mini {
    width: 16px;
    height: 13px;
    font-size: 8px;
    line-height: 1;
    color: var(--muted);
    border-radius: 3px;
  }
  .mini:hover:not(:disabled) {
    color: var(--fg);
    background: var(--hover-strong);
  }
  .mini:disabled {
    opacity: 0.25;
  }
  .who {
    flex: 1 1 160px;
    min-width: 0;
  }
  .name {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
    font-weight: 600;
  }
  .tag {
    padding: 0 6px;
    border-radius: 8px;
    font-size: 10.5px;
    font-weight: 400;
    color: var(--muted);
    border: 1px solid var(--border-strong);
  }
  .tag.first {
    color: var(--blue);
    border-color: color-mix(in srgb, var(--blue) 40%, transparent);
  }
  .cmd {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
    font-family: var(--mono);
    font-size: 11px;
  }
  .id {
    color: var(--fg-dim);
  }
  .badge {
    flex: none;
    padding: 1px 8px;
    border-radius: 10px;
    font-size: 11px;
  }
  .badge.ok {
    color: var(--green);
    background: color-mix(in srgb, var(--green) 10%, transparent);
    border: 1px solid color-mix(in srgb, var(--green) 30%, transparent);
  }
  .install-ask {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .alt {
    margin-left: 6px;
    color: var(--muted);
  }
  .badge.missing {
    color: var(--muted);
    border: 1px solid var(--border-strong);
  }
  .badge.err {
    color: var(--red);
    background: color-mix(in srgb, var(--red) 10%, transparent);
    border: 1px solid color-mix(in srgb, var(--red) 30%, transparent);
  }
  .switch {
    flex: none;
    position: relative;
    width: 30px;
    height: 17px;
    border-radius: 9px;
    background: var(--border-strong);
    transition: background 0.12s;
  }
  .switch span {
    position: absolute;
    top: 2px;
    left: 2px;
    width: 13px;
    height: 13px;
    border-radius: 50%;
    background: var(--fg-dim);
    transition: transform 0.12s;
  }
  .switch.on {
    background: color-mix(in srgb, var(--blue) 70%, var(--bg));
  }
  .switch.on span {
    transform: translateX(13px);
    background: #fff;
  }
  .switch:disabled {
    opacity: 0.6;
  }
  .actions {
    flex: none;
    display: flex;
    align-items: center;
    gap: 10px;
    min-width: 230px;
    margin-left: auto;
    justify-content: flex-end;
  }
  .confirm {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 12px;
    color: var(--fg-dim);
  }
  .row-note {
    padding: 0 12px 8px 60px;
    color: var(--muted);
    font-size: 11.5px;
  }
  .row-note.err,
  .row-note .err {
    color: var(--red);
  }
  .card {
    margin: 0 12px 12px 60px;
    padding: 12px;
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    background: var(--menu-bg);
  }
  .pane > .card {
    margin: 0 0 12px;
  }
  .grokbot {
    margin-top: 14px;
  }
  .grokbot .hint {
    margin: 0 0 8px;
  }
  .grok-auto {
    margin-top: 12px;
  }
  .reviewer {
    margin-top: 14px;
  }
  .reviewer .hint {
    margin: 8px 0;
  }
  .review-table {
    width: 100%;
    border-collapse: collapse;
    font-size: 12px;
  }
  .review-table th {
    text-align: left;
    font-weight: 500;
    color: var(--muted);
    padding: 4px 6px;
  }
  .review-table td {
    padding: 4px 6px;
    border-top: 1px solid var(--border);
  }
  .review-table tr.general td {
    font-weight: 600;
    border-bottom: 1px solid var(--border);
  }
  .review-table td > :global(.picker) {
    display: block;
    margin-top: 3px;
  }
  .review-table select.own {
    border-color: var(--accent);
  }
  .review-table .eff {
    color: var(--muted);
    font-size: 10px;
  }
  .learn-title {
    margin-top: 12px;
  }
  .guard {
    margin: 10px 0 4px;
  }
  .guard.warn {
    padding: 8px 10px;
    border-radius: 6px;
    color: var(--amber);
    background: color-mix(in srgb, var(--amber) 10%, transparent);
  }
  .guard p {
    margin: 0 0 6px;
  }
  .guard-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 6px;
  }
  .learnings {
    list-style: none;
    margin: 0;
    padding: 0;
    font-size: 12px;
  }
  .learnings li {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 5px 0;
    border-top: 1px solid var(--border);
  }
  .learnings li.pending .learn-text {
    font-weight: 500;
  }
  .role-project {
    margin-top: 10px;
  }
  .role-head {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 4px;
  }
  .role-name {
    font-weight: 600;
  }
  .chip.ok {
    border-color: color-mix(in srgb, var(--green) 50%, transparent);
    color: var(--green);
  }
  .chip.warn {
    border-color: color-mix(in srgb, var(--amber) 50%, transparent);
    color: var(--amber);
  }
  .role-table {
    border-collapse: collapse;
    font-size: 12px;
  }
  .role-table td {
    padding: 2px 12px 2px 0;
    color: var(--fg-dim);
  }
  .role-table td.mono {
    font-family: var(--mono, monospace);
    color: var(--fg);
  }
  .warn-text {
    color: var(--amber);
  }
  .role-runs {
    list-style: none;
    margin: 6px 0 0;
    padding: 0;
    font-size: 12px;
  }
  .role-runs li {
    display: flex;
    gap: 8px;
  }
  .role-sum {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .learn-meta {
    flex: none;
    color: var(--muted);
    font-size: 11px;
  }
  .learn-text {
    flex: 1;
    min-width: 0;
  }
  .learn-text.dropped {
    opacity: 0.55;
  }
  .learn-edit {
    flex: 1;
    min-width: 0;
  }
  .grok-auto .projects {
    padding-left: 0;
  }
  pre.skill {
    margin: 10px 0 0;
    padding: 8px 10px;
    max-height: 280px;
    overflow: auto;
    border-radius: 6px;
    background: var(--bg);
    border: 1px solid var(--border);
    font: 11px var(--mono);
    white-space: pre-wrap;
  }
  .card-title {
    margin-bottom: 8px;
    font-weight: 600;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(220px, 1fr));
    gap: 10px 12px;
  }
  .grid .wide {
    grid-column: 1 / -1;
  }
  .grid label {
    display: flex;
    flex-direction: column;
    gap: 3px;
    font-size: 11.5px;
    color: var(--fg-dim);
  }
  em {
    font-style: normal;
    color: var(--muted);
  }
  input:not([type='checkbox']),
  select,
  textarea {
    font: inherit;
    font-size: 12.5px;
    color: var(--fg);
    background: var(--bg);
    border: 1px solid var(--border-strong);
    border-radius: 5px;
    padding: 5px 7px;
    outline: none;
    resize: vertical;
  }
  input:focus,
  select:focus,
  textarea:focus {
    border-color: color-mix(in srgb, var(--blue) 60%, transparent);
  }
  input:disabled {
    color: var(--muted);
  }
  .mono {
    font-family: var(--mono);
    font-size: 12px;
  }
  .editor-actions {
    display: flex;
    justify-content: flex-end;
    align-items: center;
    gap: 8px;
    margin-top: 12px;
  }
  .editor-actions.left {
    justify-content: flex-start;
  }
  .saved {
    color: var(--green);
    font-size: 12px;
  }
  .check {
    display: flex;
    align-items: flex-start;
    gap: 10px;
    padding: 10px 0;
    border-bottom: 1px solid var(--border);
  }
  .check span {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .check em {
    font-size: 12px;
  }
  .kinds {
    padding: 10px 0 0;
  }
  .kinds-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 10px;
  }
  .kinds .check {
    padding-left: 14px;
  }
  .kinds.dim,
  .check.dim {
    opacity: 0.5;
  }
  .check input {
    margin-top: 3px;
    accent-color: var(--blue);
  }
  .field {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 10px 0 10px 23px;
    border-bottom: 1px solid var(--border);
  }
  .field span {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .field .cfg-actions {
    flex: none;
    flex-direction: row;
    gap: 6px;
  }
  .field em {
    font-size: 12px;
  }
  .field .num {
    width: 80px;
    flex: none;
    text-align: right;
  }
  .field .lang {
    flex: none;
    min-width: 200px;
  }
  .field .text {
    width: 220px;
    flex: none;
    font-family: var(--mono);
    font-size: 12px;
  }
  .radios {
    display: flex !important;
    flex-direction: row !important;
    gap: 16px !important;
    margin-top: 6px;
  }
  .radios label {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .radios input {
    accent-color: var(--blue);
  }
  .radios.inline {
    margin-top: 0;
  }

  /* Appearance tab. */
  .field.col {
    flex-direction: column;
    align-items: stretch;
    gap: 8px;
  }
  .themes {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
    gap: 8px;
  }
  .theme {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 10px;
    border-radius: 6px;
    border: 1px solid var(--border-strong);
    text-align: left;
    font: 12px var(--mono);
  }
  .theme.on {
    outline: 2px solid var(--blue);
    outline-offset: 1px;
  }
  .field .theme-name {
    display: block;
  }
  .field .swatches {
    display: flex;
    flex-direction: row;
    gap: 3px;
  }
  .swatches i {
    width: 14px;
    height: 8px;
    border-radius: 2px;
  }
  .field .stepper {
    display: flex;
    flex-direction: row;
    align-items: center;
    gap: 8px;
  }
  .field .range {
    display: flex;
    flex-direction: row;
    align-items: center;
    gap: 8px;
  }
  .range input {
    width: 150px;
    accent-color: var(--blue);
  }
  .num-value {
    min-width: 32px;
    text-align: center;
    font-variant-numeric: tabular-nums;
  }
  .preview {
    padding: 10px 12px;
    border-radius: 6px;
    border: 1px solid var(--border-strong);
    overflow: hidden;
  }
  .preview > div {
    white-space: pre;
  }
  .field .preview span {
    display: inline;
  }
  .preview .cursor {
    display: inline-block;
    width: 0.6em;
  }
  .preview .cursor.block {
    background: var(--cursor);
  }
  .preview .cursor.bar {
    box-shadow: inset 2px 0 0 var(--cursor);
  }
  .preview .cursor.underline {
    box-shadow: inset 0 -2px 0 var(--cursor);
  }
  .perm {
    padding: 10px 0 12px;
    border-bottom: 1px solid var(--border);
  }
  .perm-line {
    display: flex;
    align-items: flex-start;
    gap: 10px;
  }
  .perm-line span:last-child {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .perm-line em {
    font-size: 12px;
  }
  .perm-detail {
    color: var(--muted);
    font-family: var(--mono);
    font-size: 11px !important;
  }
  .perm-dot {
    flex: none;
    width: 9px;
    height: 9px;
    margin: 5px 3px 0;
    border-radius: 50%;
    background: var(--amber);
  }
  .perm-dot.ok {
    background: var(--green);
  }
  .perm-dot.bad {
    background: var(--red);
  }
  .perm-err {
    color: var(--red);
    font-size: 12px;
  }
</style>
