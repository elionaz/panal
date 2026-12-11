<script lang="ts">
  // + Project: a folder already on this Mac, a repository to clone
  // (GitHub's owner/repo or any git URL), or a new repository (and, asked,
  // its GitHub repository), in a folder the user picks.
  import { onMount } from 'svelte'
  import { api, errorMessage, type Project } from './api'
  import { folderName, joinPath, repoFolder, suggestedCloneDir } from './clone'
  import { t } from './i18n.svelte'

  interface Props {
    projects: Project[]
    /** A project was added (picked or cloned). */
    onAdded: (p: Project) => void
    onClose: () => void
  }
  let { projects, onAdded, onClose }: Props = $props()

  /** What the lower part does: clone a repository or make a new one. */
  let mode = $state<'clone' | 'new'>('clone')
  let repo = $state('')
  let newName = $state('')
  let github = $state(false)
  let publicRepo = $state(false)
  let dir = $state('')
  /** Made locally, but its GitHub repository was not: shown before going on. */
  let made = $state<{ project: Project; error: string } | null>(null)
  let busy = $state(false)
  let error = $state<string | null>(null)
  let repoInput = $state<HTMLInputElement | null>(null)

  const name = $derived(mode === 'clone' ? repoFolder(repo) : folderName(newName))
  const dest = $derived(name && dir ? joinPath(dir, name) : '')

  onMount(() => {
    void api.homeDir().then((home) => {
      if (!dir) dir = suggestedCloneDir(projects, home)
    })
    repoInput?.focus()
  })

  async function openFolder() {
    error = null
    try {
      const p = await api.addProject()
      if (p) onAdded(p)
    } catch (e) {
      error = errorMessage(e)
    }
  }

  async function pickDir() {
    const d = await api.pickCloneDir(dir)
    if (d) dir = d
  }

  async function submit() {
    if (!dest || busy) return
    busy = true
    error = null
    try {
      if (mode === 'clone') {
        onAdded(await api.cloneProject(repo.trim(), dir))
        return
      }
      const r = await api.createProject({ name: name, dir, github, public: github && publicRepo })
      if (r.githubError) made = { project: r.project, error: r.githubError }
      else onAdded(r.project)
    } catch (e) {
      error = errorMessage(e)
    } finally {
      busy = false
    }
  }

  function onKey(e: KeyboardEvent) {
    if (e.key !== 'Escape' || busy) return
    if (made) onAdded(made.project)
    else onClose()
  }
</script>

<svelte:window onkeydown={onKey} />

