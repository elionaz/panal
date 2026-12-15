<script lang="ts">
  // A project's pull requests: every open one of its repository (or, for a
  // folder that is not one, of the repositories in its subfolders, each
  // labelled), whoever opened it, with the panal session whose branch it is
  // and the reviewer's verdict; the reviewer itself (what it does, its
  // settings for the project); the latest merged or closed below.
  import { BrowserOpenURL } from '../../wailsjs/runtime/runtime'
  import { api, errorMessage, type ForgeProject, type ForgeProjectItem, type Profile, type Project } from './api'
  import type { ProjectPatch } from './badge'
  import { prRef, reviewAgents, reviewView } from './forge'
  import { hasKey, t, type Params } from './i18n.svelte'
  import { itemKey, reviewable, reviewerState, sortOpen } from './projectprs'
  import { ALL_REVIEW_FIELDS, canFix } from './reviewcfg'
  import ModelPicker from './ModelPicker.svelte'

  interface Props {
    project: Project
    profiles: Profile[]
    /** Bumped on review / learning / pull request changes: reload. */
    stamp: number
    onUpdateProject: (patch: ProjectPatch) => Promise<void>
    onSelect: (sessionId: string) => void
    onOpenSettings: () => void
    onClose: () => void
  }

  let { project, profiles, stamp, onUpdateProject, onSelect, onOpenSettings, onClose }: Props = $props()

  let data = $state<ForgeProject | null>(null)
  let error = $state('')
  let notice = $state('')
  let loading = $state(false)
  let reviewing = $state<string | null>(null) // itemKey of the pull request whose review form is open
  let fixing = $state<string | null>(null) // itemKey of the pull request whose fix form is open
  let agent = $state('')
  let model = $state('')
  let busy = $state(false)
  let seq = 0

  const agents = $derived(reviewAgents(profiles))
  const rv = $derived(data?.reviewer)
  const rstate = $derived(reviewerState(rv))
  const open = $derived(sortOpen(data?.open ?? []))
  const failed = $derived((data?.repos ?? []).filter((r) => r.message))

  async function load(refresh = false) {
    const my = ++seq
    loading = true
    try {
      const d = await api.forgeProject(project.id, refresh)
      if (my !== seq) return
      data = d
      error = ''
    } catch (e) {
      if (my === seq) error = errorMessage(e)
    } finally {
      if (my === seq) loading = false
    }
  }

  $effect(() => {
    void stamp
    void project.id
    void load()
  })

  function tv(key: string, params?: Params): string {
    return hasKey(key) ? t(key, params) : key.slice(key.lastIndexOf('.') + 1)
  }
  const agentName = (id: string) => (id ? (profiles.find((p) => p.id === id)?.name ?? id) : t('settings.reviewSameAgent'))
  /** An agent whose model can be chosen. */
  const takesModel = (id: string) => !!id && !!profiles.find((p) => p.id === id)?.takesModel

  async function update(patch: ProjectPatch) {
    busy = true
    try {
      await onUpdateProject(patch)
      await load()
    } catch (e) {
      error = errorMessage(e)
    } finally {
      busy = false
    }
  }

  function openReview(it: ForgeProjectItem) {
    reviewing = itemKey(it)
    fixing = null
    // The project's reviewer, else the session's own agent, else the first.
    agent = rv?.agent || (it.sessionId ? '' : (agents[0]?.id ?? ''))
    model = agent && agent === rv?.agent ? (rv?.model ?? '') : ''
  }

  function openFix(it: ForgeProjectItem) {
    fixing = itemKey(it)
    reviewing = null
    agent = rv?.fixAgent ?? '' // '': the agent that worked on it
  }

  async function startFix(it: ForgeProjectItem) {
    busy = true
    notice = ''
    try {
      const r = await api.reviewFix(project.id, it.pr.number, agent)
      fixing = null
      notice = t('prs.fixStarted', { ref: prRef(data?.kind, r.number) })
      await load()
    } catch (e) {
      error = errorMessage(e)
    } finally {
      busy = false
    }
  }

  async function startReview(it: ForgeProjectItem) {
    busy = true
    notice = ''
    try {
      const r =
        it.sessionId || it.worktreeId
          ? await api.reviewStart(it.sessionId ?? '', it.sessionId ? '' : (it.worktreeId ?? ''), it.pr.head, agent, model)
          : await api.reviewStartPR(project.id, it.pr.number, agent, model)
      reviewing = null
      notice = t('prs.reviewStarted', { ref: prRef(data?.kind, r.number) })
      await load()
    } catch (e) {
      error = errorMessage(e)
    } finally {
      busy = false
    }
  }
