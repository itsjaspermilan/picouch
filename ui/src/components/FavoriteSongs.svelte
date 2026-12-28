<script lang="ts">
  import { img, keep, music as api, type Item } from '../lib/api'
  import { focusable } from '../lib/focus'
  import { clock } from '../lib/format'
  import { cascade } from '../lib/motion'
  import { music } from '../lib/music.svelte'
  import { playMusic } from '../lib/open'
  import Eq from './Eq.svelte'
  import Spinner from './Spinner.svelte'

  /** The profile's favourite songs; choosing one plays them all from there. */
  let { count = $bindable(0) }: { count?: number } = $props()

  const cached = api.favorites.peek()
  let songs = $state<Item[]>(cached ?? [])
  let loading = $state(!cached)
  let error = $state('')

  $effect.pre(() => {
    api
      .favorites()
      .then((s) => (songs = keep(songs, s)))
      .catch((e) => (error = (e as Error).message))
      .finally(() => (loading = false))
  })
  $effect(() => {
    count = songs.length
  })

  const isCurrent = (t: Item) => music.active && music.state.itemId === t.id
</script>

{#if error}
  <p class="note error">{error}</p>
{:else if loading}
  <div class="note"><Spinner /></div>
{:else if !songs.length}
  <p class="note">No favourite songs yet. Songs marked as favourites in Jellyfin show up here.</p>
{:else}
  <ol data-focus-group {@attach cascade}>
    {#each songs as t (t.id)}
      <li>
        <button
          class={['song', { current: isCurrent(t) }]}
          {@attach focusable({ onSelect: () => playMusic({ favorites: true, startId: t.id }) })}
        >
          <span class="cover">
            {#if isCurrent(t)}
              <span class="eq"><Eq playing={music.playing} size={20} /></span>
            {/if}
            {#if t.images.poster}<img src={img(t.images.poster, 64)} alt="" loading="lazy" />{/if}
          </span>
          <span class="name">
            {t.name}
            <small>{[t.artist, t.album].filter(Boolean).join(' · ')}</small>
          </span>
          <span class="len">{t.runtime ? clock(t.runtime) : ''}</span>
        </button>
      </li>
    {/each}
  </ol>
{/if}

<style>
  ol {
    list-style: none;
    margin: 0;
    padding: 24px var(--safe-x) 80px;
  }
  .song {
    width: 100%;
    display: grid;
    grid-template-columns: 64px 1fr auto;
    align-items: center;
    gap: 24px;
    padding: 10px 24px;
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
  .song:global([data-focused]) {
    background: var(--text);
    color: var(--bg);
    transform: scale(1.01);
  }
  .cover {
    position: relative;
    width: 64px;
    height: 64px;
    border-radius: 8px;
    overflow: hidden;
    background: var(--surface);
  }
  .cover img {
    width: 100%;
    height: 100%;
    object-fit: cover;
    display: block;
  }
  .eq {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
    background: rgba(0, 0, 0, 0.55);
    color: var(--accent);
  }
  .name {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 2px;
    white-space: nowrap;
    overflow: hidden;
  }
  .name,
  small {
    text-overflow: ellipsis;
    overflow: hidden;
  }
  small {
    font-size: 19px;
    color: var(--text-dim);
  }
  .len {
    font-family: var(--mono);
    font-size: 20px;
    color: var(--text-dim);
  }
  .song:global([data-focused]) :is(.len, small) {
    color: inherit;
    opacity: 0.7;
  }
  .current {
    color: var(--accent);
  }
  .note {
    padding: 80px var(--safe-x);
    color: var(--text-dim);
  }
  .error {
    color: var(--danger);
  }
</style>
