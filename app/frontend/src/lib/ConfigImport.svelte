<script lang="ts">
  // Importing a configuration file (Settings → Export / import): what it
  // would change, merge or replace, a folder for the projects not found
  // here, then apply (docs/configuration.md).
  import { api, errorMessage, type ConfigBundle, type ConfigChanges, type ConfigImportResult, type ConfigMode } from './api'
  import { changeCount, importChanges, missingProjects } from './configimport'
  import { t } from './i18n.svelte'

  interface Props {
    bundle: ConfigBundle
    onClose: () => void
    /** After it was applied. */
    onDone: (r: ConfigImportResult) => void
  }
  let { bundle, onClose, onDone }: Props = $props()

  let mode = $state<ConfigMode>('merge')
  /** Folders picked for projects of the file (by their id there). */
  let paths = $state<Record<string, string>>({})
  let preview = $state<ConfigImportResult | null>(null)
  let done = $state<ConfigImportResult | null>(null)
  let busy = $state(false)
  let error = $state<string | null>(null)

  async function load() {
    busy = true
    try {
      preview = await api.importConfig(bundle, mode, true, { ...paths })
      error = null
    } catch (e) {
      error = errorMessage(e)
    } finally {
      busy = false
    }
  }
  $effect(() => {
    // Again whenever the mode or a picked folder changes.
    void mode
    void JSON.stringify(paths)
    void load()
  })

  async function pick(id: string, name: string) {
    const dir = await api.pickProjectDir(name)
    if (dir) paths = { ...paths, [id]: dir }
  }

  async function apply() {
    busy = true
    try {
      done = await api.importConfig(bundle, mode, false, { ...paths })
      error = null
      onDone(done)
    } catch (e) {
      error = errorMessage(e)
    } finally {
      busy = false
    }
  }

  function byLabel(by: string | undefined): string {
    return by === 'path' ? t('config.by.path') : by === 'home' ? t('config.by.home') : t('config.by.remote')
  }

  const exported = $derived(bundle.exportedAt ? new Date(bundle.exportedAt as unknown as string).toLocaleString() : '')
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && !busy && onClose()} />

