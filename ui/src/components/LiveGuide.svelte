<script lang="ts">
  import { onMount } from 'svelte'
  import { channelItem, guideHours as hours, img, keep, library, live, type LiveChannel, type LiveGuide } from '../lib/api'
  import { focusEngine, focusable } from '../lib/focus'
  import { airing, timeOfDay, timeRange } from '../lib/format'
  import { cellAt, cells, slot, type Cell } from '../lib/guide'
  import { onKey, type Key } from '../lib/input'
  import { play } from '../lib/open'
  import { toast } from '../lib/toast.svelte'
  import Button from './Button.svelte'
  import Spinner from './Spinner.svelte'

  /** How much of the guide fits on screen. */
  const span = 2 * 60 * 60_000
  const rowH = 88

  let guide = $state<LiveGuide | null>(live.guide.peek(hours) ?? null)
  let error = $state('')
  let favouritesOnly = $state(false)
  let now = $state(Date.now())
  /** The selected channel, and the moment we're looking at on its row. */
  let selId = $state('')
  let selTime = $state(Date.now())
  let wantView = $state(0)
  let top = $state(0)
  let bodyH = $state(0)
  let root: HTMLElement
  let grid = $state<HTMLElement>()

  const gStart = $derived(guide ? Date.parse(guide.start) : now)
  const gEnd = $derived(guide ? Math.max(Date.parse(guide.end), gStart + span) : now + span)
  const shown = $derived(guide ? (favouritesOnly ? guide.channels.filter((c) => c.favorite) : guide.channels) : [])
  const selRow = $derived(Math.max(0, shown.findIndex((c) => c.id === selId)))
  const channel = $derived<LiveChannel | undefined>(shown[selRow])
  /** Each row's cells, worked out as rows come into view; starts over when the guide changes. */
  const rowCells = $derived.by(() => {
    void [guide?.channels, gStart, gEnd]
    return new Map<string, Cell[]>()
  })
  const visibleRows = $derived(Math.max(1, Math.floor(bodyH / rowH)))
  const viewStart = $derived(Math.min(Math.max(wantView, gStart), gEnd - span))
  const selCells = $derived(channel ? cellsOf(channel) : [])
  const selCell = $derived<Cell | undefined>(selCells[cellAt(selCells, Math.max(selTime, now, gStart))])
  const program = $derived(selCell?.program ?? null)
  const range = $derived.by(() => {
    const from = Math.max(0, top - 2)
    return shown.slice(from, top + visibleRows + 2).map((ch, i) => ({ ch, i: from + i }))
  })
  const ticks = $derived.by(() => {
    const out: number[] = []
    for (let t = gStart; t < gEnd; t += slot) out.push(t)
    return out
  })
  /** Positions on the guide strip, which is as wide as the whole guide and slides under the window. */
  const pct = (ms: number) => `${(ms / (gEnd - gStart)) * 100}%`
  const stripWidth = $derived(`${((gEnd - gStart) / span) * 100}%`)
  const shift = $derived(`${(-(viewStart - gStart) / (gEnd - gStart)) * 100}%`)

  function cellsOf(ch: LiveChannel): Cell[] {
    let c = rowCells.get(ch.id)
    if (!c) rowCells.set(ch.id, (c = cells(ch, gStart, gEnd)))
    return c
  }

  async function load() {
    try {
      const fresh = await live.guide(hours)
      error = ''
      guide = guide ? keep(guide, fresh) : fresh
    } catch (e) {
      if (guide?.channels.length) return
      error = (e as Error).message
    }
  }

  // Start on the channel you watched last.
  $effect(() => {
    if (selId || !guide?.channels.length) return
    const last = guide.channels.filter((c) => c.lastPlayed).sort((a, b) => b.lastPlayed!.localeCompare(a.lastPlayed!))[0]
    select(last ?? guide.channels[0])
  })

  // Keep the selected row in view.
  $effect(() => {
    if (selRow < top) top = selRow
    else if (selRow >= top + visibleRows) top = selRow - visibleRows + 1
    top = Math.max(0, Math.min(top, shown.length - visibleRows))
  })

  function select(ch: LiveChannel | undefined) {
    if (ch) selId = ch.id
  }

  /** Moves along the row to a cell, scrolling the guide so it's in view with half an hour before it. */
  function moveTo(cell: Cell) {
    selTime = Math.max(cell.start, gStart)
    if (cell.start < viewStart || cell.start >= viewStart + span - slot) {
      wantView = Math.floor(cell.start / slot) * slot - (cell.start < viewStart ? 0 : slot)
    }
  }

  function key(k: Key): boolean {
    if (!grid || focusEngine.current !== grid || !channel) return false
    const i = selCell ? selCells.indexOf(selCell) : -1
    switch (k) {
      case 'up':
        if (selRow === 0) return false
        select(shown[selRow - 1])
        return true
      case 'down':
        select(shown[Math.min(shown.length - 1, selRow + 1)])
        return true
      case 'previous':
        select(shown[Math.max(0, selRow - visibleRows)])
        return true
      case 'next':
        select(shown[Math.min(shown.length - 1, selRow + visibleRows)])
        return true
      case 'left':
        if (i > 0) moveTo(selCells[i - 1])
        return true
      case 'right':
        if (i >= 0 && i < selCells.length - 1) moveTo(selCells[i + 1])
        return true
      case 'menu':
        toggleFavourite(channel)
        return true
    }
    return false
  }

  async function toggleFavourite(ch: LiveChannel) {
    const favorite = !ch.favorite
    try {
      await library.setFavorite(ch.id, favorite)
      if (guide) {
        guide.channels = guide.channels.map((c) => (c.id === ch.id ? { ...c, favorite } : c))
      }
      toast.show(favorite ? `Added ${ch.name} to Favourites` : `Removed ${ch.name} from Favourites`)
    } catch (e) {
      toast.show((e as Error).message)
    }
  }

  function setFilter(on: boolean) {
    favouritesOnly = on
    // Stay on the same channel if it's still listed.
    if (!shown.some((c) => c.id === selId)) select(shown[0])
  }

  onMount(() => {
    load()
    const tick = setInterval(() => (now = Date.now()), 30_000)
    // The guide moves on every half hour, and new programmes get listed.
    const refresh = setInterval(load, 5 * 60_000)
    const onVisible = () => document.visibilityState === 'visible' && load()
    document.addEventListener('visibilitychange', onVisible)
    const off = onKey(key, root)
    return () => {
      clearInterval(tick)
      clearInterval(refresh)
      document.removeEventListener('visibilitychange', onVisible)
      off()
    }
  })
