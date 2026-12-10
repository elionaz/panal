<script lang="ts">
  // + Project: a folder already on this Mac, or a repository to clone
  // (GitHub's owner/repo or any git URL) into a folder the user picks.
  import { onMount } from 'svelte'
  import { api, errorMessage, type Project } from './api'
  import { joinPath, repoFolder, suggestedCloneDir } from './clone'
  import { t } from './i18n.svelte'

  interface Props {
    projects: Project[]
    /** A project was added (picked or cloned). */
    onAdded: (p: Project) => void
    onClose: () => void
  }
  let { projects, onAdded, onClose }: Props = $props()

  let repo = $state('')
  let dir = $state('')
  let busy = $state(false)
  let error = $state<string | null>(null)
  let repoInput = $state<HTMLInputElement | null>(null)

  const name = $derived(repoFolder(repo))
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

  async function clone() {
    if (!dest || busy) return
    busy = true
    error = null
    try {
      onAdded(await api.cloneProject(repo.trim(), dir))
    } catch (e) {
      error = errorMessage(e)
    } finally {
      busy = false
    }
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && !busy) onClose()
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

    <div class="sep"><span>{t('addProject.or')}</span></div>

    <form
      onsubmit={(e) => {
        e.preventDefault()
        void clone()
      }}
    >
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
      <div class="field">
        <span>{t('addProject.where')}</span>
        <div class="dir">
          <input bind:value={dir} disabled={busy} spellcheck="false" autocomplete="off" />
          <button type="button" class="btn" disabled={busy} onclick={pickDir}>{t('addProject.pick')}</button>
        </div>
      </div>
      <p class="muted">
        {#if dest}{t('addProject.dest', { path: dest })}{:else}{t('addProject.hint')}{/if}
      </p>
      {#if busy}<p class="muted">{t('addProject.cloning')}</p>{/if}
      {#if error}<p class="error">{error}</p>{/if}
      <div class="row">
        <button type="submit" class="btn primary" disabled={busy || !dest}>{t('addProject.clone')}</button>
        <button type="button" class="btn" disabled={busy} onclick={onClose}>{t('addProject.cancel')}</button>
      </div>
    </form>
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
