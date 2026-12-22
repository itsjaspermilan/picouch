<script lang="ts">
  import { img, prefetchItem, type Item } from '../lib/api'
  import { focusable } from '../lib/focus'
  import { cardSubtitle, cardTitle, isMusic, remaining } from '../lib/format'

  let {
    item,
    variant = 'poster',
    onselect,
    onfocus,
    autofocus = false,
    subtitle,
    title,
    description,
    width: widthProp,
    prefetch = true,
  }: {
    item: Item
    variant?: 'poster' | 'landscape'
    onselect: (item: Item) => void
    onfocus?: (item: Item) => void
    autofocus?: boolean
    subtitle?: string
    title?: string
    /** A couple of lines of text under the label, e.g. an episode synopsis. */
    description?: string
    width?: number
    /** Warm the item's page while focus rests here. */
    prefetch?: boolean
  } = $props()

  /** Albums and songs have square covers; artists get a round portrait. */
  const shape = $derived(
    variant === 'poster' && isMusic(item) ? (item.type === 'MusicArtist' ? 'round' : 'square') : variant,
  )
  const width = $derived(widthProp ?? (variant === 'poster' ? 232 : 416))
  const src = $derived(
    variant === 'poster'
      ? img(item.images.poster ?? item.images.thumb, width)
      : img(item.images.thumb ?? item.images.backdrop ?? item.images.poster, width),
  )
  let failed = $state(false)
  const sub = $derived(subtitle ?? (cardSubtitle(item) || remaining(item)))
</script>

<button
  class={['card', shape]}
  data-id={item.id}
  style:--w="{width}px"
  {@attach focusable({ onSelect: () => onselect(item), onFocus: () => {
        onfocus?.(item)
        if (prefetch) prefetchItem(item)
      }, autofocus })}
>
  <div class="art">
    {#if src && !failed}
      <img {src} alt="" loading="lazy" decoding="async" onerror={() => (failed = true)} />
    {:else}
      <span class="fallback">{cardTitle(item)}</span>
    {/if}
    {#if item.played}
      <span class="badge done" aria-label="Watched">✓</span>
    {:else if item.unplayed}
      <span class="badge">{item.unplayed}</span>
    {/if}
    {#if item.progress}
      <span class="progress"><span style:width="{item.progress * 100}%"></span></span>
    {/if}
  </div>
  <div class="label">
    <span class="title">{title ?? cardTitle(item)}</span>
    {#if sub}<span class="sub">{sub}</span>{/if}
    {#if description}<span class="desc">{description}</span>{/if}
  </div>
</button>

<style>
  .card {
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
  .art {
    position: relative;
    border-radius: var(--radius);
    overflow: hidden;
    background: linear-gradient(135deg, #1c212b, #12151c);
    box-shadow: 0 6px 18px rgba(0, 0, 0, 0.25);
    transition:
      transform 220ms var(--ease),
      box-shadow 220ms var(--ease);
  }
  .poster .art {
    aspect-ratio: 2 / 3;
  }
  .landscape .art {
    aspect-ratio: 16 / 9;
  }
  .square .art,
  .round .art {
    aspect-ratio: 1;
  }
  .round .art {
    border-radius: 50%;
  }
  .round .label {
    align-items: center;
    text-align: center;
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
    font-size: 26px;
    font-weight: 700;
    color: var(--text-dim);
  }
  .card:global([data-focused]) .art {
    transform: scale(1.08) translateY(-6px);
    box-shadow:
      0 0 0 4px var(--accent),
      0 24px 48px rgba(0, 0, 0, 0.55);
  }
  .badge {
    position: absolute;
    top: 12px;
    right: 12px;
    min-width: 36px;
    height: 36px;
    padding: 0 8px;
    box-sizing: border-box;
    border-radius: 18px;
    display: grid;
    place-items: center;
    font-size: 18px;
    font-weight: 700;
    background: var(--accent);
    color: var(--accent-text);
  }
  .badge.done {
    background: rgba(0, 0, 0, 0.6);
    color: var(--text);
    backdrop-filter: blur(8px);
  }
  .progress {
    position: absolute;
    left: 16px;
    right: 16px;
    bottom: 14px;
    height: 6px;
    border-radius: 3px;
    background: rgba(255, 255, 255, 0.3);
    overflow: hidden;
  }
  .progress span {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-top: 18px;
    min-height: 2.6em;
    transition: transform 220ms var(--ease);
  }
  .title {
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
  .desc {
    font-size: 18px;
    line-height: 1.4;
    color: var(--text-dim);
    display: -webkit-box;
    -webkit-line-clamp: 3;
    line-clamp: 3;
    -webkit-box-orient: vertical;
    overflow: hidden;
    white-space: normal;
  }
  /* Posters are artwork-first: the title only appears for the focused card. */
  .poster .label {
    opacity: 0;
    transition: opacity 160ms var(--ease);
  }
  .poster:global([data-focused]) .label {
    opacity: 1;
  }
  .card:global([data-focused]) .label {
    transform: translateY(8px);
  }
</style>
