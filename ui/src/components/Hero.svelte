<script lang="ts">
  import { img, type Item } from '../lib/api'
  import { airing, duration, episodeCode, remaining, timeRange, years } from '../lib/format'

  /** Title, metadata and synopsis for the focused item, shown above the rows. */
  let { item }: { item: Item | null } = $props()

  const meta = $derived.by(() => {
    if (!item) return []
    if (item.live) {
      const start = new Date(item.live.start)
      const end = new Date(item.live.end)
      return [item.live.channel, timeRange(start, end), airing(start, end, new Date())]
    }
    if (item.type === 'Episode') return [episodeCode(item), item.name, item.position ? remaining(item) : duration(item.runtime)]
    if (item.type === 'Season') return [item.name, years(item)]
    return [
      years(item),
      item.type === 'Series' ? (item.childCount ? `${item.childCount} Season${item.childCount === 1 ? '' : 's'}` : '') : duration(item.runtime),
      ...(item.genres ?? []).slice(0, 2),
    ]
  })
  const title = $derived(item?.type === 'Episode' || item?.type === 'Season' ? (item.seriesName ?? item.name) : item?.name)
</script>

<div class="hero">
  {#if item}
    {#key item.id}
      <div class="content">
        {#if item.images.logo}
          <img class="logo" src={img(item.images.logo, 520)} alt={title} />
        {:else}
          <h1>{title}</h1>
        {/if}
        <p class="meta">
          {#each meta.filter(Boolean) as m, i (i)}<span>{m}</span>{/each}
          {#if item.rating}<span class="boxed">{item.rating}</span>{/if}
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
  .logo {
    max-width: 520px;
    max-height: 150px;
    object-fit: contain;
    object-position: left bottom;
    align-self: flex-start;
    filter: drop-shadow(0 4px 24px rgba(0, 0, 0, 0.5));
  }
  h1 {
    font-size: 64px;
    font-weight: 800;
    letter-spacing: -1.5px;
    line-height: 1.05;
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
  .boxed {
    font-size: 16px;
    font-weight: 700;
    padding: 1px 8px;
    border: 2px solid currentColor;
    border-radius: 6px;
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
