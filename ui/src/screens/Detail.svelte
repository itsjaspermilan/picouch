<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { img, keep, library, type Item, type ItemDetail, type Person } from '../lib/api'
  import { focusEngine, focusable } from '../lib/focus'
  import { duration, episodeCode, remaining, years } from '../lib/format'
  import { nav } from '../lib/nav.svelte'
  import { openItem, play } from '../lib/open'
  import { player } from '../lib/player.svelte'
  import { toast } from '../lib/toast.svelte'
  import Backdrop from '../components/Backdrop.svelte'
  import Button from '../components/Button.svelte'
  import Card from '../components/Card.svelte'
  import PersonCard from '../components/PersonCard.svelte'
  import Row from '../components/Row.svelte'
  import Spinner from '../components/Spinner.svelte'
  import People from './People.svelte'

  let { id, episodeId, seasonId }: { id: string; episodeId?: string; seasonId?: string } = $props()

  let item = $state<ItemDetail | null>(null)
  let error = $state('')
  let seasons = $state<Item[]>([])
  let episodes = $state<Record<string, Item[]>>({})
  let activeSeason = $state<string | undefined>()
  /** For shows: the episode the main button plays. */
  let target = $state<Item | null>(null)
  let similar = $state<Item[]>([])
  let page: HTMLElement
  let scrolled = $state(false)

  const isShow = $derived(item?.type === 'Series')
  const firstEpisode = $derived(seasons.length ? episodes[seasons[0].id]?.[0] : undefined)
  const playable = $derived(isShow ? (target ?? firstEpisode ?? null) : item)

  /** Paints the page from the last visit (or a prefetch) before anything is fetched. */
  function fromCache() {
    const detail = library.item.peek(id)
    if (!detail) return
    item = detail
    similar = library.similar.peek(id) ?? []
    if (detail.type !== 'Series') return
    const s = library.seasons.peek(id)
    const t = episodeId ? library.item.peek(episodeId) : library.nextUp.peek(id)
    if (!s || t === undefined) return
    seasons = s
    target = t
    showSeason(seasonId ?? t?.seasonId ?? s[0]?.id)
  }

  async function load() {
    try {
      const detail = await library.item(id)
      item = item ? keep(item, detail) : detail
      if (detail.type === 'Series') {
        const [s, t] = await Promise.all([
          library.seasons(id),
          episodeId ? library.item(episodeId) : library.nextUp(id),
        ])
        seasons = keep(seasons, s)
        target = target ? keep(target, t) : t
        if (activeSeason) await refreshEpisodes(activeSeason)
        else await showSeason(seasonId ?? t?.seasonId ?? s[0]?.id)
        // "Play from the start" needs the first season's episodes.
        if (s[0] && !t) await loadEpisodes(s[0].id).catch(() => {})
      }
    } catch (e) {
      if (!item) error = (e as Error).message
    }
    library
      .similar(id)
      .then((s) => (similar = keep(similar, s)))
      .catch(() => {})
  }

  async function loadEpisodes(season: string) {
    if (episodes[season]) return
    const cached = library.episodes.peek(id, season)
    if (cached) {
      episodes[season] = cached
      refreshEpisodes(season).catch(() => {})
    } else episodes[season] = await library.episodes(id, season)
  }

  async function refreshEpisodes(season: string) {
    const fresh = await library.episodes(id, season)
    episodes[season] = episodes[season] ? keep(episodes[season], fresh) : fresh
  }

  async function showSeason(season: string | undefined) {
    if (!season) return
    activeSeason = season
    await loadEpisodes(season).catch(() => {})
    await tick()
    // Land on the episode we came for (or the next one to watch) when entering the row.
    const want = target?.seasonId === season ? target.id : undefined
    const card = want && page?.querySelector<HTMLElement>(`.episodes [data-id="${want}"]`)
    if (card) {
      focusEngine.remember(card)
      const track = card.parentElement!
      track.scrollLeft = card.offsetLeft - track.offsetLeft - 96
    }
  }

  // Scroll section by section: the hero sits at the top, other sections align just below the top edge.
  function followFocus(e: FocusEvent) {
    const section = (e.target as HTMLElement).closest<HTMLElement>('.page > section')
    if (!section) return
    const top = section.classList.contains('hero') ? 0 : section.offsetTop - 64
    requestAnimationFrame(() => page.scrollTo({ top, behavior: 'smooth' }))
  }

  async function refresh() {
    const fresh = await library.item(id)
    item = fresh
    if (fresh.type === 'Series') {
      target = episodeId ? await library.item(episodeId) : await library.nextUp(id)
      const current = activeSeason
      // Other seasons refetch when opened; the visible one updates in place.
      episodes = current && episodes[current] ? { [current]: episodes[current] } : {}
      if (current) await refreshEpisodes(current)
    }
  }

  async function togglePlayed() {
    if (!item) return
    const now = !item.played
    try {
      await library.setPlayed(item.id, now)
      toast.show(now ? 'Marked as watched' : 'Marked as unwatched')
      await refresh()
    } catch (e) {
      toast.show((e as Error).message)
    }
  }

  async function toggleFavorite() {
    if (!item) return
    try {
      await library.setFavorite(item.id, !item.favorite)
      item.favorite = !item.favorite
    } catch (e) {
      toast.show((e as Error).message)
    }
  }

  function openPerson(p: Person) {
    nav.push(People, { person: p })
  }

  onMount(() => {
    fromCache()
    load()
  })

  // Resume points and watched marks change when a video ends.
  let ended = player.ended
  $effect(() => {
    if (player.ended !== ended) {
      ended = player.ended
      refresh().catch(() => {})
    }
  })

  const playLabel = $derived.by(() => {
    const p = playable
    if (!p) return 'Play'
    const code = p.type === 'Episode' ? ` ${episodeCode(p)}` : ''
    if (p.position) return `Resume${code}`
    if (isShow && !target && firstEpisode) return 'Play from the start'
    return `Play${code}`
  })

  const meta = $derived.by(() => {
    if (!item) return []
    const parts = [years(item)]
    if (item.type === 'Series') {
      if (item.childCount) parts.push(`${item.childCount} Season${item.childCount === 1 ? '' : 's'}`)
    } else parts.push(duration(item.runtime))
    parts.push(...(item.genres ?? []).slice(0, 3))
    return parts.filter(Boolean)
  })

  const tech = $derived.by(() => {
    const m = item?.media
    if (!m) return ''
    const parts = [m.video]
    if (m.audio?.length) parts.push(m.audio[0] + (m.audio.length > 1 ? ` +${m.audio.length - 1}` : ''))
    if (m.subtitles?.length) parts.push(`CC ×${m.subtitles.length}`)
    return parts.filter(Boolean).join('  ·  ')
  })
