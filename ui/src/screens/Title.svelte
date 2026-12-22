<script lang="ts">
  import { onMount, untrack } from 'svelte'
  import { discover, keep, tmdb, type DItem, type DSeason, type DTitle } from '../lib/api'
  import { focusScope, focusable } from '../lib/focus'
  import { onKey } from '../lib/input'
  import { nav } from '../lib/nav.svelte'
  import { toast } from '../lib/toast.svelte'
  import Backdrop from '../components/Backdrop.svelte'
  import Button from '../components/Button.svelte'
  import LazyRow from '../components/LazyRow.svelte'
  import PersonCard from '../components/PersonCard.svelte'
  import Row from '../components/Row.svelte'
  import Spinner from '../components/Spinner.svelte'
  import Detail from './Detail.svelte'
  import SeerrPerson from './SeerrPerson.svelte'

  let { type, id, preview }: { type: 'movie' | 'tv'; id: number; preview?: DItem } = $props()

  let title = $state<DTitle | null>(untrack(() => discover.title.peek(type, id)) ?? null)
  let error = $state('')
  let busy = $state(false)
  let picking = $state(false)
  let chosen = $state<number[]>([])
  let page: HTMLElement
  let sheet = $state<HTMLElement>()
  let scrolled = $state(false)

  const shown = $derived<DItem | undefined>(title ?? preview)
  const open = $derived(title?.seasons?.filter((s) => !s.status) ?? [])
  const isShow = $derived(type === 'tv')
  const watchable = $derived(
    !!title?.libraryId && (title.status === 'available' || title.status === 'partial'),
  )
  const canAsk = $derived(!!title && title.canRequest && (isShow ? open.length > 0 : !title.status))
  const pending = $derived(title?.status === 'requested' || title?.status === 'processing')

  async function load() {
    try {
      const fresh = await discover.title(type, id)
      title = title ? keep(title, fresh) : fresh
    } catch (e) {
      if (!title) error = (e as Error).message
    }
  }

  onMount(() => {
    load()
    return onKey((key) => {
      if (key === 'back' && picking) {
        picking = false
        return true
      }
      return false
    }, page)
  })

  function watch() {
    if (title?.libraryId) nav.push(Detail, { id: title.libraryId })
  }

  function startRequest() {
    if (!title) return
    if (isShow && title.partialSeasons && open.length > 1) {
      chosen = open.map((s) => s.number)
      picking = true
      return
    }
    send(isShow ? open.map((s) => s.number) : undefined)
  }

  async function send(seasons?: number[]) {
    if (!title || busy) return
    picking = false
    busy = true
    try {
      title = await discover.request(type, id, seasons)
      const what = seasons && seasons.length < (title.seasons?.length ?? 0) ? `${seasons.length} season${seasons.length === 1 ? '' : 's'} of ${title.title}` : title.title
      toast.show(title.autoApprove ? `Requested ${what} — it's on its way` : `Requested ${what} — waiting for approval`)
    } catch (e) {
      toast.show((e as Error).message, 5000)
    }
    busy = false
  }

  function toggle(n: number) {
    chosen = chosen.includes(n) ? chosen.filter((c) => c !== n) : [...chosen, n].sort((a, b) => a - b)
  }

  function followFocus(e: FocusEvent) {
    const section = (e.target as HTMLElement).closest<HTMLElement>('.page > section')
    if (!section) return
    const top = section.classList.contains('hero') ? 0 : section.offsetTop - 64
    requestAnimationFrame(() => page.scrollTo({ top, behavior: 'smooth' }))
  }

  const meta = $derived.by(() => {
    const t = shown as DTitle | undefined
    if (!t) return []
    const parts: string[] = []
    if (t.year) parts.push(String(t.year))
    if (isShow && t.seasonCount) parts.push(`${t.seasonCount} Season${t.seasonCount === 1 ? '' : 's'}`)
    if (!isShow && t.runtime) parts.push(`${Math.floor(t.runtime / 60) ? Math.floor(t.runtime / 60) + 'h ' : ''}${t.runtime % 60}m`)
    parts.push(...(t.genres ?? []).slice(0, 3))
    return parts
  })

  const progressText = $derived.by(() => {
    const d = title?.download
    if (!d) return ''
    let s = `${Math.round(d.progress * 100)}%`
    if (d.eta) {
      const mins = Math.round((new Date(d.eta).getTime() - Date.now()) / 60000)
      if (mins > 0) s += mins < 60 ? ` · about ${mins} min left` : ` · about ${Math.round(mins / 60)} h left`
    }
    return s
  })

  const requestLabel = $derived(
    busy ? 'Requesting…' : title?.status === 'partial' || (isShow && title?.seasons?.some((s) => s.status)) ? 'Request more seasons' : 'Request',
  )

  const seasonNote = (s: DSeason) =>
    ({ available: 'In library', partial: 'Partly in library', requested: 'Requested', processing: 'Downloading' })[
      s.status as string
    ] ?? ''
