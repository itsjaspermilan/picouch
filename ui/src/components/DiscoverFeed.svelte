<script lang="ts">
  import { onMount } from 'svelte'
  import { ApiError, discover, keep, markStale, seerr, tmdb, type DItem, type DRow, type Tile } from '../lib/api'
  import { onEvent } from '../lib/input'
  import Backdrop from './Backdrop.svelte'
  import Button from './Button.svelte'
  import DiscoverHero from './DiscoverHero.svelte'
  import LazyRow from './LazyRow.svelte'
  import SeerrSetup from './SeerrSetup.svelte'
  import Spinner from './Spinner.svelte'

  let rows = $state<DRow[] | null>(null)
  let setup = $state(false)
  let error = $state('')
  let focused = $state<DItem | null>(null)
  let focusedTile = $state<Tile | null>(null)
  let generation = $state(0)

  // Last visit's rows show straight away; load() refreshes them quietly.
  function fromCache() {
    const st = seerr.status.peek()
    if (st && !st.configured) {
      setup = true
      return
    }
    const cachedRows = discover.rows.peek()
    if (!cachedRows) return
    rows = cachedRows
    focused = discover.list.peek('trending')?.items[0] ?? null
  }

  async function load() {
    if (error) rows = null
    error = ''
    try {
      const st = await seerr.status()
      if (!st.configured) {
        setup = true
        return
      }
      setup = false
      const fresh = await discover.rows()
      // New rows remount the feed; the same rows keep their place and focus.
      if (rows === null || keep(rows, fresh) !== rows) {
        rows = fresh
        generation++
      }
      // Something to look at before the first row is focused.
      discover
        .list('trending')
        .then((l) => (focused ??= l.items[0] ?? null))
        .catch(() => {})
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) setup = true
      else if (rows === null) {
        error = (e as Error).message
        rows = []
      }
    }
  }

  onMount(() => {
    fromCache()
    load()
    // Another device (or the phone remote) may connect Seerr.
    return onEvent('seerr', () => {
      markStale()
      load()
    })
  })

  function onfocusitem(item: DItem | null, tile?: Tile) {
    if (item) {
      focused = item
      focusedTile = null
    } else if (tile) focusedTile = tile
  }

  const backdrop = $derived(
    focusedTile ? tmdb(focusedTile.image, 1280, 'backdrop') : tmdb(focused?.backdrop, 1280, 'backdrop'),
  )
</script>

{#if setup}
  <SeerrSetup onconnected={load} />
{:else}
  <Backdrop url={backdrop} />

  <div class="feed">
    <DiscoverHero item={focused} tile={focusedTile} />

    <div class="rows" data-scroller>
      {#if rows === null}
        <div class="center"><Spinner /></div>
      {:else if error}
        <div class="center">
          <p>{error}</p>
          <Button label="Try again" onselect={load} />
        </div>
      {:else}
        {#key generation}
          {#each rows as row, i (row.id)}
            <LazyRow {row} {onfocusitem} eager={i < 3} />
          {/each}
        {/key}
      {/if}
    </div>
  </div>
{/if}

<style>
  .feed {
    position: relative;
    height: 100%;
    display: grid;
    grid-template-rows: 1fr 560px;
  }
  .rows {
    overflow-y: auto;
    overflow-x: hidden;
    scroll-snap-type: y mandatory;
    scrollbar-width: none;
    padding-bottom: 600px;
    box-sizing: border-box;
  }
  .center {
    height: 400px;
    display: flex;
    flex-direction: column;
    gap: 24px;
    align-items: center;
    justify-content: center;
    color: var(--text-dim);
    text-align: center;
    padding: 0 var(--safe-x);
    font-size: 26px;
  }
</style>
