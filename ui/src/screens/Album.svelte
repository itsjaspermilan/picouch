<script lang="ts">
  import { img, keep, library, music as api, type Item } from '../lib/api'
  import { focusable } from '../lib/focus'
  import { clock, duration } from '../lib/format'
  import { cascade } from '../lib/motion'
  import { music } from '../lib/music.svelte'
  import { nav } from '../lib/nav.svelte'
  import { openItem, playMusic } from '../lib/open'
  import Button from '../components/Button.svelte'
  import Eq from '../components/Eq.svelte'
  import Spinner from '../components/Spinner.svelte'
  import Artist from './Artist.svelte'

  let { item }: { item: Item } = $props()

  let tracks = $state<Item[]>([])
  let error = $state('')
  let loading = $state(true)

  $effect.pre(() => {
    const cached = api.albumTracks.peek(item.id)
    if (cached) {
      tracks = cached
      loading = false
    }
    api
      .albumTracks(item.id)
      .then((t) => (tracks = keep(tracks, t)))
      .catch((e) => (error = (e as Error).message))
      .finally(() => (loading = false))
  })

  const cover = $derived(img(item.images.poster, 560))
  const discs = $derived(new Set(tracks.map((t) => t.disc ?? 1)).size > 1)
  const total = $derived(tracks.reduce((s, t) => s + (t.runtime ?? 0), 0))
  const meta = $derived(
    [item.year, tracks.length ? `${tracks.length} ${tracks.length === 1 ? 'song' : 'songs'}` : '', duration(total)]
      .filter(Boolean)
      .join(' · '),
  )

  const isCurrent = (t: Item) => music.active && music.state.itemId === t.id

  async function openArtist() {
    if (!item.artistId) return
    try {
      nav.push(Artist, { item: await library.item(item.artistId) })
    } catch {
      // Not worth a toast; the album is still here.
    }
  }
</script>

<div class="album">
  <div class="bg" style:background-image={cover ? `url(${cover})` : undefined}></div>

  <aside>
    <div class="cover">
      {#if cover}<img src={cover} alt="" />{:else}<span>{item.name}</span>{/if}
    </div>
    <h1>{item.name}</h1>
    {#if item.artist}
      {#if item.artistId}
        <button class="artist" {@attach focusable({ onSelect: openArtist })}>{item.artist}</button>
      {:else}
        <p class="artist">{item.artist}</p>
      {/if}
    {/if}
    {#if meta}<p class="meta">{meta}</p>{/if}
    <div class="actions" data-focus-group>
      <Button variant="primary" label="▶  Play" autofocus onselect={() => playMusic({ id: item.id })} />
      <Button label="⤮  Shuffle" onselect={() => playMusic({ id: item.id, shuffle: true })} />
    </div>
  </aside>

  <div class="list">
    {#if error}
      <p class="note error">{error}</p>
    {:else if loading}
      <div class="note"><Spinner /></div>
    {:else}
      <ol data-focus-group {@attach cascade}>
        {#each tracks as t, i (t.id)}
          {#if discs && (i === 0 || tracks[i - 1].disc !== t.disc)}
            <li class="disc">Disc {t.disc ?? 1}</li>
          {/if}
          <li>
            <button class={['track', { current: isCurrent(t) }]} {@attach focusable({ onSelect: () => openItem(t) })}>
              <span class="num">{#if isCurrent(t)}<Eq playing={music.playing} size={20} />{:else}{t.track ?? i + 1}{/if}</span>
              <span class="name">
                {t.name}
                {#if t.favorite}<span class="heart" aria-label="Favourite">♥</span>{/if}
                {#if t.artist && t.artist !== item.artist}<small>{t.artist}</small>{/if}
              </span>
              <span class="len">{t.runtime ? clock(t.runtime) : ''}</span>
            </button>
          </li>
        {/each}
      </ol>
    {/if}
  </div>
</div>

<style>
  .album {
    position: absolute;
    inset: 0;
    display: grid;
    grid-template-columns: 560px 1fr;
    gap: 96px;
    padding: var(--safe-y) var(--safe-x) 0;
    background: var(--bg);
    overflow: hidden;
  }
  .bg {
    position: absolute;
    inset: -80px;
    background-size: cover;
    background-position: center;
    filter: blur(80px) saturate(1.4) brightness(0.32);
    opacity: 0;
    animation: bg-in 900ms var(--ease) 100ms forwards;
  }
  @keyframes bg-in {
    to {
      opacity: 1;
    }
  }
  aside,
  .list {
    position: relative;
    min-height: 0;
  }
  aside {
    display: flex;
    flex-direction: column;
    gap: 14px;
  }
  .cover {
    width: 560px;
    aspect-ratio: 1;
    border-radius: var(--radius);
    overflow: hidden;
    background: linear-gradient(135deg, #1c212b, #12151c);
    box-shadow: 0 30px 80px rgba(0, 0, 0, 0.55);
    margin-bottom: 18px;
    display: grid;
    place-items: center;
    font-size: 32px;
    font-weight: 700;
    color: var(--text-dim);
  }
  .cover img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  h1 {
    font-size: 44px;
    font-weight: 800;
    letter-spacing: -0.5px;
    line-height: 1.1;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .artist {
    align-self: flex-start;
    font: inherit;
    font-size: 28px;
    font-weight: 600;
    color: var(--accent);
    background: none;
    border: 0;
    padding: 4px 14px;
    margin-left: -14px;
    border-radius: 999px;
    transition:
      background 160ms var(--ease),
      color 160ms var(--ease);
  }
  .artist:global([data-focused]) {
    background: var(--text);
    color: var(--bg);
  }
  .meta {
    font-family: var(--mono);
    font-size: 20px;
    color: var(--text-dim);
  }
  .actions {
    display: flex;
    gap: 16px;
    margin-top: 18px;
  }
  .list {
    overflow-y: auto;
    scrollbar-width: none;
    scroll-padding-block: 40px 80px;
  }
  ol {
    list-style: none;
    padding: 0 0 80px;
    margin: 0;
  }
  .disc {
    font-size: 20px;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 1.5px;
    color: var(--text-dim);
    padding: 28px 24px 10px;
  }
  .track {
    width: 100%;
    display: grid;
    grid-template-columns: 56px 1fr auto;
    align-items: center;
    gap: 16px;
    padding: 16px 24px;
    font: inherit;
    font-size: 24px;
    text-align: left;
    color: var(--text);
    background: none;
    border: 0;
    border-radius: 14px;
    transition:
      background 160ms var(--ease),
      color 160ms var(--ease),
      transform 160ms var(--ease);
  }
  .track:global([data-focused]) {
    background: var(--text);
    color: var(--bg);
    transform: scale(1.02);
  }
  .num,
  .len {
    font-family: var(--mono);
    font-size: 20px;
    color: var(--text-dim);
  }
  .track:global([data-focused]) :is(.num, .len, small) {
    color: inherit;
    opacity: 0.7;
  }
  .num {
    display: flex;
    justify-content: flex-end;
  }
  .current,
  .current .num {
    color: var(--accent);
  }
  .name {
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  small {
    margin-left: 12px;
    font-size: 19px;
    color: var(--text-dim);
  }
  .heart {
    margin-left: 10px;
    font-size: 20px;
    color: var(--accent);
  }
  .track:global([data-focused]) .heart {
    color: inherit;
  }
  .note {
    padding: 80px 24px;
    color: var(--text-dim);
  }
  .error {
    color: var(--danger);
  }
</style>
