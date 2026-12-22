<script lang="ts">
  import { prefetchDItem, tmdb, type DItem } from '../lib/api'
  import { releaseLabel, statusLabel } from '../lib/discover'
  import { focusable } from '../lib/focus'

  let {
    item,
    variant = 'poster',
    rank,
    onselect,
    onfocus,
    width: widthProp,
    autofocus = false,
  }: {
    item: DItem
    variant?: 'poster' | 'landscape' | 'ranked'
    /** 1-based position, for ranked rows. */
    rank?: number
    onselect: (item: DItem) => void
    onfocus?: (item: DItem) => void
    width?: number
    autofocus?: boolean
  } = $props()

  const width = $derived(widthProp ?? (variant === 'landscape' ? 416 : 232))
  const src = $derived(
    variant === 'landscape'
      ? (tmdb(item.backdrop, width, 'backdrop') ?? tmdb(item.poster, width))
      : item.type === 'person'
        ? tmdb(item.poster, width, 'profile')
        : tmdb(item.poster ?? item.backdrop, width),
  )
  let failed = $state(false)
  const badge = $derived(statusLabel(item))
  const sub = $derived(item.role || releaseLabel(item) || (item.type === 'tv' ? 'Series' : ''))
  const upcoming = $derived(!!item.date && new Date(item.date) > new Date())
</script>

<button
  class={['dcard', variant, { person: item.type === 'person' }]}
  data-key={item.key}
  style:--w="{width}px"
  {@attach focusable({ onSelect: () => onselect(item), onFocus: () => {
        onfocus?.(item)
        prefetchDItem(item)
      }, autofocus })}
>
  {#if variant === 'ranked' && rank}
    <span class="rank" aria-hidden="true">{rank}</span>
  {/if}
  <div class="art">
    {#if src && !failed}
      <img {src} alt="" loading="lazy" decoding="async" onerror={() => (failed = true)} />
    {:else}
      <span class="fallback">{item.title}</span>
    {/if}
    {#if variant === 'landscape'}
      <div class="caption">
        <span class="title">{item.title}</span>
        {#if upcoming}<span class="date">{releaseLabel(item)}</span>{/if}
      </div>
    {/if}
    {#if badge}
      <span class={['badge', item.request === 'declined' || item.request === 'failed' ? 'bad' : item.status]}>
        {#if item.status === 'available' && !item.request}✓{:else if item.status === 'processing'}↓{:else if item.status === 'requested'}◷{/if}
        {badge}
      </span>
    {/if}
  </div>
  {#if variant !== 'landscape'}
    <div class="label">
      <span class="title">{item.title}</span>
      {#if sub}<span class="sub">{sub}</span>{/if}
    </div>
  {/if}
</button>

<style>
  .dcard {
    position: relative;
    flex: none;
    width: var(--w);
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
    scroll-snap-align: start;
  }
  .ranked {
    width: calc(var(--w) + 120px);
    padding-left: 120px;
  }
  .rank {
    position: absolute;
    left: -6px;
    bottom: 54px;
    font-family: var(--mono);
    font-size: 220px;
    font-weight: 800;
    line-height: 0.8;
    letter-spacing: -18px;
    color: transparent;
    -webkit-text-stroke: 3px rgba(255, 255, 255, 0.32);
    transition:
      -webkit-text-stroke-color 220ms var(--ease),
      transform 220ms var(--ease);
  }
  .ranked:global([data-focused]) .rank {
    -webkit-text-stroke-color: var(--accent);
    transform: translateX(-8px);
  }
  .art {
    position: relative;
    border-radius: var(--radius);
    overflow: hidden;
    background: linear-gradient(135deg, #1c212b, #12151c);
    box-shadow: 0 6px 18px rgba(0, 0, 0, 0.25);
    aspect-ratio: 2 / 3;
    transition:
      transform 220ms var(--ease),
      box-shadow 220ms var(--ease);
  }
  .landscape .art {
    aspect-ratio: 16 / 9;
  }
  .person .art {
    border-radius: 50%;
    aspect-ratio: 1;
  }
  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  .fallback {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
    padding: 20px;
    text-align: center;
    font-size: 24px;
    font-weight: 700;
    color: var(--text-dim);
  }
  .dcard:global([data-focused]) .art {
    transform: scale(1.08) translateY(-6px);
    box-shadow:
      0 0 0 4px var(--accent),
      0 24px 48px rgba(0, 0, 0, 0.55);
  }
  .caption {
    position: absolute;
    inset: auto 0 0 0;
    padding: 48px 20px 16px;
    display: flex;
    align-items: flex-end;
    justify-content: space-between;
    gap: 12px;
    background: linear-gradient(0deg, rgba(0, 0, 0, 0.85), transparent);
  }
  .caption .title {
    font-size: 24px;
    font-weight: 700;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    text-shadow: 0 2px 8px rgba(0, 0, 0, 0.6);
  }
  .date {
    flex: none;
    font-family: var(--mono);
    font-size: 16px;
    font-weight: 600;
    padding: 4px 10px;
    border-radius: 8px;
    background: var(--accent);
    color: var(--accent-text);
  }
  .badge {
    position: absolute;
    top: 12px;
    right: 12px;
    padding: 5px 12px;
    border-radius: 999px;
    font-size: 15px;
    font-weight: 700;
    letter-spacing: 0.2px;
    background: rgba(10, 12, 16, 0.72);
    backdrop-filter: blur(10px);
    color: var(--text);
  }
  .badge.available {
    background: rgba(46, 160, 92, 0.92);
  }
  .badge.partial {
    background: rgba(46, 160, 92, 0.7);
  }
  .badge.requested,
  .badge.processing {
    background: var(--accent);
    color: var(--accent-text);
  }
  .badge.bad {
    background: rgba(200, 60, 60, 0.9);
  }
  .label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-top: 18px;
    min-height: 2.6em;
    opacity: 0;
    transition:
      opacity 160ms var(--ease),
      transform 220ms var(--ease);
  }
  .dcard:global([data-focused]) .label {
    opacity: 1;
    transform: translateY(8px);
  }
  .person .label {
    opacity: 1;
    text-align: center;
  }
  .label .title {
    font-size: 22px;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sub {
    font-size: 19px;
    color: var(--text-dim);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
</style>
