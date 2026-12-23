<script lang="ts">
  import { onMount } from 'svelte'
  import { channelItem, guideHours, img, library, live, playback, type Item } from '../lib/api'
  import { episodeCode } from '../lib/format'
  import { onKey, type Key } from '../lib/input'
  import { nav } from '../lib/nav.svelte'
  import { player } from '../lib/player.svelte'
  import Backdrop from '../components/Backdrop.svelte'
  import Spinner from '../components/Spinner.svelte'

  /**
   * Stands behind mpv's window: artwork while a video starts, and errors.
   * mpv draws the picture and its own overlay; this screen leaves when playback ends.
   */
  let { item, fromStart = false }: { item: Item; fromStart?: boolean } = $props()

  // Starts as the item we were opened with; autoplay replaces it.
  // svelte-ignore state_referenced_locally
  let current = $state<Item>(item)
  let localError = $state('')
  let seen = false
  let root: HTMLElement

  const error = $derived(localError || (player.state.state === 'error' ? (player.state.error ?? 'Something went wrong') : ''))
  const title = $derived(current.type === 'Episode' ? (current.seriesName ?? current.name) : current.name)
  const isLive = $derived(current.type === 'TvChannel')
  const subtitle = $derived(
    current.type === 'Episode'
      ? `${episodeCode(current)} · ${current.name}`
      : isLive && player.state.itemId === current.id && player.state.title !== current.name
        ? (player.state.title ?? '')
        : '',
  )

  onMount(() => {
    playback.play(item.id, fromStart).catch((e) => (localError = (e as Error).message))
    return onKey((key: Key) => {
      if (localError) {
        if (key === 'back' || key === 'home') return false
        return true
      }
      playback.key(key).catch(() => {})
      return true
    }, root)
  })

  $effect(() => {
    const st = player.state
    if (st.state !== 'idle') seen = true
    else if (seen) {
      seen = false
      nav.back()
    }
    // Changed channel: the guide already knows it.
    if (st.itemId && st.itemId !== current.id && st.type === 'TvChannel') {
      const ch = [live.guide.peek(guideHours), live.guide.peek(0)].flatMap((g) => g?.channels ?? []).find((c) => c.id === st.itemId)
      current = ch
        ? channelItem(ch)
        : { id: st.itemId, type: 'TvChannel', name: st.channel ?? '', played: false, favorite: false, images: {} }
    }
    // Autoplay moved on to the next episode: show its artwork.
    else if (st.itemId && st.itemId !== current.id && st.state === 'loading') {
      library
        .item(st.itemId)
        .then((it) => (current = it))
        .catch(() => {})
    }
  })
</script>

<div class="player" bind:this={root}>
  <Backdrop url={current.images.backdrop ?? current.images.thumb} dim={0.7} delay={0} />
  <div class="content">
    {#if current.images.logo}
      <img class="logo" src={img(current.images.logo, 520)} alt={title} />
    {:else}
      <h1>{title}</h1>
    {/if}
    {#if subtitle}<p class="sub">{subtitle}</p>{/if}
    {#if error}
      <p class="error">{error}</p>
      <p class="hint">Press Back to return</p>
    {:else}
      <p class="status"><Spinner /> <span>{isLive ? 'Tuning in…' : 'Starting…'}</span></p>
    {/if}
  </div>
</div>

<style>
  .player {
    position: absolute;
    inset: 0;
    background: #000;
  }
  .content {
    position: absolute;
    left: var(--safe-x);
    bottom: calc(var(--safe-y) + 40px);
    display: flex;
    flex-direction: column;
    gap: 18px;
    max-width: 1000px;
    animation: rise 420ms var(--ease);
  }
  @keyframes rise {
    from {
      opacity: 0;
      transform: translateY(10px);
    }
  }
  .logo {
    max-width: 520px;
    max-height: 150px;
    object-fit: contain;
    object-position: left bottom;
    align-self: flex-start;
    filter: drop-shadow(0 4px 24px rgba(0, 0, 0, 0.5));
  }
  h1 {
    font-size: 64px;
    font-weight: 800;
    letter-spacing: -1.5px;
    line-height: 1.05;
  }
  .sub {
    font-size: 28px;
    color: var(--text-dim);
  }
  .status {
    display: flex;
    align-items: center;
    gap: 16px;
    font-size: 24px;
    color: var(--text-dim);
    margin-top: 12px;
  }
  .error {
    font-size: 28px;
    color: var(--text);
    margin-top: 12px;
  }
  .hint {
    font-family: var(--mono);
    font-size: 20px;
    color: var(--text-dim);
  }
</style>
