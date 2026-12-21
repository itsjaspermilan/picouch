<script lang="ts">
  import type { DItem, Tile } from '../lib/api'
  import { statusLabel } from '../lib/discover'

  /** Title, metadata and synopsis for whatever is focused in Discover. */
  let { item, tile }: { item: DItem | null; tile?: Tile | null } = $props()

  const meta = $derived.by(() => {
    if (!item) return []
    const upcoming = item.date && new Date(item.date) > new Date()
    return [
      upcoming
        ? `Coming ${new Date(item.date + 'T12:00:00').toLocaleDateString('en-GB', { day: 'numeric', month: 'long', year: 'numeric' })}`
        : item.year
          ? String(item.year)
          : '',
      item.type === 'tv' ? 'Series' : item.type === 'movie' ? 'Movie' : '',
      ...(item.genres ?? []).slice(0, 2),
    ].filter(Boolean)
  })
  const status = $derived(item ? statusLabel(item) : '')
</script>

<div class="hero">
  {#if tile}
    {#key tile.src}
      <div class="content">
        <p class="kicker">{tile.src === 'surprise' ? 'Feeling lucky?' : 'Explore'}</p>
        <h1>{tile.title}</h1>
        {#if tile.caption}<p class="caption">{tile.caption}</p>{/if}
      </div>
    {/key}
  {:else if item}
    {#key item.key}
      <div class="content">
        <h1>{item.title}</h1>
        <p class="meta">
          {#each meta as m, i (i)}<span>{m}</span>{/each}
          {#if item.score}<span class="score">★ {item.score.toFixed(1)}</span>{/if}
          {#if status}<span class={['status', item.status, { bad: item.request === 'declined' }]}>{status}</span>{/if}
        </p>
        {#if item.overview}<p class="overview">{item.overview}</p>{/if}
      </div>
    {/key}
  {/if}
</div>

<style>
  .hero {
    height: 100%;
    padding: 0 var(--safe-x) 28px;
    box-sizing: border-box;
    display: flex;
    align-items: flex-end;
    max-width: 1080px;
  }
  .content {
    display: flex;
    flex-direction: column;
    gap: 16px;
    animation: hero-in 420ms var(--ease);
  }
  @keyframes hero-in {
    from {
      opacity: 0;
      transform: translateY(10px);
    }
  }
  h1 {
    font-size: 64px;
    font-weight: 800;
    letter-spacing: -1.5px;
    line-height: 1.05;
    text-wrap: balance;
  }
  .kicker,
  .caption {
    font-family: var(--mono);
    font-size: 18px;
    letter-spacing: 2px;
    color: var(--accent);
    text-transform: uppercase;
  }
  .caption {
    color: var(--text-dim);
  }
  .meta {
    display: flex;
    gap: 18px;
    align-items: center;
    font-size: 22px;
    color: var(--text-dim);
  }
  .meta span:first-child {
    color: var(--text);
  }
  .score {
    color: var(--accent);
  }
  .status {
    font-size: 16px;
    font-weight: 700;
    padding: 3px 12px;
    border-radius: 999px;
    background: var(--accent);
    color: var(--accent-text);
  }
  .status.available,
  .status.partial {
    background: rgb(46, 160, 92);
    color: white;
  }
  .status.bad {
    background: var(--danger);
    color: white;
  }
  .overview {
    font-size: 22px;
    line-height: 1.5;
    color: #c9ced8;
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
</style>
