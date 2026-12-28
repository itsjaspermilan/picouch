<script lang="ts" module>
  // Lyrics, when a song has them, until the viewer picks Up Next instead.
  let lyricsOn = $state(true)
</script>

<script lang="ts">
  import { onMount } from 'svelte'
  import { img, library, music as api, type Lyrics as SongLyrics, type Track } from '../lib/api'
  import { focusEngine, focusable } from '../lib/focus'
  import { clock } from '../lib/format'
  import { onKey } from '../lib/input'
  import { press } from '../lib/motion'
  import { music } from '../lib/music.svelte'
  import { nav } from '../lib/nav.svelte'
  import { toast } from '../lib/toast.svelte'
  import Eq from '../components/Eq.svelte'
  import Lyrics from '../components/Lyrics.svelte'
  import Spinner from '../components/Spinner.svelte'

  let tracks = $state<Track[]>([])
  let root: HTMLElement
  let scrub: HTMLElement
  let prev: HTMLButtonElement
  let main: HTMLButtonElement
  let next: HTMLButtonElement
  let heart: HTMLButtonElement
  let words = $state<HTMLButtonElement>()
  let lyrics = $state<SongLyrics>()
  let saving = false

  const s = $derived(music.state)
  const cover = $derived(img(s.image, 640))
  const progress = $derived(s.duration ? Math.min(1, music.position / s.duration) : 0)
  const upNext = $derived(tracks.slice(s.index + 1).map((t, i) => ({ t, i: s.index + 1 + i })))
  const hasLyrics = $derived(!!lyrics?.lines.length)
  const showLyrics = $derived(hasLyrics && lyricsOn)

  // A new queue (or the first one) means a new up-next list.
  $effect(() => {
    void s.queueId
    api
      .queue()
      .then((q) => (tracks = q.tracks))
      .catch(() => {})
  })

  $effect(() => {
    const id = s.itemId
    lyrics = undefined
    if (!id) return
    api
      .lyrics(id)
      .then((l) => {
        if (s.itemId === id) lyrics = l
      })
      .catch(() => {})
  })

  // The music ran out or was stopped: there's nothing left to show.
  let wasActive = false
  $effect(() => {
    if (music.active) {
      wasActive = true
    } else if (wasActive) {
      wasActive = false
      if (!root.closest('[inert]')) nav.back()
    }
  })

  function seekBy(delta: number) {
    if (!s.duration) return
    api.seek(Math.max(0, Math.min(s.duration - 1, music.position + delta))).catch(() => {})
  }

  function control(el: HTMLElement, c: 'previous' | 'playpause' | 'next') {
    press(el)
    music.command(c)
  }

  // The daemon updates the song's state, and with it the heart, once Jellyfin has it.
  async function toggleFavorite() {
    const id = s.itemId
    const fav = !s.favorite
    if (!id || saving) return
    press(heart)
    saving = true
    try {
      await library.setFavorite(id, fav)
      toast.show(fav ? 'Added to favourites' : 'Removed from favourites')
    } catch (e) {
      toast.show((e as Error).message)
    } finally {
      saving = false
    }
  }

  function toggleLyrics() {
    if (words) press(words)
    lyricsOn = !lyricsOn
  }

  onMount(() =>
    // Left and right on the progress bar skip through the song.
    onKey((key) => {
      if (focusEngine.current !== scrub || (key !== 'left' && key !== 'right')) return false
      seekBy(key === 'left' ? -10 : 10)
      return true
    }, root),
  )
</script>

