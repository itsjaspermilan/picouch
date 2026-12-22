<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import { discover, keep, markStale, type DItem, type DRow, type Tile as TileT } from '../lib/api'
  import { openDItem, openTile } from '../lib/discover'
  import { focusable } from '../lib/focus'
  import { reveal } from '../lib/reveal'
  import { onEvent } from '../lib/input'
  import { nav } from '../lib/nav.svelte'
  import Collection from '../screens/Collection.svelte'
  import DiscoverCard from './DiscoverCard.svelte'
  import Row from './Row.svelte'
  import Tile from './Tile.svelte'

  let {
    row,
    onfocusitem,
    eager = false,
  }: {
    row: DRow
    onfocusitem?: (item: DItem | null, tile?: TileT) => void
    /** Load straight away instead of when scrolled near. */
    eager?: boolean
  } = $props()

  const maxItems = $derived(row.style === 'ranked' ? 10 : 80)
  const isTiles = $derived(row.style === 'tiles' || row.style === 'brands')
  const seeAll = $derived(!isTiles && row.style !== 'ranked' && row.src !== 'requests')

  // Rows seen before fill in straight away and refresh once they come into view.
  const cachedTiles = untrack(() => (isTiles ? discover.tiles.peek(row.src.replace(/^tiles:/, '')) : undefined))
  const cachedList = untrack(() => (isTiles ? undefined : discover.list.peek(row.src, 1)))
  let items = $state<DItem[]>(untrack(() => cachedList?.items.slice(0, maxItems) ?? []))
  let tiles = $state<TileT[]>(cachedTiles ?? [])
  let page = cachedList?.page ?? 0
  let pages = $state(cachedList?.pages ?? 1)
  let phase = $state<'idle' | 'loading' | 'done' | 'empty'>(
    cachedTiles?.length || cachedList?.items.length ? 'done' : 'idle',
  )
  let el: HTMLElement

  async function load(reset = false) {
    if (phase === 'loading') return
    const wasEmpty = !items.length && !tiles.length
    phase = 'loading'
    try {
      if (isTiles) {
        tiles = keep(tiles, await discover.tiles(row.src.replace(/^tiles:/, '')))
      } else {
        if (reset) page = 0
        const res = await discover.list(row.src, page + 1)
        const seen = new Set(reset ? [] : items.map((i) => i.key))
        const fresh = res.items.filter((i) => !seen.has(i.key))
        items = keep(items, (reset ? fresh : [...items, ...fresh]).slice(0, maxItems))
        page = res.page
        pages = res.pages
      }
    } catch {
      // A row that can't load just stays out of the way.
    }
    phase = items.length || tiles.length ? 'done' : wasEmpty ? 'empty' : 'done'
    // The row may have changed height under the focus; keep it in view.
    requestAnimationFrame(() => {
      const f = document.activeElement
      if (f instanceof HTMLElement && el?.contains(f)) reveal(f)
    })
  }

  onMount(() => {
    const revalidate = phase === 'done'
    if (eager) load(revalidate)
    else {
      const io = new IntersectionObserver(
        (entries) => {
          if (entries.some((e) => e.isIntersecting)) {
            io.disconnect()
            load(revalidate)
          }
        },
        { root: el.closest('[data-scroller]'), rootMargin: '900px 0px' },
      )
      io.observe(el)
      return () => io.disconnect()
    }
  })

  // Statuses in "Your requests" change as downloads finish.
  onMount(() =>
    onEvent('requests', () => {
      if (row.src !== 'requests') return
      markStale()
      load(true)
    }),
  )

  function focused(index: number) {
    onfocusitem?.(items[index])
    if (index >= items.length - 6 && page < pages && items.length < maxItems && phase !== 'loading') load()
  }

  function openAll() {
    nav.push(Collection, { src: row.src, title: row.title })
  }
</script>

<div class={['lazy', row.style, { gone: phase === 'empty' }]} bind:this={el}>
  {#if phase !== 'empty'}
    <Row title={row.title}>
      {#if isTiles}
        {#each tiles as t (t.src)}
          <Tile
            tile={t}
            variant={row.style === 'brands' ? 'brand' : 'tile'}
            onselect={openTile}
            onfocus={(t) => onfocusitem?.(null, t)}
          />
        {/each}
      {:else}
        {#each items as it, i (it.key)}
          <DiscoverCard
            item={it}
            variant={row.style === 'ranked' ? 'ranked' : row.style === 'landscape' ? 'landscape' : 'poster'}
            rank={i + 1}
            onselect={openDItem}
            onfocus={() => focused(i)}
          />
        {/each}
        {#if seeAll && items.length >= 10}
          <button class={['more', row.style]} {@attach focusable({ onSelect: openAll, onFocus: () => onfocusitem?.(null) })}>
            <span class="arrow">→</span>
            <span>See all</span>
          </button>
        {/if}
      {/if}
      {#if !items.length && !tiles.length}
        {#each { length: 7 }, i (i)}
          <div class={['ghost', row.style]}></div>
        {/each}
      {/if}
    </Row>
  {/if}
</div>

<style>
  .gone {
    height: 0;
    overflow: hidden;
  }
  .ghost {
    flex: none;
    width: 232px;
    aspect-ratio: 2 / 3;
    border-radius: var(--radius);
    background: linear-gradient(100deg, var(--surface) 30%, var(--surface-strong) 50%, var(--surface) 70%);
    background-size: 300% 100%;
    animation: shimmer 1.6s linear infinite;
    margin-bottom: calc(2.6em + 18px);
  }
  .ghost.ranked {
    margin-left: 120px;
  }
  .ghost.landscape {
    width: 416px;
    aspect-ratio: 16 / 9;
    margin-bottom: 0;
  }
  .ghost.tiles {
    width: 400px;
    aspect-ratio: 16 / 9;
    margin-bottom: 0;
  }
  .ghost.brands {
    width: 300px;
    aspect-ratio: 16 / 9;
    margin-bottom: 0;
  }
  @keyframes shimmer {
    from {
      background-position: 100% 0;
    }
    to {
      background-position: -50% 0;
    }
  }
  .more {
    flex: none;
    width: 232px;
    aspect-ratio: 2 / 3;
    border: 0;
    border-radius: var(--radius);
    background: var(--surface);
    color: var(--text-dim);
    font: inherit;
    font-size: 22px;
    font-weight: 600;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 12px;
    scroll-snap-align: start;
    transition:
      transform 220ms var(--ease),
      background 220ms var(--ease),
      color 220ms var(--ease);
  }
  .more.landscape {
    width: 260px;
    aspect-ratio: 260 / 234;
  }
  .more .arrow {
    font-size: 48px;
  }
  .more:global([data-focused]) {
    background: var(--text);
    color: var(--bg);
    transform: scale(1.06);
  }
</style>