</script>

<div class="detail">
  <Backdrop url={item?.images.backdrop ?? item?.images.thumb} dim={scrolled ? 0.92 : 0.5} delay={0} />

  <div
    class="page"
    data-own-scroll
    bind:this={page}
    onscroll={() => (scrolled = page.scrollTop > 120)}
    onfocusin={followFocus}
  >
    {#if !item}
      <div class="loading">
        {#if error}<p class="error">{error}</p>{:else}<Spinner />{/if}
      </div>
    {:else}
      <section class="hero stagger">
        {#if item.images.logo}
          <img class="logo" src={img(item.images.logo, 640)} alt={item.name} />
        {:else}
          <h1>{item.name}</h1>
        {/if}

        <p class="meta">
          {#each meta as m, i (i)}<span>{m}</span>{/each}
          {#if item.rating}<span class="boxed">{item.rating}</span>{/if}
          {#if item.score}<span class="score">★ {item.score.toFixed(1)}</span>{/if}
        </p>
        {#if item.tagline}<p class="tagline">{item.tagline}</p>{/if}
        {#if item.overview}<p class="overview">{item.overview}</p>{/if}
        {#if tech}<p class="tech">{tech}</p>{/if}

        <div class="actions" data-focus-group>
          <Button variant="primary" label={playLabel} autofocus onselect={() => playable && play(playable)} />
          {#if playable?.position}
            <Button label="Start over" onselect={() => playable && play(playable, { fromStart: true })} />
          {/if}
          {#if item.trailers?.length}
            <Button label="Trailer" onselect={() => toast.show('Trailers will play through YouTube — coming soon')} />
          {/if}
          <Button label={item.played ? '✓ Watched' : 'Mark watched'} onselect={togglePlayed} />
          <Button label={item.favorite ? '♥ Favourite' : '♡ Favourite'} onselect={toggleFavorite} />
        </div>

        {#if isShow && playable?.type === 'Episode'}
          <p class="up-next">
            <span class="mono">{episodeCode(playable)}</span>
            {playable.name}
            {#if playable.position}<span class="dim"> · {remaining(playable)}</span>{/if}
          </p>
        {:else if playable?.position}
          <p class="up-next"><span class="dim">{remaining(playable)}</span></p>
        {/if}
      </section>

      {#if isShow && seasons.length}
        <section class="seasons">
          {#if seasons.length > 1}
            <div class="season-tabs" data-focus-group>
              {#each seasons as s (s.id)}
                <button
                  class={{ active: activeSeason === s.id }}
                  {@attach focusable({ onFocus: () => showSeason(s.id) })}
                  {@attach (el) => {
                    // Entering the tabs from above lands on the current season, not the nearest tab.
                    if (activeSeason === s.id) focusEngine.remember(el)
                  }}
                >
                  {s.name}
                  {#if s.unplayed}<span class="count">{s.unplayed}</span>{/if}
                </button>
              {/each}
            </div>
          {:else}
            <h2 class="section-title">{seasons[0].name}</h2>
          {/if}
          <div class="episodes">
            {#if activeSeason && episodes[activeSeason]}
              <Row>
                {#each episodes[activeSeason] as ep (ep.id)}
                  <Card
                    item={ep}
                    prefetch={false}
                    variant="landscape"
                    title={`${ep.episode ?? ''}${ep.episode != null ? '. ' : ''}${ep.name}`}
                    subtitle={ep.position ? remaining(ep) : duration(ep.runtime)}
                    description={ep.overview}
                    onselect={(e) => play(e)}
                  />
                {/each}
              </Row>
            {:else}
              <div class="row-loading"><Spinner /></div>
            {/if}
          </div>
        </section>
      {/if}

      {#if item.people?.length}
        <section class="cast">
          <Row title="Cast & Crew">
            {#each item.people as p, i (p.id + i)}
              <PersonCard person={p} onselect={openPerson} />
            {/each}
          </Row>
        </section>
      {/if}

      {#if similar.length}
        <section class="similar">
          <Row title="More Like This">
            {#each similar as s (s.id)}
              <Card item={s} onselect={openItem} />
            {/each}
          </Row>
        </section>
      {/if}
    {/if}
  </div>
</div>

<style>
  .detail {
    position: absolute;
    inset: 0;
  }
  .page {
    position: absolute;
    inset: 0;
    overflow-y: auto;
    scrollbar-width: none;
    padding-bottom: 120px;
    box-sizing: border-box;
  }
  .loading {
    height: 100%;
    display: grid;
    place-items: center;
  }
  .hero {
    min-height: 860px;
    box-sizing: border-box;
    padding: 220px var(--safe-x) 48px;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    gap: 20px;
    max-width: 1100px;
  }
  .logo {
    max-width: 620px;
    max-height: 200px;
    object-fit: contain;
    object-position: left bottom;
    align-self: flex-start;
    margin-bottom: 12px;
    filter: drop-shadow(0 4px 24px rgba(0, 0, 0, 0.5));
  }
  h1 {
    font-size: 80px;
    font-weight: 800;
    letter-spacing: -2px;
    line-height: 1.05;
  }
  .meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 10px 22px;
    font-size: 24px;
    color: var(--text-dim);
  }
  .boxed {
    font-size: 18px;
    font-weight: 700;
    padding: 2px 10px;
    border: 2px solid currentColor;
    border-radius: 6px;
  }
  .score {
    color: var(--accent);
  }
  .tagline {
    font-size: 26px;
    font-style: italic;
  }
  .overview {
    font-size: 24px;
    line-height: 1.5;
    color: #c9ced8;
    display: -webkit-box;
    -webkit-line-clamp: 4;
    line-clamp: 4;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .tech,
  .mono {
    font-family: var(--mono);
    font-size: 18px;
    color: var(--text-dim);
    letter-spacing: 0.5px;
  }
  .actions {
    display: flex;
    gap: 20px;
    margin-top: 16px;
    width: max-content;
  }
  .actions > :global(*) {
    flex: none;
    white-space: nowrap;
  }
  .up-next {
    font-size: 22px;
    display: flex;
    gap: 14px;
    align-items: baseline;
  }
  .up-next .mono {
    font-size: 20px;
    color: var(--accent);
    letter-spacing: 0;
  }
  .dim {
    color: var(--text-dim);
  }
  .seasons {
    padding-top: 40px;
  }
  .season-tabs {
    display: flex;
    gap: 8px;
    margin: 0 var(--safe-x);
    overflow-x: auto;
    scrollbar-width: none;
    padding: 8px 4px;
  }
  .season-tabs button {
    flex: none;
    font: inherit;
    font-size: 22px;
    font-weight: 600;
    color: var(--text-dim);
    background: none;
    border: 0;
    border-radius: 999px;
    padding: 10px 24px;
    display: flex;
    gap: 10px;
    align-items: center;
    transition:
      background 160ms var(--ease),
      color 160ms var(--ease);
  }
  .season-tabs button.active {
    color: var(--text);
    background: var(--surface);
  }
  .season-tabs button:global([data-focused]) {
    background: var(--text);
    color: var(--bg);
  }
  .count {
    font-size: 16px;
    min-width: 28px;
    height: 28px;
    border-radius: 14px;
    display: grid;
    place-items: center;
    background: var(--accent);
    color: var(--accent-text);
  }
  .section-title {
    font-size: 28px;
    margin: 0 var(--safe-x);
  }
  .row-loading {
    height: 360px;
    display: grid;
    place-items: center;
  }
  .cast,
  .similar {
    padding-top: 48px;
  }
  .error {
    color: var(--danger);
  }
</style>
