<script lang="ts">
  // A small mark for an agent (hook integration id: claude, codex, gemini…),
  // drawn here so it follows the theme; an agent without one gets its
  // initial in a circle.
  let { agent, size = 14 }: { agent: string; size?: number } = $props()

  // Claude: an orange spark of uneven rays.
  const rays = Array.from({ length: 12 }, (_, i) => {
    const a = (i * Math.PI) / 6 + 0.12
    const r = i % 2 ? 5.2 : 7
    return { x: 8 + Math.cos(a) * r, y: 8 + Math.sin(a) * r }
  })
</script>

{#if agent === 'claude'}
  <svg class="mark" viewBox="0 0 16 16" width={size} height={size} aria-hidden="true">
    {#each rays as r, i (i)}
      <line x1="8" y1="8" x2={r.x} y2={r.y} stroke="#d97757" stroke-width="1.7" stroke-linecap="round" />
    {/each}
  </svg>
{:else if agent === 'codex'}
  <svg class="mark" viewBox="0 0 16 16" width={size} height={size} aria-hidden="true">
    <g fill="none" stroke="currentColor" stroke-width="1.2">
      {#each [0, 60, 120, 180, 240, 300] as deg (deg)}
        <ellipse cx="8" cy="5" rx="2.6" ry="3.6" transform={`rotate(${deg} 8 8)`} />
      {/each}
    </g>
  </svg>
{:else if agent === 'opencode'}
  <!-- opencode: a square frame holding a solid block. -->
  <svg class="mark" viewBox="0 0 16 16" width={size} height={size} aria-hidden="true">
    <rect x="2.6" y="1.6" width="10.8" height="12.8" fill="none" stroke="currentColor" stroke-width="1.6" />
    <rect x="5.4" y="7.2" width="5.2" height="4.4" fill="currentColor" opacity="0.55" />
  </svg>
{:else if agent === 'gemini'}
  <svg class="mark" viewBox="0 0 16 16" width={size} height={size} aria-hidden="true">
    <path d="M8 1C8.6 5 11 7.4 15 8C11 8.6 8.6 11 8 15C7.4 11 5 8.6 1 8C5 7.4 7.4 5 8 1Z" fill="#4c8df6" />
  </svg>
{:else}
  <svg class="mark" viewBox="0 0 16 16" width={size} height={size} aria-hidden="true">
    <circle cx="8" cy="8" r="7" fill="currentColor" opacity="0.18" />
    <text x="8" y="11.2" text-anchor="middle" font-size="9" font-weight="700" fill="currentColor"
      >{(agent[0] ?? '?').toUpperCase()}</text
    >
  </svg>
{/if}

<style>
  .mark {
    flex: none;
    display: block;
  }
</style>