<div class="now" bind:this={root}>
  {#key cover}
    <div class="bg" style:background-image={cover ? `url(${cover})` : undefined}></div>
  {/key}

  <div class="stage">
    <div class={['cover', { paused: s.state === 'paused' }]}>
      {#key cover}
        {#if cover}<img src={cover} alt="" />{:else}<span>♪</span>{/if}
      {/key}
    </div>

    <div class={['side', { tall: showLyrics }]}>
      <div class="info">
        {#if s.state === 'loading' && !s.title}
          <Spinner />
        {:else if s.state === 'error'}
          <h1>Something went wrong</h1>
          <p class="artist">{s.error}</p>
        {:else}
          <h1>{s.title ?? ''}</h1>
          {#if s.artist}<p class="artist">{s.artist}</p>{/if}
          {#if s.album}<p class="album">{s.album}</p>{/if}
        {/if}
      </div>

      <div class="scrub" bind:this={scrub} {@attach focusable({})}>
        <div class="bar"><span style:width="{progress * 100}%"></span><i style:left="{progress * 100}%"></i></div>
        <div class="times">
          <span>{clock(music.position)}</span>
          <span>{s.count > 1 ? `${s.index + 1} of ${s.count}` : ''}</span>
          <span>-{clock(Math.max(0, s.duration - music.position))}</span>
        </div>
      </div>

      <div class="controls" data-focus-group>
        <button aria-label="Previous" {@attach focusable({ onSelect: () => control(prev, 'previous') })} bind:this={prev}>
          <svg viewBox="0 0 24 24"><path d="M6 5h2v14H6zM20 5v14L9 12z" /></svg>
        </button>
        <button class="main" aria-label={music.playing ? 'Pause' : 'Play'} bind:this={main}
          {@attach focusable({ onSelect: () => control(main, 'playpause'), autofocus: true })}
        >
          {#if music.playing}
            <svg viewBox="0 0 24 24"><path d="M6 5h4v14H6zM14 5h4v14h-4z" /></svg>
          {:else}
            <svg viewBox="0 0 24 24"><path d="M7 4.5v15L19.5 12z" /></svg>
          {/if}
        </button>
        <button aria-label="Next" {@attach focusable({ onSelect: () => control(next, 'next') })} bind:this={next}>
          <svg viewBox="0 0 24 24"><path d="M16 5h2v14h-2zM4 5v14l11-7z" /></svg>
        </button>
        <button
          class={['fav', { on: s.favorite }]}
          aria-label={s.favorite ? 'Remove from favourites' : 'Add to favourites'}
          aria-pressed={!!s.favorite}
          bind:this={heart}
          {@attach focusable({ onSelect: toggleFavorite })}
        >
          <svg viewBox="0 0 24 24">
            {#if s.favorite}
              <path d="M12 21s-7.5-4.6-9.6-9.2C.9 8.4 3 4.5 6.7 4.5c2.1 0 3.6 1.2 5.3 3.1 1.7-1.9 3.2-3.1 5.3-3.1 3.7 0 5.8 3.9 4.3 7.3C19.5 16.4 12 21 12 21z" />
            {:else}
              <path d="M12 21s-7.5-4.6-9.6-9.2C.9 8.4 3 4.5 6.7 4.5c2.1 0 3.6 1.2 5.3 3.1 1.7-1.9 3.2-3.1 5.3-3.1 3.7 0 5.8 3.9 4.3 7.3C19.5 16.4 12 21 12 21zm0-2.4c2.4-1.6 6.2-4.6 7.6-7.6 1-2.2-.3-4.5-2.3-4.5-1.4 0-2.5.9-4.1 2.8L12 10.7l-1.2-1.4C9.2 7.4 8.1 6.5 6.7 6.5c-2 0-3.3 2.3-2.3 4.5 1.4 3 5.2 6 7.6 7.6z" />
            {/if}
          </svg>
        </button>
        {#if hasLyrics}
          <button
            class={['words', { on: showLyrics }]}
            aria-label={showLyrics ? 'Show Up Next' : 'Show lyrics'}
            aria-pressed={showLyrics}
            bind:this={words}
            {@attach focusable({ onSelect: toggleLyrics })}
          >
            <svg viewBox="0 0 24 24">
              <path fill-rule="evenodd" d="M4 3h16a2 2 0 0 1 2 2v11a2 2 0 0 1-2 2h-9l-5 4v-4H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2zm3 5v2h10V8zm0 4v2h7v-2z" />
            </svg>
          </button>
        {/if}
      </div>

      {#if showLyrics && lyrics}
        <Lyrics {lyrics} position={music.position} duration={s.duration} />
      {:else if upNext.length}
        <h2>Up Next</h2>
        <ol class="queue" data-focus-group>
          {#each upNext as { t, i } (i)}
            <li>
              <button {@attach focusable({ onSelect: () => api.playIndex(i).catch(() => {}) })}>
                <img src={img(t.image, 64)} alt="" />
                <span class="name">{t.name}<small>{t.artist}</small></span>
                <span class="len">{clock(t.duration)}</span>
              </button>
            </li>
          {/each}
        </ol>
      {/if}
    </div>
  </div>

  {#if music.playing}
    <div class="eq"><Eq size={18} /></div>
  {/if}
</div>

<style>
  .now {
    position: absolute;
    inset: 0;
    background: var(--bg);
    overflow: hidden;
  }
  .bg {
    position: absolute;
    inset: -120px;
    background-size: cover;
    background-position: center;
    filter: blur(90px) saturate(1.5) brightness(0.38);
    animation: fade-in 900ms var(--ease) backwards;
  }
  @keyframes fade-in {
    from {
      opacity: 0;
    }
  }
  .stage {
    position: relative;
    height: 100%;
    box-sizing: border-box;
    display: grid;
    grid-template-columns: 640px 1fr;
    grid-template-rows: minmax(0, 100%);
    align-items: center;
    gap: 110px;
    padding: var(--safe-y) var(--safe-x);
  }
  .cover {
    width: 640px;
    aspect-ratio: 1;
    border-radius: 20px;
    overflow: hidden;
    background: linear-gradient(135deg, #1c212b, #12151c);
    box-shadow: 0 40px 100px rgba(0, 0, 0, 0.6);
    display: grid;
    place-items: center;
    font-size: 160px;
    color: var(--text-dim);
    transition:
      scale 500ms var(--ease),
      box-shadow 500ms var(--ease);
  }
  .cover.paused {
    scale: 0.9;
    box-shadow: 0 20px 50px rgba(0, 0, 0, 0.45);
  }
  .cover img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    animation: fade-in 500ms var(--ease) backwards;
  }
  .side {
    display: flex;
    flex-direction: column;
    min-width: 0;
    max-height: 100%;
  }
  .side.tall {
    height: 100%;
  }
  .side.tall .info {
    min-height: 0;
  }
  .info {
    min-height: 180px;
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    gap: 8px;
  }
  h1 {
    font-size: 60px;
    font-weight: 800;
    letter-spacing: -1px;
    line-height: 1.08;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .artist {
    font-size: 34px;
    font-weight: 600;
    color: var(--accent);
  }
  .album {
    font-size: 26px;
    color: var(--text-dim);
  }
  .scrub {
    margin-top: 48px;
    padding: 14px 0;
    border-radius: 12px;
  }
  .bar {
    position: relative;
    height: 8px;
    border-radius: 4px;
    background: rgba(255, 255, 255, 0.22);
    transition: height 160ms var(--ease);
  }
  .bar span {
    display: block;
    height: 100%;
    border-radius: inherit;
    background: var(--text);
  }
  .bar i {
    position: absolute;
    top: 50%;
    width: 22px;
    height: 22px;
    border-radius: 50%;
    background: var(--accent);
    translate: -50% -50%;
    scale: 0;
    transition: scale 160ms var(--ease);
  }
  .scrub:global([data-focused]) .bar {
    height: 12px;
  }
  .scrub:global([data-focused]) .bar span {
    background: var(--accent);
  }
  .scrub:global([data-focused]) .bar i {
    scale: 1;
  }
  .times {
    display: flex;
    justify-content: space-between;
    margin-top: 12px;
    font-family: var(--mono);
    font-size: 20px;
    color: var(--text-dim);
  }
  .controls {
    display: flex;
    align-items: center;
    gap: 28px;
    margin-top: 28px;
  }
  .controls button {
    width: 84px;
    height: 84px;
    display: grid;
    place-items: center;
    padding: 0;
    border: 0;
    border-radius: 50%;
    color: var(--text);
    background: rgba(255, 255, 255, 0.1);
    transition:
      transform 160ms var(--ease),
      background 160ms var(--ease),
      color 160ms var(--ease);
  }
  .controls .main {
    width: 108px;
    height: 108px;
  }
  .controls svg {
    width: 40%;
    height: 40%;
    fill: currentColor;
  }
  .controls button:global([data-focused]) {
    transform: scale(1.1);
    background: var(--text);
    color: var(--bg);
  }
  .controls .fav {
    margin-left: 28px;
  }
  .controls :is(.fav, .words).on {
    color: var(--accent);
  }
  .controls .main:global([data-focused]) {
    background: var(--accent);
    color: var(--accent-text);
  }
  h2 {
    margin: 48px 0 12px;
    font-size: 22px;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 1.5px;
    color: var(--text-dim);
  }
  .queue {
    list-style: none;
    margin: 0 -16px;
    padding: 0 0 8px;
    overflow-y: auto;
    scrollbar-width: none;
    min-height: 0;
    max-height: 300px;
    scroll-padding-block: 8px;
  }
  .queue button {
    width: 100%;
    display: grid;
    grid-template-columns: 56px 1fr auto;
    align-items: center;
    gap: 18px;
    padding: 8px 16px;
    font: inherit;
    text-align: left;
    color: var(--text);
    background: none;
    border: 0;
    border-radius: 12px;
    transition:
      background 160ms var(--ease),
      color 160ms var(--ease);
  }
  .queue img {
    width: 56px;
    height: 56px;
    border-radius: 8px;
    object-fit: cover;
    background: var(--surface);
  }
  .queue .name {
    display: flex;
    flex-direction: column;
    min-width: 0;
    font-size: 22px;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .queue small {
    font-size: 18px;
    font-weight: 400;
    color: var(--text-dim);
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .len {
    font-family: var(--mono);
    font-size: 18px;
    color: var(--text-dim);
  }
  .queue button:global([data-focused]) {
    background: var(--text);
    color: var(--bg);
  }
  .queue button:global([data-focused]) :is(small, .len) {
    color: inherit;
    opacity: 0.7;
  }
  .eq {
    position: absolute;
    top: var(--safe-y);
    right: var(--safe-x);
    color: var(--accent);
  }
</style>
