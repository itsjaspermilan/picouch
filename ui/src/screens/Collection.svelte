<script lang="ts">
  import { cascade } from '../lib/motion'
  import { untrack } from 'svelte'
  import { discover, keep, tmdb, type DItem, type DSort } from '../lib/api'
  import { openDItem } from '../lib/discover'
  import { focusable } from '../lib/focus'
  import Backdrop from '../components/Backdrop.svelte'
  import DiscoverCard from '../components/DiscoverCard.svelte'
  import Spinner from '../components/Spinner.svelte'

  /** Everything in a discover source as a wall of posters you can re-sort. */
  let {
    src,
    title,
    caption,
    image,
    logo,
  }: { src: string; title: string; caption?: string; image?: string; logo?: string } = $props()

  const sortable = $derived(/^(popular|gems|top|genre|studio|network|mood|world|decade):/.test(src))
  const sorts: { id: DSort; label: string }[] = [
    { id: 'popular', label: 'Popular' },
    { id: 'top', label: 'Top rated' },
    { id: 'new', label: 'Newest' },
  ]

  let sort = $state<DSort>('popular')
  let items = $state<DItem[]>([])
  let page = 0
  let pages = 1
  let loading = $state(false)
  let error = $state('')
  let focused = $state<DItem | null>(null)
  /** Sort chips wait for the first page so focus starts on the grid. */
  let started = $state(false)
  let generation = 0

  async function more(gen = generation) {
    if (loading || page >= pages) return
    loading = true
    try {
      const res = await discover.list(src, page + 1, sortable ? sort : undefined)
      if (gen !== generation) return
      const seen = new Set(items.map((i) => i.key))
      items = [...items, ...res.items.filter((i) => !seen.has(i.key))]
      started = true
      page = res.page
      pages = res.pages
      // Some pages are all filtered out (no artwork); keep going so the wall fills.
      if (!res.items.length && page < pages && page < 20) {
        loading = false
        return more(gen)
      }
    } catch (e) {
      if (gen === generation) error = (e as Error).message
    } finally {
      if (gen === generation) loading = false
    }
  }

  $effect(() => {
    void sort
    untrack(() => {
      const gen = ++generation
      error = ''
      loading = false
      const cached = discover.list.peek(src, 1, sortable ? sort : undefined)
      if (!cached?.items.length) {
        items = []
        page = 0
        pages = 1
        more()
        return
      }
      // Seen before: show it now and refresh the first page underneath.
      items = cached.items
      page = cached.page
      pages = cached.pages
      started = true
      discover
        .list(src, 1, sortable ? sort : undefined)
        .then((res) => {
          if (gen !== generation) return
          const keys = new Set(res.items.map((i) => i.key))
          items = keep(items, [...res.items, ...items.slice(cached.items.length).filter((i) => !keys.has(i.key))])
        })
        .catch(() => {})
    })
  })

  function onfocus(i: number) {
    focused = items[i]
    if (i > items.length - 22) more()
  }

  const backdrop = $derived(tmdb(focused?.backdrop ?? image, 1280, 'backdrop'))
</script>

<div class="collection">
  <Backdrop url={backdrop} dim={0.85} />
  <div class="layout">
    <header>
      <div class="heading">
        {#if logo}
          <img class="logo" src={tmdb(logo, 300, 'logo')} alt={title} />
        {:else}
          <h1>{title}</h1>
        {/if}
        {#if caption}<p class="caption">{caption}</p>{/if}
      </div>
      {#if sortable && started}
        <div class="sorts" data-focus-group>
          {#each sorts as s (s.id)}
            <button class={['chip', { on: sort === s.id }]} {@attach focusable({ onSelect: () => (sort = s.id) })}>
              {s.label}
            </button>
          {/each}
        </div>
      {/if}
      <div class="focused">
        {#if focused}
          <span class="ftitle">{focused.title}</span>
          <span class="fmeta">
            {[focused.year, focused.type === 'tv' ? 'Series' : 'Movie', ...(focused.genres ?? []).slice(0, 2)]
              .filter(Boolean)
              .join('  ·  ')}
            {#if focused.score}<span class="score">★ {focused.score.toFixed(1)}</span>{/if}
          </span>
        {/if}
      </div>
    </header>

    <div class="scroller">
      {#if error && !items.length}
        <p class="hint error">{error}</p>
      {:else if !items.length && loading}
        <div class="hint"><Spinner /></div>
      {:else if !items.length}
        <p class="hint">Nothing here yet.</p>
      {:else}
        <div class="grid" data-focus-group {@attach cascade}>
          {#each items as it, i (it.key)}
            <DiscoverCard item={it} width={210} autofocus={i === 0} onselect={openDItem} onfocus={() => onfocus(i)} />
          {/each}
        </div>
        {#if loading}<div class="tail"><Spinner /></div>{/if}
      {/if}
    </div>
  </div>
</div>

<style>
  .collection {
    position: absolute;
    inset: 0;
  }
  .layout {
    position: absolute;
    inset: 0;
    display: grid;
    grid-template-rows: auto 1fr;
  }
  header {
    display: grid;
    grid-template-columns: auto auto 1fr;
    align-items: end;
    gap: 48px;
    padding: 56px var(--safe-x) 8px;
  }
  .heading {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  h1 {
    font-size: 56px;
    font-weight: 800;
    letter-spacing: -1px;
    line-height: 1;
  }
  .logo {
    max-height: 72px;
    max-width: 360px;
    object-fit: contain;
    object-position: left bottom;
    filter: brightness(0) invert(1);
  }
  .caption {
    font-family: var(--mono);
    font-size: 16px;
    letter-spacing: 2px;
    color: var(--accent);
  }
  .sorts {
    display: flex;
    gap: 12px;
    padding-bottom: 4px;
  }
  .chip {
    font: inherit;
    font-size: 20px;
    font-weight: 600;
    color: var(--text-dim);
    background: var(--surface);
    border: 0;
    border-radius: 999px;
    padding: 10px 22px;
    transition:
      background 160ms var(--ease),
      color 160ms var(--ease),
      transform 160ms var(--ease);
  }
  .chip.on {
    color: var(--accent);
  }
  .chip:global([data-focused]) {
    background: var(--text);
    color: var(--bg);
    transform: scale(1.06);
  }
  .focused {
    justify-self: end;
    text-align: right;
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
    max-width: 640px;
  }
  .focused {
    text-shadow: 0 2px 12px rgba(0, 0, 0, 0.8);
  }
  .ftitle {
    font-size: 30px;
    font-weight: 700;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .fmeta {
    font-size: 20px;
    color: #d5d9e0;
  }
  .score {
    color: var(--accent);
    margin-left: 12px;
  }
  .scroller {
    overflow-y: auto;
    scrollbar-width: none;
    min-height: 0;
    scroll-padding-block: 40px 60px;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(7, 210px);
    justify-content: space-between;
    gap: 8px 0;
    padding: 32px var(--safe-x) 40px;
  }
  .hint,
  .tail {
    padding: 80px var(--safe-x);
    color: var(--text-dim);
    display: flex;
    justify-content: center;
  }
  .error {
    color: var(--danger);
  }
</style>
