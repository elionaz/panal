<script lang="ts">
  // A pull request's icon: two branches joined by an arrow, drawn.
  let { size = 14 }: { size?: number } = $props()
</script>

<svg width={size} height={size} viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" aria-hidden="true">
  <circle cx="4" cy="3.5" r="1.8" />
  <circle cx="4" cy="12.5" r="1.8" />
  <circle cx="12" cy="12.5" r="1.8" />
  <path d="M4 5.3v5.4M12 10.7V6.5a2 2 0 0 0-2-2H7.5M9 2.8 7.3 4.5 9 6.2" />
</svg>

<style>
  svg {
    display: block;
    flex: none;
  }
</style>
