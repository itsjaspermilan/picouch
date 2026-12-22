<script lang="ts">
  import { cascade } from '../lib/motion'
  import { untrack } from 'svelte'
  import { keep, library, type BrowseKind, type BrowseSort, type Item } from '../lib/api'
  import { focusable } from '../lib/focus'
  import { openItem } from '../lib/open'
  import Card from './Card.svelte'
  import Spinner from './Spinner.svelte'

  let { kind }: { kind: BrowseKind } = $props()

  const sorts: { id: BrowseSort; label: string }[] = [
    { id: 'added', label: 'Recently Added' },
    { id: 'name', label: 'A–Z' },
    { id: 'year', label: 'Release Year' },
    { id: 'rating', label: 'Top Rated' },
  ]
  const pageSize = 70

  let sort = $state<BrowseSort>('added')
  let unwatched = $state(false)
  let items = $state<Item[]>([])
  let total = $state(0)
  let loading = $state(false)
  let error = $state('')
  let generation = 0

  async function reload() {
    const gen = ++generation
    error = ''
    const opts = { sort, unwatched, limit: pageSize }
    const cached = library.browse.peek(kind, opts)
    items = cached?.items ?? []
    total = cached?.total ?? 0
    if (!cached) return more(gen)
    // Seen before: it's already on screen; refresh the first page quietly.
    try {
      const page = await library.browse(kind, opts)
      if (gen !== generation) return
      items = keep(items, [...page.items, ...items.slice(page.items.length)])
      total = page.total
    } catch {
      // Keep showing what we have.
    }
  }

  async function more(gen = generation) {
    if (loading && gen === generation) return
    loading = true
    try {
      const page = await library.browse(kind, { sort, unwatched, start: items.length, limit: pageSize })
      if (gen !== generation) return
      items = [...items, ...page.items]
      total = page.total
    } catch (e) {
      if (gen === generation) error = (e as Error).message
    } finally {
      if (gen === generation) loading = false
    }
  }

  $effect(() => {
    void sort
    void unwatched
    void kind
    untrack(reload)
  })

  function focused(index: number) {
    if (index > items.length - 21 && items.length < total) more()
  }
</script>

<div class="library">
  <div class="filters" data-focus-group>
    {#each sorts as s (s.id)}
      <button class={['chip', { on: sort === s.id }]} {@attach focusable({ onSelect: () => (sort = s.id) })}>
        {s.label}
      </button>
    {/each}
    <span class="sep"></span>
    <button class={['chip', { on: unwatched }]} {@attach focusable({ onSelect: () => (unwatched = !unwatched) })}>
      {unwatched ? '● ' : ''}Unwatched
    </button>
    <span class="count">{total ? `${total} ${kind === 'movies' ? 'movies' : 'shows'}` : ''}</span>
  </div>

  <div class="scroller">
    {#if error}
      <p class="error">{error}</p>
    {:else if !items.length && loading}
      <div class="center"><Spinner /></div>
    {:else if !items.length}
      <p class="empty">Nothing here{unwatched ? ' you haven’t watched' : ''}.</p>
    {:else}
      <div class="grid" data-focus-group {@attach cascade}>
        {#each items as it, i (it.id)}
          <Card item={it} width={210} onselect={openItem} onfocus={() => focused(i)} />
        {/each}
      </div>
    {/if}
  </div>
</div>

<style>
  .library {
    height: 100%;
    display: grid;
    grid-template-rows: auto 1fr;
    min-height: 0;
  }
  .filters {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 36px var(--safe-x) 8px;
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
  .sep {
    width: 2px;
    height: 28px;
    background: var(--surface-strong);
    margin: 0 8px;
  }
  .count {
    margin-left: auto;
    font-family: var(--mono);
    font-size: 18px;
    color: var(--text-dim);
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
    padding: 32px var(--safe-x) 80px;
  }
  .center,
  .empty,
  .error {
    padding: 80px var(--safe-x);
    color: var(--text-dim);
  }
  .error {
    color: var(--danger);
  }
</style>
