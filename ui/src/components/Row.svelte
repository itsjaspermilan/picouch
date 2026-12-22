<script lang="ts">
  import type { Snippet } from 'svelte'
  import { cascade } from '../lib/motion'

  let { title, children }: { title?: string; children: Snippet } = $props()
</script>

<section class="row">
  {#if title}<h2>{title}</h2>{/if}
  <div class="track" data-focus-group {@attach cascade}>
    {@render children()}
  </div>
</section>

<style>
  .row {
    scroll-snap-align: start;
  }
  h2 {
    font-size: 28px;
    font-weight: 700;
    margin: 0 var(--safe-x) 4px;
    color: var(--text);
  }
  .track {
    display: flex;
    gap: 36px;
    overflow-x: auto;
    overflow-y: hidden;
    padding: 28px var(--safe-x) 24px;
    scroll-padding-inline: var(--safe-x);
    scroll-snap-type: x mandatory;
    scrollbar-width: none;
  }
</style>