</script>

<div class="title-screen">
  <Backdrop url={tmdb(shown?.backdrop, 1280, 'backdrop')} dim={scrolled ? 0.92 : 0.5} delay={0} />

  <div class="page"
    data-own-scroll bind:this={page} onscroll={() => (scrolled = page.scrollTop > 120)} onfocusin={followFocus}>
    {#if !shown}
      <div class="loading">
        {#if error}<p class="error">{error}</p>{:else}<Spinner />{/if}
      </div>
    {:else}
      <section class="hero stagger">
        <p class="kicker">{isShow ? 'Series' : 'Movie'}{title?.company ? ` · ${title.company}` : ''}</p>
        <h1>{shown.title}</h1>
        <p class="meta">
          {#each meta as m, i (i)}<span>{m}</span>{/each}
          {#if title?.certification}<span class="boxed">{title.certification}</span>{/if}
          {#if shown.score}<span class="score">★ {shown.score.toFixed(1)}</span>{/if}
        </p>
        {#if title?.tagline}<p class="tagline">{title.tagline}</p>{/if}
        {#if shown.overview}<p class="overview">{shown.overview}</p>{/if}
        {#if title?.credit}<p class="credit">{title.credit}</p>{/if}

        {#if !title}
          <div class="actions"><Spinner /></div>
        {:else}
          <div class="actions" data-focus-group>
            {#if watchable}
              <Button variant="primary" label="▶ Watch now" autofocus onselect={watch} />
            {/if}
            {#if canAsk}
              <Button
                variant={watchable ? 'secondary' : 'primary'}
                label={requestLabel}
                autofocus={!watchable}
                onselect={startRequest}
              />
            {:else if pending && !watchable}
              <Button
                variant="primary"
                autofocus
                label={title.status === 'processing' ? '↓ Downloading' : '◷ Requested'}
                onselect={() => toast.show(title?.status === 'processing' ? 'Downloading — you’ll get a notification when it’s ready' : 'Waiting for approval')}
              />
            {/if}
            {#if title.trailer}
              <Button
                label="Trailer"
                autofocus={!watchable && !canAsk && !pending}
                onselect={() => toast.show('Trailers will play through YouTube — coming soon')}
              />
            {/if}
          </div>

          <div class="state">
            {#if title.download}
              <div class="bar"><span style:width="{title.download.progress * 100}%"></span></div>
              <span class="mono">{progressText}</span>
            {:else if title.status === 'requested'}
              <span>Requested{title.requestedBy ? ` by ${title.requestedBy}` : ''} · waiting for approval</span>
            {:else if title.status === 'processing'}
              <span>Approved{title.requestedBy ? ` · requested by ${title.requestedBy}` : ''} · it will show up in your library when it’s ready</span>
            {:else if canAsk}
              <span class="dim">{title.autoApprove ? 'Requests are approved automatically.' : 'Your request goes to the Seerr admin for approval.'}</span>
            {:else if !title.canRequest && !watchable}
              <span class="dim">Your Seerr account can’t request {isShow ? 'shows' : 'movies'}.</span>
            {/if}
          </div>
        {/if}
      </section>

      {#if isShow && title?.seasons?.length}
        <section class="seasons">
          <h2>Seasons</h2>
          <div class="season-strip">
            {#each title.seasons as s (s.number)}
              <div class={['season', s.status]}>
                <span class="sname">{s.name}</span>
                <span class="sinfo">{s.episodes} ep{s.year ? ` · ${s.year}` : ''}</span>
                {#if seasonNote(s)}<span class="snote">{seasonNote(s)}</span>{/if}
              </div>
            {/each}
          </div>
        </section>
      {/if}

      {#if title?.cast?.length}
        <section class="cast">
          <Row title="Cast">
            {#each title.cast as p (p.id)}
              <PersonCard
                person={{ id: String(p.id), name: p.name, role: p.role, type: 'Actor', image: tmdb(p.image, 180, 'profile') }}
                onselect={() => nav.push(SeerrPerson, { id: p.id, name: p.name })}
              />
            {/each}
          </Row>
        </section>
      {/if}

      <!-- After the title, so focus starts on its actions rather than these rows. -->
      {#if title}
        <section class="more">
          <LazyRow row={{ id: 'recs', title: 'More like this', style: 'poster', src: `recs:${type}:${id}` }} eager />
        </section>
        <section class="more">
          <LazyRow row={{ id: 'similar', title: 'Similar', style: 'poster', src: `similar:${type}:${id}` }} />
        </section>
      {/if}
    {/if}
  </div>

  {#if picking && title?.seasons}
    <div class="scrim">
      <div class="sheet" bind:this={sheet} {@attach focusScope}>
        <h2>Which seasons?</h2>
        <p class="dim">Seasons already in your library or requested can’t be picked again.</p>
        <div class="list" data-focus-group>
          <button
            class={['srow', 'all', { on: chosen.length === open.length }]}
            {@attach focusable({
              onSelect: () => (chosen = chosen.length === open.length ? [] : open.map((s) => s.number)),
            })}
          >
            <span class="check">{chosen.length === open.length ? '✓' : ''}</span>
            <span class="sname">All open seasons</span>
            <span class="sinfo">{open.length}</span>
          </button>
          {#each title.seasons as s (s.number)}
            <button
              class={['srow', { on: chosen.includes(s.number), off: !!s.status }]}
              {@attach focusable({ onSelect: () => toggle(s.number), disabled: !!s.status, autofocus: s.number === open[0]?.number })}
            >
              <span class="check">{s.status ? '–' : chosen.includes(s.number) ? '✓' : ''}</span>
              <span class="sname">{s.name}</span>
              <span class="sinfo">{seasonNote(s) || `${s.episodes} episodes${s.year ? ` · ${s.year}` : ''}`}</span>
            </button>
          {/each}
        </div>
        <div class="sheet-actions" data-focus-group>
          <Button
            variant="primary"
            label={chosen.length ? `Request ${chosen.length} season${chosen.length === 1 ? '' : 's'}` : 'Pick a season'}
            disabled={!chosen.length}
            onselect={() => send(chosen)}
          />
          <Button label="Cancel" onselect={() => (picking = false)} />
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  .title-screen {
    position: absolute;
    inset: 0;
  }
  .page {
    position: absolute;
    inset: 0;
    overflow-y: auto;
    scrollbar-width: none;
    padding-bottom: 160px;
    box-sizing: border-box;
  }
  .loading {
    height: 100%;
    display: grid;
    place-items: center;
  }
  .hero {
    min-height: 900px;
    box-sizing: border-box;
    padding: 180px var(--safe-x) 48px;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    gap: 20px;
    max-width: 1140px;
  }
  .kicker {
    font-family: var(--mono);
    font-size: 18px;
    letter-spacing: 2.5px;
    text-transform: uppercase;
    color: var(--accent);
  }
  h1 {
    font-size: 80px;
    font-weight: 800;
    letter-spacing: -2px;
    line-height: 1.02;
    text-wrap: balance;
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
  .credit,
  .mono {
    font-family: var(--mono);
    font-size: 18px;
    letter-spacing: 0.5px;
    color: var(--text-dim);
  }
  .actions {
    display: flex;
    gap: 20px;
    margin-top: 16px;
    width: max-content;
    min-height: 64px;
    align-items: center;
  }
  .actions > :global(*) {
    flex: none;
    white-space: nowrap;
  }
  .state {
    min-height: 32px;
    display: flex;
    gap: 18px;
    align-items: center;
    font-size: 22px;
  }
  .bar {
    width: 420px;
    height: 8px;
    border-radius: 4px;
    background: var(--surface-strong);
    overflow: hidden;
  }
  .bar span {
    display: block;
    height: 100%;
    background: var(--accent);
    transition: width 600ms var(--ease);
  }
  .dim {
    color: var(--text-dim);
  }
  h2 {
    font-size: 28px;
    font-weight: 700;
  }
  .seasons {
    padding: 40px var(--safe-x) 0;
  }
  .season-strip {
    display: flex;
    flex-wrap: wrap;
    gap: 14px;
    margin-top: 20px;
  }
  .season {
    display: flex;
    flex-direction: column;
    gap: 4px;
    min-width: 170px;
    padding: 14px 20px;
    border-radius: 14px;
    background: var(--surface);
  }
  .season.available {
    box-shadow: inset 0 0 0 2px rgba(46, 160, 92, 0.8);
  }
  .season.requested,
  .season.processing {
    box-shadow: inset 0 0 0 2px var(--accent);
  }
  .sname {
    font-size: 22px;
    font-weight: 600;
  }
  .sinfo {
    font-family: var(--mono);
    font-size: 16px;
    color: var(--text-dim);
  }
  .snote {
    font-size: 16px;
    font-weight: 700;
    color: var(--accent);
  }
  .season.available .snote {
    color: rgb(86, 200, 132);
  }
  .cast,
  .more {
    padding-top: 48px;
  }

  .scrim {
    position: absolute;
    inset: 0;
    background: rgba(5, 6, 9, 0.6);
    display: flex;
    justify-content: flex-end;
    animation: fade 200ms var(--ease);
    z-index: 5;
  }
  @keyframes fade {
    from {
      opacity: 0;
    }
  }
  .sheet {
    width: 720px;
    height: 100%;
    box-sizing: border-box;
    padding: var(--safe-y) 64px;
    background: var(--glass);
    backdrop-filter: blur(40px);
    display: flex;
    flex-direction: column;
    gap: 16px;
    animation: slide 280ms var(--ease);
  }
  @keyframes slide {
    from {
      transform: translateX(80px);
      opacity: 0;
    }
  }
  .sheet h2 {
    font-size: 44px;
    font-weight: 800;
  }
  .sheet p {
    font-size: 20px;
  }
  .list {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    scrollbar-width: none;
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 12px 4px;
  }
  .srow {
    flex: none;
    display: grid;
    grid-template-columns: 40px 1fr auto;
    align-items: center;
    gap: 16px;
    padding: 14px 20px;
    border: 0;
    border-radius: 14px;
    background: transparent;
    color: var(--text);
    font: inherit;
    text-align: left;
    transition:
      background 140ms var(--ease),
      transform 140ms var(--ease);
  }
  .srow.all {
    border-bottom: 2px solid var(--surface-strong);
    border-radius: 14px 14px 0 0;
    margin-bottom: 6px;
  }
  .srow.off {
    opacity: 0.45;
  }
  .check {
    width: 32px;
    height: 32px;
    border-radius: 9px;
    display: grid;
    place-items: center;
    font-weight: 800;
    box-shadow: inset 0 0 0 2px var(--surface-strong);
  }
  .srow.on .check {
    background: var(--accent);
    color: var(--accent-text);
    box-shadow: none;
  }
  .srow:global([data-focused]) {
    background: var(--text);
    color: var(--bg);
    transform: scale(1.02);
  }
  .srow:global([data-focused]) .sinfo {
    color: rgba(11, 13, 18, 0.6);
  }
  .sheet-actions {
    display: flex;
    gap: 16px;
    padding-top: 8px;
  }
  .error {
    color: var(--danger);
  }
</style>
