<script lang="ts" module>
  import type { ProfileModels } from './api'
  /** The lists already fetched in this window, by profile (the daemon keeps
   * its own for 10 minutes; ↻ asks the agent again). */
  const lists = new Map<string, ProfileModels>()
</script>

<script lang="ts">
  // Picks an agent's model: the agent's default, any model the agent lists
  // (asked to the agent itself when the picker opens, so new ones show up
  // by themselves), searchable and grouped by provider, or a name typed
  // when the agent has no list.
  import { api, errorMessage } from './api'
  import { t } from './i18n.svelte'
  import { customModel, filterModels, groupModels, modelLabel } from './modelpick'

  interface Props {
    profileId: string
    /** The chosen model ('' = the agent's default). */
    value: string
    disabled?: boolean
    onChange: (model: string) => void
  }

  let { profileId, value, disabled = false, onChange }: Props = $props()

  /** Rows drawn at most (opencode lists hundreds): typing narrows them. */
  const SHOWN = 200

  let open = $state(false)
  let query = $state('')
  let loading = $state(false)
  let error = $state('')
  let list = $state<ProfileModels | null>(null)
  let root = $state<HTMLElement | null>(null)
  let seq = 0

  async function load(refresh = false) {
    const id = profileId
    const cached = lists.get(id)
    if (cached && !refresh) {
      list = cached
      return
    }
    const my = ++seq
    loading = true
    error = ''
    try {
      const l = await api.profileModels(id, refresh)
      if (!l.error) lists.set(id, l)
      if (my === seq) list = l
    } catch (e) {
      if (my === seq) error = errorMessage(e)
    } finally {
      if (my === seq) loading = false
    }
  }

  // Another agent: its own list.
  $effect(() => {
    void profileId
    list = lists.get(profileId) ?? null
  })

  function toggle() {
    if (disabled) return
    open = !open
    query = ''
    if (open) void load()
  }

  function choose(m: string) {
    open = false
    if (m !== value) onChange(m)
  }

  const models = $derived(list?.models ?? [])
  const matches = $derived(filterModels(models, query))
  const groups = $derived(groupModels(matches.slice(0, SHOWN)))
  const typed = $derived(customModel(models, query))
  const label = $derived(modelLabel(value, list?.models, t('model.default')))

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.stopPropagation()
      open = false
    } else if (e.key === 'Enter') {
      e.preventDefault()
      if (typed && !matches.length) choose(typed)
      else if (matches.length) choose(matches[0].id)
      else if (!query.trim()) choose('')
    }
  }

  function focus(node: HTMLInputElement) {
    node.focus()
  }

  function outside(e: MouseEvent) {
    if (open && root && !root.contains(e.target as Node)) open = false
  }
</script>

<svelte:window onclickcapture={outside} />

<span class="picker" bind:this={root}>
  <button
    type="button"
    class="current"
    class:chosen={!!value}
    {disabled}
    title={value ? t('model.titleChosen', { model: value }) : t('model.title')}
    onclick={toggle}>{label} ▾</button
  >
  {#if open}
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <!-- svelte-ignore a11y_click_events_have_key_events -->
    <div class="panel" onclick={(e) => e.stopPropagation()}>
      <div class="search">
        <input
          use:focus
          bind:value={query}
          spellcheck="false"
          placeholder={list && !list.listed ? t('model.typeName') : t('model.search')}
          onkeydown={onKey}
        />
        {#if !list || list.listed}
          <button type="button" class="icon" title={t('model.refresh')} disabled={loading} onclick={() => load(true)}>↻</button>
        {/if}
      </div>
      <div class="items">
        <button type="button" class="item" class:sel={!value} onclick={() => choose('')}>
          <span>{t('model.default')}</span><span class="dim">{t('model.defaultHint')}</span>
        </button>
        {#if typed}
          <button type="button" class="item" onclick={() => choose(typed)}>
            <span>{t('model.use', { model: typed })}</span>
          </button>
        {/if}
        {#if loading && !list}
          <div class="note">{t('model.loading')}</div>
        {:else if error || list?.error}
          <div class="note err">{t('model.error', { error: error || list?.error || '' })}</div>
        {:else if list && !list.listed}
          <div class="note">{t('model.noList')}</div>
        {/if}
        {#each groups as g (g.group)}
          {#if g.group}<div class="group">{g.group}</div>{/if}
          {#each g.models as m (m.id)}
            <button type="button" class="item" class:sel={m.id === value} title={m.id} onclick={() => choose(m.id)}>
              <span class="id">{g.group && m.id.startsWith(g.group + '/') ? m.id.slice(g.group.length + 1) : m.id}</span>
              {#if m.name}<span class="dim">{m.name}</span>{/if}
            </button>
          {/each}
        {/each}
        {#if matches.length > SHOWN}
          <div class="note">{t('model.more', { n: matches.length - SHOWN })}</div>
        {:else if list?.listed && query && !matches.length && !typed}
          <div class="note">{t('model.none')}</div>
        {/if}
      </div>
    </div>
  {/if}
</span>

<style>
  .picker {
    position: relative;
    display: inline-block;
    max-width: 100%;
  }
  .current {
    max-width: 100%;
    overflow: hidden;
    padding: 2px 6px;
    border: 1px solid var(--border-strong);
    border-radius: 5px;
    color: var(--fg-dim);
    font-size: 12px;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .current.chosen {
    color: var(--fg);
  }
  .current:disabled {
    opacity: 0.5;
  }
  .panel {
    position: absolute;
    top: calc(100% + 4px);
    left: 0;
    z-index: 30;
    display: flex;
    flex-direction: column;
    width: 320px;
    max-height: 340px;
    padding: 4px;
    background: var(--menu-bg);
    border: 1px solid var(--border-strong);
    border-radius: 8px;
    box-shadow: 0 8px 24px var(--shadow);
    text-align: left;
  }
  .search {
    display: flex;
    gap: 4px;
    padding-bottom: 4px;
  }
  .search input {
    flex: 1;
    min-width: 0;
    font-family: var(--mono);
    font-size: 12px;
  }
  .items {
    overflow-y: auto;
  }
  .item {
    display: flex;
    justify-content: space-between;
    gap: 10px;
    width: 100%;
    padding: 4px 8px;
    border-radius: 5px;
    color: var(--fg);
    font-size: 12px;
    text-align: left;
  }
  .item:hover,
  .item.sel {
    background: var(--accent-bg);
  }
  .id {
    overflow: hidden;
    font-family: var(--mono);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dim {
    flex-shrink: 0;
    color: var(--muted);
  }
  .group {
    padding: 6px 8px 2px;
    color: var(--muted);
    font-size: 11px;
    font-weight: 600;
  }
  .note {
    padding: 4px 8px;
    color: var(--muted);
    font-size: 12px;
  }
  .note.err {
    color: var(--red);
  }
</style>
