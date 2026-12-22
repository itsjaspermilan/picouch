<script lang="ts">
  import { img, keep, music as api, type Item } from '../lib/api'
  import { cascade } from '../lib/motion'
  import { openItem, playMusic } from '../lib/open'
  import Backdrop from '../components/Backdrop.svelte'
  import Button from '../components/Button.svelte'
  import Card from '../components/Card.svelte'
  import Spinner from '../components/Spinner.svelte'

  let { item }: { item: Item } = $props()

  let albums = $state<Item[]>([])
  let error = $state('')
  let loading = $state(true)

  $effect.pre(() => {
    const cached = api.artistAlbums.peek(item.id)
    if (cached) {
      albums = cached
      loading = false
    }
    api
      .artistAlbums(item.id)
      .then((a) => (albums = keep(albums, a)))
      .catch((e) => (error = (e as Error).message))
      .finally(() => (loading = false))
  })

  const portrait = $derived(img(item.images.poster, 280))
  const count = $derived(albums.length ? `${albums.length} ${albums.length === 1 ? 'album' : 'albums'}` : '')
</script>

<div class="artist">
  <Backdrop url={item.images.backdrop ?? albums[0]?.images.poster} dim={0.75} />
  <div class="page">
    <header>
      <div class="portrait">
        {#if portrait}<img src={portrait} alt="" />{:else}<span>{item.name.slice(0, 1)}</span>{/if}
      </div>
      <div class="info">
        <h1>{item.name}</h1>
        {#if count}<p class="meta">{count}</p>{/if}
        <div class="actions" data-focus-group>
          <Button variant="primary" label="▶  Play" autofocus onselect={() => playMusic({ id: item.id })} />
          <Button label="⤮  Shuffle" onselect={() => playMusic({ id: item.id, shuffle: true })} />
        </div>
      </div>
    </header>

    {#if error}
      <p class="note error">{error}</p>
    {:else if loading}
      <div class="note"><Spinner /></div>
    {:else}
      <h2>Albums</h2>
      <div class="grid" data-focus-group {@attach cascade}>
        {#each albums as a (a.id)}
          <Card item={a} width={210} subtitle={a.year ? String(a.year) : ''} onselect={openItem} />
        {/each}
      </div>
    {/if}
  </div>
</div>

<style>
  .artist {
    position: absolute;
    inset: 0;
    background: var(--bg);
  }
  .page {
    position: absolute;
    inset: 0;
    overflow-y: auto;
    scrollbar-width: none;
    scroll-padding-block: 60px 80px;
    padding: var(--safe-y) var(--safe-x) 80px;
  }
  header {
    display: flex;
    align-items: center;
    gap: 56px;
    margin: 40px 0 56px;
  }
  .portrait {
    width: 280px;
    height: 280px;
    flex: none;
    border-radius: 50%;
    overflow: hidden;
    background: linear-gradient(135deg, #1c212b, #12151c);
    box-shadow: 0 24px 64px rgba(0, 0, 0, 0.5);
    display: grid;
    place-items: center;
    font-size: 120px;
    font-weight: 800;
    color: var(--text-dim);
  }
  .portrait img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .info {
    display: flex;
    flex-direction: column;
    gap: 12px;
  }
  h1 {
    font-size: 72px;
    font-weight: 800;
    letter-spacing: -1px;
    line-height: 1.05;
  }
  .meta {
    font-family: var(--mono);
    font-size: 20px;
    color: var(--text-dim);
  }
  .actions {
    display: flex;
    gap: 16px;
    margin-top: 16px;
  }
  h2 {
    font-size: 30px;
    font-weight: 700;
    margin-bottom: 24px;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(7, 210px);
    justify-content: space-between;
    gap: 8px 0;
  }
  .note {
    padding: 40px 0;
    color: var(--text-dim);
  }
  .error {
    color: var(--danger);
  }
</style>