</script>

<div class="live" bind:this={root}>
  <div class="details">
    {#if channel}
      {#key `${channel.id}/${selCell?.start}`}
        <div class="info">
          <p class="channel"><span class="num">{channel.number ?? ''}</span>{channel.name}{channel.favorite ? ' ★' : ''}</p>
          <h1>{program?.title ?? channel.name}</h1>
          <p class="meta">
            {#if program && selCell}
              <span>{timeRange(new Date(program.start), new Date(program.end))}</span>
              <span class="dim">{airing(new Date(program.start), new Date(program.end), new Date(now))}</span>
              {#if program.episode}<span class="dim">{program.episode}</span>{/if}
            {:else}
              <span class="dim">No guide information</span>
            {/if}
          </p>
          {#if program?.overview}<p class="overview">{program.overview}</p>{/if}
        </div>
      {/key}
    {/if}
  </div>

  <div class="filters" data-focus-group>
    <button class={['chip', { on: !favouritesOnly }]} {@attach focusable({ onSelect: () => setFilter(false) })}>All Channels</button>
    <button class={['chip', { on: favouritesOnly }]} {@attach focusable({ onSelect: () => setFilter(true) })}>★ Favourites</button>
    <span class="hint">OK to watch · Menu to {channel?.favorite ? 'unfavourite' : 'favourite'}</span>
  </div>

  {#if guide === null && !error}
    <div class="center"><Spinner /></div>
  {:else if error}
    <div class="center">
      <p>{error}</p>
      <Button label="Try again" onselect={load} />
    </div>
  {:else if !guide?.channels.length}
    <div class="center"><p>No channels yet. Set up Live TV in Jellyfin to watch TV here.</p></div>
  {:else}
    <div
      class="guide"
      bind:this={grid}
      style:--strip={stripWidth}
      style:--shift={shift}
      {@attach focusable({ onSelect: () => channel && play(channelItem(channel)) })}
    >
      <div class="times">
        <div class="corner"></div>
        <div class="window">
          <div class="strip">
            {#each ticks as t (t)}
              <span class="tick" style:left={pct(t - gStart)}>{timeOfDay(new Date(t))}</span>
            {/each}
          </div>
        </div>
      </div>
      <div class="body" bind:clientHeight={bodyH}>
        {#if !shown.length}
          <p class="empty">No favourites yet. Press Menu on a channel to add it.</p>
        {/if}
        <div class="rows" style:transform="translateY({-top * rowH}px)">
          {#each range as { ch, i } (ch.id)}
            <div class={['row', { sel: i === selRow }]} style:top="{i * rowH}px">
              <div class="ch">
                <span class="num">{ch.number ?? ''}</span>
                {#if ch.logo}
                  <img src={img(ch.logo, 200)} alt={ch.name} loading="lazy" decoding="async" />
                {:else}
                  <span class="name">{ch.name}</span>
                {/if}
                {#if ch.favorite}<span class="star">★</span>{/if}
              </div>
              <div class="window">
                <div class="strip">
                  {#each cellsOf(ch) as c (c.start)}
                    <div
                      class={['cell', { sel: i === selRow && c === selCell, past: c.end <= now, empty: !c.program }]}
                      style:left={pct(c.start - gStart)}
                      style:width={pct(c.end - c.start)}
                    >
                      <span class="title" style:padding-left={c.start < viewStart && c.end > viewStart
                          ? `calc(${((viewStart - c.start) / (c.end - c.start)) * 100}% + 18px)`
                          : undefined}>
                        {c.program?.title ?? (ch.programs.length ? '' : ch.name)}
                      </span>
                    </div>
                  {/each}
                  {#if now >= gStart && now < gEnd}<span class="now" style:left={pct(now - gStart)}></span>{/if}
                </div>
              </div>
            </div>
          {/each}
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  .live {
    height: 100%;
    display: grid;
    grid-template-rows: 250px auto 1fr;
    padding-bottom: var(--safe-y);
    box-sizing: border-box;
  }
  .details {
    padding: 0 var(--safe-x);
    display: flex;
    align-items: flex-end;
    max-width: 1300px;
  }
  .info {
    display: flex;
    flex-direction: column;
    gap: 10px;
    animation: rise 320ms var(--ease);
  }
  @keyframes rise {
    from {
      opacity: 0;
      transform: translateY(8px);
    }
  }
  .channel {
    font-size: 22px;
    font-weight: 600;
    color: var(--text-dim);
  }
  .channel .num {
    font-family: var(--mono);
    margin-right: 14px;
  }
  h1 {
    font-size: 52px;
    font-weight: 800;
    letter-spacing: -1px;
    line-height: 1.05;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .meta {
    display: flex;
    gap: 20px;
    font-size: 22px;
  }
  .dim {
    color: var(--text-dim);
  }
  .overview {
    font-size: 21px;
    line-height: 1.4;
    color: var(--text-dim);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .filters {
    display: flex;
    align-items: center;
    gap: 12px;
    padding: 24px var(--safe-x) 18px;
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
  .hint {
    margin-left: auto;
    font-family: var(--mono);
    font-size: 18px;
    color: var(--text-dim);
  }
  .center {
    display: flex;
    flex-direction: column;
    gap: 24px;
    align-items: center;
    justify-content: center;
    color: var(--text-dim);
    font-size: 24px;
  }
  .guide {
    --ch: 280px;
    min-height: 0;
    margin: 0 var(--safe-x);
    display: grid;
    grid-template-rows: 44px 1fr;
    outline: none;
  }
  .times,
  .row {
    display: flex;
  }
  .corner,
  .ch {
    flex: none;
    width: var(--ch);
  }
  .window {
    position: relative;
    flex: 1;
    overflow: hidden;
  }
  .strip {
    position: absolute;
    inset: 0 auto 0 0;
    width: var(--strip);
    transform: translateX(var(--shift));
    transition: transform 260ms var(--ease);
  }
  .tick {
    position: absolute;
    top: 6px;
    padding-left: 12px;
    border-left: 2px solid var(--surface-strong);
    font-family: var(--mono);
    font-size: 18px;
    color: var(--text-dim);
    white-space: nowrap;
  }
  .body {
    position: relative;
    overflow: hidden;
    min-height: 0;
  }
  .empty {
    padding: 40px 0;
    font-size: 24px;
    color: var(--text-dim);
  }
  .rows {
    position: absolute;
    inset: 0;
    transition: transform 220ms var(--ease);
  }
  .row {
    position: absolute;
    left: 0;
    right: 0;
    height: 88px;
  }
  .ch {
    display: flex;
    align-items: center;
    gap: 16px;
    padding: 0 16px;
    margin: 4px 8px 4px 0;
    box-sizing: border-box;
    border-radius: 12px;
    background: var(--surface);
    transition: background 160ms var(--ease);
  }
  .row.sel .ch {
    background: var(--surface-strong);
  }
  .ch .num {
    width: 52px;
    flex: none;
    font-family: var(--mono);
    font-size: 19px;
    color: var(--text-dim);
  }
  .ch img {
    max-width: 140px;
    max-height: 50px;
    object-fit: contain;
  }
  .ch .name {
    font-size: 20px;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .star {
    margin-left: auto;
    color: var(--accent);
    font-size: 20px;
  }
  .cell {
    position: absolute;
    top: 4px;
    bottom: 4px;
    padding-right: 8px;
    box-sizing: border-box;
    display: flex;
    align-items: center;
  }
  .cell::before {
    content: '';
    position: absolute;
    inset: 0 8px 0 0;
    border-radius: 12px;
    background: var(--surface);
    transition:
      background 160ms var(--ease),
      box-shadow 160ms var(--ease);
  }
  .cell.empty::before {
    background: transparent;
    box-shadow: inset 0 0 0 2px var(--surface);
  }
  .cell.sel::before {
    background: var(--surface-strong);
  }
  .guide:global([data-focused]) .cell.sel::before {
    background: var(--text);
    box-shadow: 0 0 0 4px var(--accent);
  }
  .title {
    position: relative;
    z-index: 1;
    padding: 0 18px;
    box-sizing: border-box;
    width: 100%;
    font-size: 21px;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .cell.empty .title,
  .cell.past .title {
    color: var(--text-dim);
  }
  .guide:global([data-focused]) .cell.sel .title {
    color: var(--bg);
  }
  .now {
    position: absolute;
    z-index: 0;
    opacity: 0.6;
    top: 0;
    bottom: 0;
    width: 3px;
    margin-left: -1px;
    background: var(--accent);
    border-radius: 2px;
    pointer-events: none;
  }
</style>