</script>

<div class="prs">
  <header class="titlebar">
    <span class="title">{t('prs.title', { project: project.name })}</span>
    <button class="btn" disabled={loading} onclick={() => load(true)} title={t('prs.refresh')}>↻</button>
    <button class="close" aria-label={t('prs.close')} title={t('prs.close')} onclick={onClose}>×</button>
  </header>

  {#if rv}
    <section class="reviewer">
      <div class="who">
        <span class="badge rs-{rstate}">{tv(`prs.reviewer.${rstate}`)}</span>
        {#if rstate === 'reviewing'}
          {#each rv.running as r (r.id)}
            <button class="link" onclick={() => r.reviewer && onSelect(r.reviewer)}>{prRef(data?.kind, r.number)}</button>
          {/each}
        {/if}
        <span class="dim">{t('prs.reviewer.agent', { agent: agentName(rv.agent) + (rv.model ? ` · ${rv.model}` : ''), rounds: rv.rounds })}</span>
        {#if rv.own}<span class="dim own">{t('prs.reviewer.own')}</span>{/if}
      </div>
      <div class="controls">
        <label><input type="checkbox" checked={rv.auto} disabled={busy} onchange={(e) => update({ reviewAuto: e.currentTarget.checked })} />
          {t('settings.reviewAuto')}</label>
        <label><input type="checkbox" checked={rv.merge} disabled={busy} onchange={(e) => update({ reviewAutoMerge: e.currentTarget.checked })} />
          {t('settings.reviewMerge')}</label>
        <label>{t('settings.reviewAgent')}
          <select value={rv.agent} disabled={busy} onchange={(e) => update({ reviewProfile: e.currentTarget.value, reviewReset: ['model'] })}>
            <option value="">{t('settings.reviewSameAgent')}</option>
            {#each agents as a (a.id)}<option value={a.id}>{a.name || a.id}</option>{/each}
          </select>
        </label>
        <label title={t('settings.reviewFixTitle')}>{t('settings.reviewFix')}
          <select value={rv.fix} disabled={busy} onchange={(e) => update({ reviewFix: e.currentTarget.value })}>
            <option value="off">{t('settings.fixOff')}</option>
            <option value="ask">{t('settings.fixAsk')}</option>
            <option value="auto">{t('settings.fixAuto')}</option>
          </select>
        </label>
        {#if takesModel(rv.agent)}
          <ModelPicker profileId={rv.agent} value={rv.model ?? ''} disabled={busy} onChange={(m) => update({ reviewModel: m })} />
        {/if}
        {#if rv.own}
          <button class="btn" disabled={busy} onclick={() => update({ reviewReset: ALL_REVIEW_FIELDS })}>↺ {t('prs.reviewer.reset')}</button>
        {/if}
        <button class="link" onclick={onOpenSettings}>{t('prs.reviewer.settings')}</button>
      </div>
      {#if rv.pendingLearnings}
        <button class="learn" onclick={onOpenSettings}>{t('prs.reviewer.learnings', { n: rv.pendingLearnings })}</button>
      {/if}
    </section>
  {/if}

  <div class="list">
    {#if notice}<p class="note ok">{notice}</p>{/if}
    {#if error}<p class="note error">{error}</p>{/if}
    {#each failed as r (r.name)}
      <p class="note">{t('prs.repoUnavailable', { repo: r.name, why: r.message ?? '' })}</p>
    {/each}
    {#if data?.unavailable}
      <p class="note">{t('prs.unavailable', { why: data.message ?? data.unavailable })}</p>
    {:else if data && !open.length}
      <p class="note">{t('prs.none')}</p>
    {:else if !data && loading}
      <p class="note">{t('prs.loading')}</p>
    {/if}

    {#snippet row(it: ForgeProjectItem)}
      {@const pr = it.pr}
      {@const v = reviewView(it.review, pr)}
      {@const kind = (it.repo && data?.repos?.find((r) => r.name === it.repo)?.kind) || data?.kind}
      <div class="row">
        <div class="line">
          {#if it.repo}<span class="repo" title={t('prs.repo', { repo: it.repo })}>{it.repo}</span>{/if}
          <button class="ref" title={t('prs.openOnHost')} onclick={() => BrowserOpenURL(pr.url)}>{prRef(kind, pr.number)}</button>
          <span class="name" title={pr.title}>{pr.title}</span>
          {#if pr.state !== 'open'}<span class="state st-{pr.state}">{tv(`pr.state.${pr.state}`)}</span>{/if}
          {#if pr.checks && pr.checks.state !== 'none'}
            <span class="checks ck-{pr.checks.state}" title={pr.checks.failing?.join(', ') ?? ''}>
              {pr.checks.state === 'passing' ? '✓' : pr.checks.state === 'failing' ? '✗' : '●'}
              {pr.checks.state === 'failing' ? t('pr.checks.failing', { n: pr.checks.failed }) : tv(`pr.checks.${pr.checks.state}`)}
            </span>
          {/if}
          {#if pr.review}<span class="review rv-{pr.review}">{tv(`pr.review.${pr.review}`)}</span>{/if}
          {#if v && it.review}
            <span class="review panal pv-{v.state}" class:stale={v.stale} title={it.review.summary ?? ''}>
              {tv(`pr.panal.${v.state}`, { round: it.review.round })}{v.stale ? ` · ${t('pr.panal.stale')}` : ''}
            </span>
          {/if}
        </div>
        <div class="meta">
          {#if pr.author}<span>{pr.author}</span>{/if}
          <span class="branch">{pr.head} → {pr.base}</span>
          {#if pr.fork}<span class="dim">{t('prs.fork')}</span>{/if}
          {#if it.sessionId}
            <button class="link" onclick={() => it.sessionId && onSelect(it.sessionId)}>{it.sessionName || t('prs.session')}</button>
          {:else if it.worktreeId}
            <span class="dim">{t('prs.worktree')}</span>
          {/if}
          <span class="spacer"></span>
          {#if it.fixing && it.review?.fixer}
            <button class="link fixing" onclick={() => it.review?.fixer && onSelect(it.review.fixer)}>{t('prs.fixing')}</button>
          {:else if rv && canFix(it, rv.fix) && fixing !== itemKey(it)}
            <button class="btn" disabled={busy} title={t('prs.fixHint')} onclick={() => openFix(it)}>{t('prs.fix')}</button>
          {/if}
          {#if reviewable(it) && reviewing !== itemKey(it)}
            <button class="btn" disabled={busy || it.review?.state === 'running'} onclick={() => openReview(it)}>{t('pr.review')}</button>
          {/if}
        </div>
        {#if reviewing === itemKey(it)}
          <div class="form">
            <label>{t('settings.reviewAgent')}
              <select bind:value={agent} onchange={() => (model = '')}>
                {#if it.sessionId}<option value="">{t('pr.reviewSameAgent')}</option>{/if}
                {#each agents as a (a.id)}<option value={a.id}>{a.name || a.id}</option>{/each}
              </select>
            </label>
            {#if takesModel(agent)}
              <ModelPicker profileId={agent} value={model} onChange={(m) => (model = m)} />
            {/if}
            <button class="btn primary" disabled={busy || (!agent && !it.sessionId)} onclick={() => startReview(it)}>{t('prs.startReview')}</button>
            <button class="btn" onclick={() => (reviewing = null)}>{t('settings.cancel')}</button>
            {#if !it.sessionId && !it.worktreeId}<span class="dim">{t('prs.reviewNoSession')}</span>{/if}
          </div>
        {/if}
        {#if fixing === itemKey(it)}
          <div class="form">
            <label>{t('settings.reviewFixAgent')}
              <select bind:value={agent}>
                <option value="">{t('settings.fixSameAgent')}</option>
                {#each agents as a (a.id)}<option value={a.id}>{a.name || a.id}</option>{/each}
              </select>
            </label>
            <button class="btn primary" disabled={busy} onclick={() => startFix(it)}>{t('prs.fixStart')}</button>
            <button class="btn" onclick={() => (fixing = null)}>{t('settings.cancel')}</button>
            <span class="dim">{t('prs.fixHint')}</span>
          </div>
        {/if}
      </div>
    {/snippet}

    {#each open as it (itemKey(it))}{@render row(it)}{/each}

    {#if data?.recent?.length}
      <details class="recent">
        <summary>{t('prs.recent', { n: data.recent.length })}</summary>
        {#each data.recent as it (itemKey(it))}{@render row(it)}{/each}
      </details>
    {/if}
  </div>
</div>

<style>
  .prs {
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
    gap: 10px;
    padding: 0 8px 0 14px;
    border-bottom: 1px solid var(--border);
  }
  .title {
    font-weight: 600;
  }
  .close {
    margin-left: auto;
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
  .reviewer {
    flex: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 10px 14px;
    border-bottom: 1px solid var(--border);
    font-size: 12px;
  }
  .who,
  .controls {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px;
  }
  .controls label {
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .badge {
    padding: 1px 8px;
    border-radius: 10px;
    font-weight: 600;
    background: var(--hover);
  }
  .rs-watching {
    color: var(--green);
    background: color-mix(in srgb, var(--green) 14%, transparent);
  }
  .rs-reviewing {
    color: var(--amber);
    background: color-mix(in srgb, var(--amber) 14%, transparent);
  }
  .rs-off {
    color: var(--muted);
  }
  .dim {
    color: var(--muted);
  }
  .own {
    font-style: italic;
  }
  .learn {
    align-self: flex-start;
    color: var(--amber);
  }
  .learn:hover,
  .link:hover {
    text-decoration: underline;
  }
  .link {
    color: var(--accent);
  }
  .list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 6px 14px 14px;
  }
  .row {
    padding: 8px 0;
    border-bottom: 1px solid var(--border);
  }
  .line,
  .meta,
  .form {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
  }
  .meta,
  .form {
    margin-top: 3px;
    font-size: 11.5px;
    color: var(--fg-dim);
  }
  .form {
    margin-top: 6px;
  }
  .ref {
    flex: none;
    font-weight: 600;
    color: var(--accent);
  }
  .ref:hover {
    text-decoration: underline;
  }
  .name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .branch {
    font-family: var(--mono, ui-monospace, monospace);
    font-size: 11px;
  }
  .spacer {
    flex: 1;
  }
  .repo {
    flex: none;
    padding: 1px 7px;
    border-radius: 10px;
    font-size: 11px;
    font-family: var(--mono, ui-monospace, monospace);
    color: var(--fg-dim);
    background: var(--hover);
  }
  .state,
  .review {
    flex: none;
    padding: 1px 7px;
    border-radius: 10px;
    font-size: 11px;
    background: var(--hover);
  }
  .st-merged {
    color: var(--blue);
  }
  .st-closed {
    color: var(--red);
  }
  .checks {
    flex: none;
    font-size: 12px;
  }
  .ck-passing,
  .rv-approved {
    color: var(--green);
  }
  .ck-failing,
  .rv-changes_requested {
    color: var(--red);
  }
  .ck-pending,
  .rv-review_required {
    color: var(--amber);
  }
  .pv-approved {
    color: var(--green);
    background: color-mix(in srgb, var(--green) 14%, transparent);
  }
  .pv-changes,
  .pv-failed {
    color: var(--red);
    background: color-mix(in srgb, var(--red) 12%, transparent);
  }
  .pv-running {
    color: var(--amber);
    background: color-mix(in srgb, var(--amber) 14%, transparent);
  }
  .review.stale {
    opacity: 0.6;
  }
  .recent {
    margin-top: 12px;
  }
  .recent summary {
    cursor: pointer;
    color: var(--fg-dim);
    font-size: 12px;
  }
  .btn {
    flex: none;
    padding: 3px 9px;
    border-radius: 6px;
    border: 1px solid var(--border-strong);
    font-size: 12px;
  }
  .btn.primary {
    background: var(--accent-bg);
  }
  .btn:disabled {
    opacity: 0.5;
  }
  .note {
    color: var(--muted);
    font-size: 12px;
  }
  .note.error {
    color: var(--red);
  }
  .note.ok {
    color: var(--green);
  }
</style>
