<script lang="ts">
  // The shell commands an agent's last turn handed the user, above its
  // terminal: each can be typed into a shell session of the same folder
  // (without Enter) or copied.
  import { t } from './i18n.svelte'
  import { commandHead, riskOf } from './shellrun'

  let {
    commands,
    onPaste,
    onCopy,
    onDismiss,
  }: {
    commands: string[]
    onPaste: (cmd: string) => void
    onCopy: (cmd: string) => void
    onDismiss: () => void
  } = $props()

  /** The command just copied (its button shows ✓ for a moment). */
  let copied = $state(-1)
  let copiedTimer: number | undefined
  function copy(i: number, cmd: string) {
    onCopy(cmd)
    copied = i
    clearTimeout(copiedTimer)
    copiedTimer = window.setTimeout(() => (copied = -1), 1200)
  }
</script>

<div class="suggest" role="region" aria-label={t('suggest.title')}>
  <span class="label" title={t('suggest.hint')}>{t('suggest.title')}</span>
  <ul>
    {#each commands as cmd, i (i)}
      {@const h = commandHead(cmd)}
      {@const risk = riskOf(cmd)}
      <li class:risk={!!risk}>
        <code title={risk ? `${t('suggest.risk', { what: risk })}\n\n${cmd}` : cmd}
          >{h.head}{#if h.more}<span class="more">{t('suggest.moreLines', { n: h.more })}</span>{/if}</code
        >
        <button class="paste" title={t('suggest.pasteHint')} onclick={() => onPaste(cmd)}>{t('suggest.paste')}</button>
        <button title={copied === i ? t('suggest.copied') : t('suggest.copy')} aria-label={t('suggest.copy')} onclick={() => copy(i, cmd)}
          >{copied === i ? '✓' : '⧉'}</button
        >
      </li>
    {/each}
  </ul>
  <button class="close" title={t('suggest.dismiss')} aria-label={t('suggest.dismiss')} onclick={onDismiss}>×</button>
</div>

<style>
  .suggest {
    flex: none;
    display: flex;
    align-items: flex-start;
    gap: 8px;
    padding: 4px 10px;
    border-bottom: 1px solid var(--border);
    font-size: 12px;
    max-height: 120px;
    overflow-y: auto;
  }
  .label {
    flex: none;
    color: var(--muted);
    padding-top: 3px;
  }
  ul {
    flex: 1;
    min-width: 0;
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }
  li {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
  }
  code {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-family: var(--mono);
    font-size: 11.5px;
    padding: 1px 6px;
    border-radius: 4px;
    background: var(--hover);
    color: var(--fg);
  }
  li.risk code {
    color: var(--amber);
    background: color-mix(in srgb, var(--amber) 12%, transparent);
  }
  .more {
    margin-left: 6px;
    color: var(--muted);
  }
  button {
    flex: none;
    padding: 1px 6px;
    border-radius: 4px;
    color: var(--muted);
  }
  button:hover {
    color: var(--fg);
    background: var(--hover);
  }
  .paste {
    color: var(--blue);
  }
  .close {
    font-size: 14px;
    line-height: 1;
    padding: 2px 6px;
  }
</style>
