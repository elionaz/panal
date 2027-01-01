<script lang="ts">
  // "Needs me": what waits for the user across projects. Agents that ask
  // for something or finished a turn not seen yet, then panal's pull
  // requests that need fixing (red checks, conflicts, changes asked for)
  // and those ready to merge (needs.ts decides).
  import { BrowserOpenURL } from '../../wailsjs/runtime/runtime'
  import { api, attentionLabel, errorMessage, sessionTitle, type ForgeProjectItem, type Project, type Session } from './api'
  import { prRef } from './forge'
  import { t } from './i18n.svelte'
  import { failText, gaveUp, needFix, needsList } from './needs'

  interface Props {
    projects: Project[]
    sessions: Session[]
    items: ForgeProjectItem[]
    /** Each project's reviewer fix setting (forge.needs). */
    fixes: Record<string, string>
    loading: boolean
    error: string
    onRefresh: () => void
    onSelect: (sessionId: string) => void
    /** Where the pull request is merged or looked at: its session's or
     * worktree's changes. */
    onOpenChanges: (it: ForgeProjectItem) => void
    onClose: () => void
  }

  let { projects, sessions, items, fixes, loading, error, onRefresh, onSelect, onOpenChanges, onClose }: Props = $props()

  let busy = $state('')
  let notice = $state('')
  let fixError = $state('')

  const list = $derived(needsList(sessions, items))
  const projName = (id: string) => projects.find((p) => p.id === id)?.name ?? ''
  const kindOf = (it: ForgeProjectItem) => (it.pr.url.includes('/-/merge_requests/') ? 'gitlab' : 'github')
  const key = (it: ForgeProjectItem) => `${it.projectId}|${it.repo ?? ''}|${it.pr.number}`
  /** The panal session or worktree the pull request is worked on. */
  const hasPlace = (it: ForgeProjectItem) => !!it.sessionId || !!it.worktreeId

  function reasonText(it: ForgeProjectItem): string {
    return failText(it, t)
  }

  async function fix(it: ForgeProjectItem) {
    busy = key(it)
    notice = fixError = ''
    try {
      await api.reviewFix(it.projectId ?? '', it.pr.number, '')
      notice = t('prs.fixStarted', { ref: prRef(kindOf(it), it.pr.number) })
      onRefresh()
    } catch (e) {
      fixError = errorMessage(e)
    } finally {
      busy = ''
    }
  }

  /** Role runs again on it where it gave up (role.retry). */
  async function retry(it: ForgeProjectItem, role: string) {
    busy = key(it)
    notice = fixError = ''
    try {
      await api.roleRetry(it.projectId ?? '', it.pr.number, role)
      notice = t('needs.retried', { role, ref: prRef(kindOf(it), it.pr.number) })
      onRefresh()
    } catch (e) {
      fixError = errorMessage(e)
    } finally {
      busy = ''
    }
  }

  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      onClose()
    }
  }
</script>

<svelte:window onkeydown={onKeydown} />