<div class="backdrop">
  <div class="card" role="dialog" tabindex="-1" aria-modal="true" aria-labelledby="add-title">
    <h2 id="add-title">{t('addProject.title')}</h2>

    <div class="row">
      <button class="btn" disabled={busy} onclick={openFolder}>{t('addProject.folder')}</button>
      <span class="muted">{t('addProject.folderHint')}</span>
    </div>

    {#if made}
      <p class="error">{t('addProject.githubFailed', { error: made.error })}</p>
      <div class="row">
        <button class="btn primary" onclick={() => made && onAdded(made.project)}>{t('addProject.openIt')}</button>
      </div>
    {:else}
      <div class="sep"><span>{t('addProject.or')}</span></div>

      <div class="tabs" role="tablist">
        <button role="tab" aria-selected={mode === 'clone'} class:on={mode === 'clone'} disabled={busy} onclick={() => (mode = 'clone')}
          >{t('addProject.cloneTab')}</button
        >
        <button role="tab" aria-selected={mode === 'new'} class:on={mode === 'new'} disabled={busy} onclick={() => (mode = 'new')}
          >{t('addProject.newTab')}</button
        >
      </div>

      <form
        onsubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        {#if mode === 'clone'}
          <label class="field">
            <span>{t('addProject.repo')}</span>
            <input
              bind:this={repoInput}
              bind:value={repo}
              disabled={busy}
              placeholder="owner/repo · https://github.com/owner/repo"
              spellcheck="false"
              autocomplete="off"
            />
          </label>
        {:else}
          <label class="field">
            <span>{t('addProject.name')}</span>
            <input bind:value={newName} disabled={busy} placeholder="my-app" spellcheck="false" autocomplete="off" />
          </label>
        {/if}
        <div class="field">
          <span>{t(mode === 'clone' ? 'addProject.where' : 'addProject.whereNew')}</span>
          <div class="dir">
            <input bind:value={dir} disabled={busy} spellcheck="false" autocomplete="off" />
            <button type="button" class="btn" disabled={busy} onclick={pickDir}>{t('addProject.pick')}</button>
          </div>
        </div>
        {#if mode === 'new'}
          <label class="check"><input type="checkbox" bind:checked={github} disabled={busy} /> {t('addProject.github')}</label>
          {#if github}
            <label class="check sub"><input type="checkbox" bind:checked={publicRepo} disabled={busy} /> {t('addProject.public')}</label>
          {/if}
        {/if}
        <p class="muted">
          {#if dest}{t('addProject.dest', { path: dest })}{:else}{t(mode === 'clone' ? 'addProject.hint' : 'addProject.newHint')}{/if}
        </p>
        {#if busy}<p class="muted">{t(mode === 'clone' ? 'addProject.cloning' : 'addProject.creating')}</p>{/if}
        {#if error}<p class="error">{error}</p>{/if}
        <div class="row">
          <button type="submit" class="btn primary" disabled={busy || !dest}
            >{t(mode === 'clone' ? 'addProject.clone' : 'addProject.create')}</button
          >
          <button type="button" class="btn" disabled={busy} onclick={onClose}>{t('addProject.cancel')}</button>
        </div>
      </form>
    {/if}
  </div>
</div>

<style>
  .backdrop {
    position: fixed;
    inset: 0;
    z-index: 60;
    display: flex;
    align-items: center;
    justify-content: center;
    background: color-mix(in srgb, var(--bg) 55%, transparent);
  }
  .card {
    width: min(520px, calc(100vw - 32px));
    padding: 16px 18px;
    border-radius: 10px;
    background: var(--menu-bg);
    border: 1px solid var(--border-strong);
    box-shadow: 0 12px 32px var(--shadow);
    font-size: 13px;
    color: var(--fg);
  }
  h2 {
    margin: 0 0 12px;
    font-size: 14px;
  }
  p {
    margin: 0 0 8px;
  }
  .muted {
    color: var(--muted);
    font-size: 12px;
    word-break: break-all;
  }
  .error {
    color: var(--red);
    font-size: 12px;
    white-space: pre-wrap;
  }
  .row {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .sep {
    display: flex;
    align-items: center;
    gap: 8px;
    margin: 14px 0 10px;
    color: var(--muted);
    font-size: 11px;
  }
  .sep::before,
  .sep::after {
    content: '';
    flex: 1;
    border-top: 1px solid var(--border);
  }
  .tabs {
    display: flex;
    gap: 4px;
    margin-bottom: 10px;
  }
  .tabs button {
    padding: 3px 10px;
    border-radius: 6px;
    border: 1px solid transparent;
    font-size: 12px;
    color: var(--fg-dim);
  }
  .tabs button.on {
    border-color: var(--border-strong);
    background: var(--accent-bg);
    color: var(--fg);
  }
  .check {
    display: flex;
    gap: 6px;
    align-items: center;
    margin-bottom: 6px;
    font-size: 12px;
    color: var(--fg-dim);
  }
  .check.sub {
    padding-left: 20px;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-bottom: 8px;
    color: var(--fg-dim);
    font-size: 12px;
  }
  .dir {
    display: flex;
    gap: 6px;
  }
  .dir input {
    flex: 1;
  }
  input {
    padding: 5px 8px;
    border-radius: 6px;
    border: 1px solid var(--border-strong);
    background: var(--bg);
    color: var(--fg);
    font: 12px var(--mono);
  }
  .btn {
    padding: 4px 10px;
    border-radius: 6px;
    border: 1px solid var(--border-strong);
    font-size: 12px;
    color: var(--fg-dim);
    white-space: nowrap;
  }
  .btn:hover:not(:disabled) {
    background: var(--hover);
    color: var(--fg);
  }
  .btn.primary {
    background: var(--accent-bg);
    color: var(--fg);
  }
</style>
