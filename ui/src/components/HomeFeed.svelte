<script lang="ts">
  import { onMount } from 'svelte'
  import { channelItem, keep, library, live, tmdb, type DItem, type HomeRow, type Item, type LiveChannel } from '../lib/api'
  import { recentChannels } from '../lib/guide'
  import { openItem, play } from '../lib/open'
  import { player } from '../lib/player.svelte'
  import Backdrop from './Backdrop.svelte'
  import Button from './Button.svelte'
  import Card from './Card.svelte'
  import ChannelCard from './ChannelCard.svelte'
  import Hero from './Hero.svelte'
  import LazyRow from './LazyRow.svelte'
  import Row from './Row.svelte'
  import Spinner from './Spinner.svelte'

  let rows = $state<HomeRow[] | null>(library.home.peek() ?? null)
  let error = $state('')
  let focused = $state<Item | null>(null)
  const shown = $derived(focused ?? rows?.[0]?.items[0] ?? null)

  // Channels you watch, with what's on them now.
  let onNow = $state<LiveChannel[]>(recentChannels(live.guide.peek(0)?.channels ?? []))
  let now = $state(Date.now())

  async function loadLive() {
    try {
      const fresh = recentChannels((await live.guide(0)).channels)
      onNow = keep(onNow, fresh)
    } catch {
      // No Live TV: the row just stays away.
    }
    now = Date.now()
  }

  function focusChannel(ch: LiveChannel) {
    const p = ch.programs.find((p) => Date.parse(p.end) > Date.now())
    focused = {
      ...channelItem(ch),
      name: p?.title ?? ch.name,
      overview: p?.overview,
      live: p && { channel: [ch.number, ch.name].filter(Boolean).join('  '), start: p.start, end: p.end },
      images: {},
    }
  }

  async function load() {
    loadLive()
    try {
      const fresh = await library.home()
      error = ''
      rows = rows ? keep(rows, fresh) : fresh
    } catch (e) {
      // Offline with something already on screen: keep showing it.
      if (rows?.length && !error) return
      error = (e as Error).message
      rows = []
    }
  }

  // Refresh when coming back to the app so progress and Next Up stay current.
  onMount(() => {
    load()
    const onVisible = () => document.visibilityState === 'visible' && load()
    document.addEventListener('visibilitychange', onVisible)
    const tick = setInterval(loadLive, 2 * 60_000)
    return () => {
      document.removeEventListener('visibilitychange', onVisible)
      clearInterval(tick)
    }
  })

  // Progress and Next Up change when a video ends.
  let ended = player.ended
  $effect(() => {
    if (player.ended !== ended) {
      ended = player.ended
      load()
    }
  })

  /** Shows a Seerr title in the hero. */
  function focusDiscover(d: DItem | null) {
    if (!d) return
    focused = {
      id: d.key,
      type: d.type === 'tv' ? 'Series' : 'Movie',
      name: d.title,
      year: d.year,
      overview: d.overview,
      genres: d.genres,
      played: false,
      favorite: false,
      images: { backdrop: tmdb(d.backdrop, 1280, 'backdrop') },
    }
  }

  /** Continue Watching and Next Up play directly; everything else opens its page. */
  function select(row: HomeRow, item: Item) {
    if (row.id === 'resume' || row.id === 'nextup') play(item)
    else openItem(item)
  }
</script>

<Backdrop url={shown?.images.backdrop ?? shown?.images.thumb} />

<div class="feed">
  <Hero item={shown} />

  <div class="rows" data-scroller>
    {#if rows === null}
      <div class="center"><Spinner /></div>
    {:else if error}
      <div class="center">
        <p>{error}</p>
        <Button label="Try again" onselect={load} />
      </div>
    {:else if rows.length === 0 && !onNow.length}
      <div class="center"><p>Your library is empty. Add some movies or shows in Jellyfin.</p></div>
    {:else}
      {#each rows as row (row.id)}
        <Row title={row.title}>
          {#each row.items as it (it.id)}
            <Card
              item={it}
              variant={row.style}
              prefetch={row.id !== 'resume' && row.id !== 'nextup'}
              onselect={(i) => select(row, i)}
              onfocus={(i) => (focused = i)}
            />
          {/each}
        </Row>
      {/each}
      {#if onNow.length}
        <Row title="On now">
          {#each onNow as ch (ch.id)}
            <ChannelCard channel={ch} {now} onselect={() => play(channelItem(ch))} onfocus={() => focusChannel(ch)} />
          {/each}
        </Row>
      {/if}
      <!-- Collapses by itself when Seerr isn't set up. -->
      <LazyRow row={{ id: 'trending', title: 'Trending — not in your library yet?', style: 'poster', src: 'trending' }} onfocusitem={focusDiscover} />
    {/if}
  </div>
</div>

<style>
  .feed {
    position: relative;
    height: 100%;
    display: grid;
    grid-template-rows: 1fr 520px;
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
  }
</style>
