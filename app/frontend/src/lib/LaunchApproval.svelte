<script lang="ts">
  // An outside bot (Grok Bot, running commands on this Mac) asked to start
  // an agent with a task: nothing starts until the user approves it here
  // (or with `panal launch approve`). Its `panal spawn` waits meanwhile.
  import { api, errorMessage, type LaunchRequest } from './api'
  import { t } from './i18n.svelte'
  import { originName } from './launch'

  interface Props {
    /** The pending launches, oldest first: the first one is shown. */
    launches: LaunchRequest[]
    /** After an answer (the list reloads on the daemon's event too). */
    onAnswered: () => void
  }
  let { launches, onAnswered }: Props = $props()

  const l = $derived(launches[0])
  let busy = $state(false)
  let error = $state<string | null>(null)

  async function answer(approve: boolean) {
    if (!l || busy) return
    busy = true
    error = null
    try {
      await api.decideLaunch(l.id, approve)
      onAnswered()
    } catch (e) {
      error = errorMessage(e)
      onAnswered() // it may have expired: show the next one
    } finally {
      busy = false
    }
  }
</script>

{#if l}
  <div class="backdrop">
    <div class="card" role="dialog" tabindex="-1" aria-modal="true" aria-labelledby="launch-title">
      <h2 id="launch-title">{t('launch.title', { who: originName(l.origin) })}</h2>
      <p>
        {t(l.mode === 'worktree' || l.worktreeId ? 'launch.infoWorktree' : 'launch.infoFolder', {
          agent: l.profileName,
          project: l.projectName,
        })}
      </p>
      <pre>{l.prompt}</pre>
      <p class="muted">{t('launch.note', { who: originName(l.origin) })}</p>
      {#if error}<p class="error">{error}</p>{/if}
      <div class="row">
        <button class="btn primary" disabled={busy} onclick={() => answer(true)}>{t('launch.approve')}</button>
        <button class="btn" disabled={busy} onclick={() => answer(false)}>{t('launch.reject')}</button>
        <span class="grow"></span>
        {#if launches.length > 1}<span class="muted">{t('launch.more', { n: launches.length - 1 })}</span>{/if}
      </div>
    </div>
  </div>
{/if}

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
    width: min(560px, calc(100vw - 32px));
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
  .error {
    color: var(--red);
  }
  pre {
    margin: 0 0 10px;
    padding: 8px 10px;
    max-height: 220px;
    overflow: auto;
    border-radius: 6px;
    background: var(--bg);
    border: 1px solid var(--border);
    font: 12px var(--mono);
    white-space: pre-wrap;
    word-break: break-word;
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
  .btn:hover:not(:disabled) {
    background: var(--hover);
    color: var(--fg);
  }
  .btn.primary {
    background: var(--accent-bg);
    color: var(--fg);
  }
</style>