<div class="needs">
  <header class="titlebar">
    <span class="title">{t('needs.title')}</span>
    <button class="btn" disabled={loading} onclick={onRefresh} title={t('needs.refresh')}>↻</button>
    <button class="close" aria-label={t('prs.close')} title={t('prs.close')} onclick={onClose}>×</button>
  </header>

  <div class="list">
    {#if notice}<p class="note ok">{notice}</p>{/if}
    {#if error || fixError}<p class="note error">{fixError || error}</p>{/if}
    {#if !list.total}
      <p class="empty">{loading ? t('needs.loading') : t('needs.none')}</p>
    {/if}

    {#if list.sessions.length}
      <h3>{t('needs.agents')} <span class="n">{list.sessions.length}</span></h3>
      {#each list.sessions as s (s.id)}
        <button class="row session" onclick={() => onSelect(s.id)}>
          <span class="attn {s.attentionKind}">{attentionLabel(s.attentionKind)}</span>
          <span class="name">{sessionTitle(s)}</span>
          <span class="proj">{projName(s.projectId)}</span>
          {#if s.attentionMessage}<span class="msg" title={s.attentionMessage}>{s.attentionMessage}</span>{/if}
        </button>
      {/each}
    {/if}

    {#snippet pr(it: ForgeProjectItem, ready: boolean)}
      <div class="row">
        <button class="ref" title={t('prs.openOnHost')} onclick={() => BrowserOpenURL(it.pr.url)}>{prRef(kindOf(it), it.pr.number)}</button>
        <span class="name" title={it.pr.title}>{it.pr.title}</span>
        <span class="proj">{projName(it.projectId ?? '')}{it.repo ? ` / ${it.repo}` : ''}</span>
        {#if ready}
          <span class="chip ok">✓ {t('needs.readyChip')}</span>
        {:else}
          <span class="chip bad" title={it.pr.checks.failing?.join(', ') ?? ''}>✗ {reasonText(it)}</span>
        {/if}
        <span class="spacer"></span>
        {#if it.fixing && it.review?.fixer}
          <button class="link" onclick={() => it.review?.fixer && onSelect(it.review.fixer)}>{t('prs.fixing')}</button>
        {:else if !ready && needFix(it, fixes)}
          <button class="btn" disabled={!!busy} title={t('needs.fixHint')} onclick={() => fix(it)}>{t('needs.fix')}</button>
        {/if}
        {#each ready ? [] : gaveUp(it) as role (role)}
          <button class="btn" disabled={!!busy} title={t('needs.retryHint', { role })} onclick={() => retry(it, role)}
            >{t('needs.retry', { role })}</button
          >
        {/each}
        {#if hasPlace(it)}
          <button class="btn" class:primary={ready} onclick={() => onOpenChanges(it)}>{ready ? t('needs.toMerge') : t('needs.open')}</button>
        {/if}
      </div>
    {/snippet}

    {#if list.failing.length}
      <h3>{t('needs.failing')} <span class="n">{list.failing.length}</span></h3>
      {#each list.failing as it (key(it))}{@render pr(it, false)}{/each}
    {/if}
    {#if list.ready.length}
      <h3>{t('needs.ready')} <span class="n">{list.ready.length}</span></h3>
      {#each list.ready as it (key(it))}{@render pr(it, true)}{/each}
    {/if}
  </div>
</div>

<style>
  .needs {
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
  .list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 6px 14px 14px;
  }
  h3 {
    margin: 14px 0 4px;
    font-size: 11px;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
    color: var(--muted);
  }
  .n {
    margin-left: 4px;
    padding: 0 6px;
    border-radius: 8px;
    background: var(--hover);
    color: var(--fg-dim);
  }
  .row {
    width: 100%;
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    padding: 7px 0;
    border-bottom: 1px solid var(--border);
    text-align: left;
    font-size: 12.5px;
  }
  .row.session:hover {
    background: var(--hover);
  }
  .name {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 500;
  }
  .proj {
    flex: none;
    font-size: 11px;
    color: var(--muted);
  }
  .msg {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 11.5px;
    color: var(--fg-dim);
  }
  .attn {
    flex: none;
    padding: 1px 7px;
    border-radius: 9px;
    font-size: 11px;
    font-weight: 600;
    color: var(--amber);
    background: color-mix(in srgb, var(--amber) 14%, transparent);
  }
  .attn.done {
    color: var(--green);
    background: color-mix(in srgb, var(--green) 14%, transparent);
  }
  .attn.error {
    color: var(--red);
    background: color-mix(in srgb, var(--red) 14%, transparent);
  }
  .ref {
    flex: none;
    font-weight: 600;
    color: var(--accent);
  }
  .ref:hover,
  .link:hover {
    text-decoration: underline;
  }
  .link {
    color: var(--accent);
    font-size: 11.5px;
  }
  .chip {
    flex: none;
    padding: 1px 7px;
    border-radius: 9px;
    font-size: 11px;
  }
  .chip.ok {
    color: var(--green);
    background: color-mix(in srgb, var(--green) 14%, transparent);
  }
  .chip.bad {
    color: var(--red);
    background: color-mix(in srgb, var(--red) 14%, transparent);
  }
  .spacer {
    flex: 1;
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
  .empty {
    margin: 40px 0;
    text-align: center;
    color: var(--muted);
  }
  .note {
    margin: 6px 0;
    font-size: 12px;
    color: var(--fg-dim);
  }
  .note.ok {
    color: var(--green);
  }
  .note.error {
    color: var(--red);
  }
</style>