{#snippet part(title: string, c: ConfigChanges | undefined)}
  <div class="part">
    <b>{title}</b>
    {#if !changeCount(c)}
      <span class="muted">{t('config.noChanges')}</span>
    {:else}
      <ul>
        {#each c?.added ?? [] as x (x)}<li class="add">+ {x}</li>{/each}
        {#each c?.changed ?? [] as x (x)}<li class="chg">~ {x}</li>{/each}
        {#each c?.removed ?? [] as x (x)}<li class="del">− {x}</li>{/each}
      </ul>
    {/if}
  </div>
{/snippet}

<!-- svelte-ignore a11y_click_events_have_key_events -->
<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="backdrop" onclick={() => !busy && onClose()}>
  <div class="card" role="dialog" tabindex="-1" aria-modal="true" aria-labelledby="cfg-title" onclick={(e) => e.stopPropagation()}>
    <h2 id="cfg-title">{t('config.importTitle')}</h2>
    {#if done}
      <p>{t('config.applied')}</p>
      {#if done.backup}<p class="muted">{t('config.backup', { dir: done.backup })}</p>{/if}
      <div class="row">
        <span class="grow"></span>
        <button class="btn primary" onclick={onClose}>{t('config.close')}</button>
      </div>
    {:else}
      <p class="muted">
        {t('config.fileInfo', {
          when: exported,
          agents: bundle.profiles?.length ?? 0,
          topics: bundle.instructions?.length ?? 0,
          projects: bundle.projects?.length ?? 0,
        })}
      </p>
      <fieldset class="modes">
        <label class:on={mode === 'merge'}>
          <input type="radio" name="cfg-mode" value="merge" bind:group={mode} disabled={busy} />
          <span><b>{t('config.merge')}</b><em>{t('config.mergeHelp')}</em></span>
        </label>
        <label class:on={mode === 'replace'}>
          <input type="radio" name="cfg-mode" value="replace" bind:group={mode} disabled={busy} />
          <span><b>{t('config.replace')}</b><em>{t('config.replaceHelp')}</em></span>
        </label>
      </fieldset>

      {#if preview}
        <div class="preview">
          <div class="part">
            <b>{t('config.settings')}</b>
            {#if preview.settings?.length}
              <span class="keys">{preview.settings.join(', ')}</span>
            {:else}
              <span class="muted">{t('config.noChanges')}</span>
            {/if}
          </div>
          {@render part(t('config.agents'), preview.profiles)}
          {@render part(t('config.instructions'), preview.instructions)}
          {@render part(t('config.learnings'), preview.learnings)}
          <div class="part">
            <b>{t('config.projects')}</b>
            <ul>
              {#each preview.projects ?? [] as p (p.id)}
                <li class="proj">
                  {#if p.status === 'missing'}
                    <span class="del">?</span>
                    <span class="name">{p.name}</span>
                    <span class="muted">{t('config.notFound', { remote: p.remote || t('config.noRemote') })}</span>
                    <button class="btn small" disabled={busy} onclick={() => pick(p.id, p.name)}>{t('config.pickFolder')}</button>
                  {:else}
                    <span class={p.status === 'added' ? 'add' : 'chg'}>{p.status === 'added' ? '+' : '='}</span>
                    <span class="name">{p.name}</span>
                    <span class="muted path" title={p.path}>{p.path}</span>
                    <span class="muted">
                      {byLabel(p.by)}{p.status === 'added' ? ` · ${t('config.added')}` : p.changed ? ` · ${t('config.updated')}` : ''}
                    </span>
                  {/if}
                </li>
              {/each}
            </ul>
            {#if preview.skippedLearnings}
              <p class="muted">{t('config.skippedLearnings', { n: preview.skippedLearnings })}</p>
            {/if}
            {#if missingProjects(preview).length}
              <p class="muted">{t('config.missingHint')}</p>
            {/if}
          </div>
        </div>
      {/if}
      {#if error}<div class="error">{error}</div>{/if}
      <div class="row">
        <span class="muted">{t('config.backupNote')}</span>
        <span class="grow"></span>
        <button class="btn" disabled={busy} onclick={onClose}>{t('config.cancel')}</button>
        <button class="btn primary" disabled={busy || !preview || !importChanges(preview)} onclick={apply}>
          {preview && !importChanges(preview) ? t('config.nothing') : t('config.apply')}
        </button>
      </div>
    {/if}
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: flex;
    align-items: center;
    justify-content: center;
    background: color-mix(in srgb, var(--bg) 55%, transparent);
  }
  .card {
    width: min(620px, calc(100vw - 32px));
    max-height: calc(100vh - 48px);
    overflow: auto;
    padding: 16px 18px;
    border-radius: 10px;
    background: var(--menu-bg);
    border: 1px solid var(--border-strong);
    box-shadow: 0 12px 32px var(--shadow);
    font-size: 13px;
    color: var(--fg);
  }
  h2 {
    margin: 0 0 8px;
    font-size: 14px;
  }
  p {
    margin: 0 0 8px;
    color: var(--fg-dim);
  }
  .muted {
    color: var(--muted);
    font-size: 12px;
  }
  .modes {
    display: flex;
    gap: 8px;
    margin: 0 0 12px;
    padding: 0;
    border: none;
  }
  .modes label {
    flex: 1;
    display: flex;
    gap: 8px;
    align-items: flex-start;
    padding: 8px 10px;
    border-radius: 8px;
    border: 1px solid var(--border);
    cursor: pointer;
  }
  .modes label.on {
    border-color: var(--blue);
    background: color-mix(in srgb, var(--blue) 8%, transparent);
  }
  .modes span {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .modes em {
    font-style: normal;
    font-size: 11.5px;
    color: var(--muted);
  }
  .preview {
    display: flex;
    flex-direction: column;
    gap: 8px;
    margin-bottom: 10px;
    padding: 10px 12px;
    border-radius: 8px;
    background: var(--bg);
    border: 1px solid var(--border);
  }
  .part {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  .part > b {
    font-size: 12px;
  }
  .keys {
    font: 11.5px var(--mono);
    color: var(--fg-dim);
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
    font-size: 12px;
  }
  li {
    padding: 1px 0;
  }
  .proj {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }
  .proj .name {
    font-weight: 600;
  }
  .proj .path {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .add {
    color: var(--green);
  }
  .chg {
    color: var(--blue);
  }
  .del {
    color: var(--amber);
  }
  .error {
    margin: 0 0 8px;
    color: var(--red);
    font-size: 12px;
  }
  .row {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .grow {
    flex: 1;
  }
  .btn {
    padding: 4px 10px;
    border-radius: 6px;
    border: 1px solid var(--border-strong);
    font-size: 12px;
    color: var(--fg-dim);
  }
  .btn.small {
    padding: 1px 8px;
    font-size: 11.5px;
  }
  .btn:hover:not(:disabled) {
    background: var(--hover);
    color: var(--fg);
  }
  .btn:disabled {
    opacity: 0.5;
  }
  .btn.primary {
    background: var(--accent-bg);
    color: var(--fg);
  }
</style>
