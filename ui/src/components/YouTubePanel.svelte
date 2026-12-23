<script lang="ts">
  import { onMount } from 'svelte'
  import type { Attachment } from 'svelte/attachments'
  import { api, type YouTubeState } from '../lib/api'
  import { focusEngine } from '../lib/focus'
  import { onEvent, onKey } from '../lib/input'
  import { session } from '../lib/session.svelte'
  import { toast } from '../lib/toast.svelte'
  import Spinner from './Spinner.svelte'

  let yt = $state<YouTubeState | null>(null)
  let opening = $state(false)
  let root: HTMLElement
  let glyph: HTMLElement
  let zoom: HTMLElement

  const mine = $derived(!!yt?.running && yt.profile === session.profile?.id)
  const signedIn = $derived(!!session.profile && !!yt?.signedIn?.includes(session.profile.id))
  const name = $derived(session.profile?.name ?? 'you')
  /** The red tile fills the TV while YouTube starts and while it's on screen, and shrinks back when you return. */
  const cover = $derived(opening || !!yt?.visible)

  onMount(() => {
    api.youtube().then((s) => (yt = s)).catch(() => {})
    const offEvent = onEvent('youtube', (s: YouTubeState) => {
      yt = s
      if ((s.visible && !s.loading) || !s.running) opening = false
    })
    // Down (or OK) on the YouTube tab goes in; the tab bar is the only thing to focus here.
    const offKey = onKey((key) => {
      if (key !== 'down' && key !== 'select') return false
      if (!focusEngine.current?.closest('.tabs')) return false
      open()
      return true
    }, root)
    return () => {
      offEvent()
      offKey()
    }
  })

  function measure() {
    const r = glyph.getBoundingClientRect()
    const s = zoom.style
    s.setProperty('--t', `${r.top}px`)
    s.setProperty('--l', `${r.left}px`)
    s.setProperty('--b', `${innerHeight - r.bottom}px`)
    s.setProperty('--r', `${innerWidth - r.right}px`)
    s.setProperty('--cx', `${r.left + r.width / 2}px`)
    s.setProperty('--cy', `${r.top + r.height / 2}px`)
  }

  async function open() {
    if (opening) return
    measure()
    opening = true
    try {
      yt = await api.openYouTube()
      if (yt.visible && !yt.loading) opening = false
    } catch (e) {
      opening = false
      toast.show(e instanceof Error ? e.message : 'YouTube didn’t start')
    }
  }

  /** The zoom lives on <body> so it can cover the tab bar too. */
  const toBody: Attachment<HTMLElement> = (el) => {
    document.body.append(el)
    return () => el.remove()
  }
</script>

<section class="youtube" bind:this={root}>
  <div class="glyph" bind:this={glyph} aria-hidden="true">
    <svg viewBox="0 0 24 24"><path d="M9 7.5v9l7.5-4.5z" /></svg>
  </div>

  <div class="copy">
    <h1>YouTube</h1>
    {#if signedIn}
      <p class="lede">{name}’s subscriptions, history and Premium — right where {name} left off.</p>
    {:else}
      <p class="lede">
        Sign in once with {name}’s Google account: pick <em>Sign in</em> in YouTube and scan the code with your phone.
        It stays signed in for {name} only.
      </p>
    {/if}

    <p class="prompt">
      <span class="chevron" aria-hidden="true">
        <svg viewBox="0 0 24 24"><path d="M6.4 8.6 12 14.2l5.6-5.6L19 10l-7 7-7-7z" /></svg>
      </span>
      {mine ? 'Back to YouTube' : signedIn ? 'Open YouTube' : 'Open YouTube to sign in'}
    </p>

    <p class="hint">
      <span class="mono">HOME</span> or <span class="mono">BACK</span> on YouTube’s home screen brings you back.{#if signedIn}&ensp;To sign out, go to Settings.{/if}
    </p>
  </div>
</section>

<div class={['zoom', { cover }]} bind:this={zoom} {@attach toBody} aria-hidden="true">
  <svg class="play" viewBox="0 0 24 24"><path d="M9 7.5v9l7.5-4.5z" /></svg>
  <div class="status">
    <Spinner />
    <span>{signedIn ? `Opening ${name}’s YouTube` : 'Opening YouTube'}</span>
  </div>
</div>

<style>
  .youtube {
    height: 100%;
    box-sizing: border-box;
    padding: 0 var(--safe-x) calc(var(--safe-y) + 24px);
    display: flex;
    align-items: flex-end;
    gap: 64px;
  }
  .glyph {
    flex: none;
    width: 320px;
    aspect-ratio: 1;
    border-radius: 72px;
    display: grid;
    place-items: center;
    background:
      radial-gradient(120% 120% at 20% 10%, rgba(255, 255, 255, 0.22), transparent 55%),
      linear-gradient(145deg, #ff3b30, #b3121b);
    box-shadow:
      0 40px 80px rgba(179, 18, 27, 0.35),
      inset 0 1px 0 rgba(255, 255, 255, 0.25);
  }
  .glyph svg {
    width: 58%;
    fill: #fff;
    filter: drop-shadow(0 6px 12px rgba(0, 0, 0, 0.25));
  }
  .copy {
    display: flex;
    flex-direction: column;
    gap: 20px;
    max-width: 1100px;
  }
  h1 {
    font-size: 88px;
    font-weight: 800;
    letter-spacing: -2px;
    line-height: 1;
  }
  .lede {
    font-size: 30px;
    color: var(--text-dim);
    line-height: 1.35;
  }
  .lede em {
    font-style: normal;
    color: var(--text);
    font-weight: 600;
  }
  .prompt {
    align-self: flex-start;
    display: flex;
    align-items: center;
    gap: 14px;
    margin-top: 16px;
    padding: 14px 30px 14px 18px;
    border-radius: 999px;
    background: var(--text);
    color: var(--bg);
    font-size: 28px;
    font-weight: 700;
    box-shadow: 0 16px 40px rgba(0, 0, 0, 0.4);
  }
  .chevron {
    display: grid;
    place-items: center;
    width: 44px;
    height: 44px;
    border-radius: 50%;
    background: #e62117;
  }
  .chevron svg {
    width: 32px;
    fill: #fff;
    animation: nudge 1.6s var(--ease) infinite;
  }
  @keyframes nudge {
    0%,
    55%,
    100% {
      transform: translateY(-2px);
    }
    25% {
      transform: translateY(5px);
    }
  }
  .hint {
    margin-top: 12px;
    font-size: 22px;
    color: var(--text-dim);
    line-height: 1.5;
  }
  .mono {
    font-family: var(--mono);
    font-size: 18px;
    letter-spacing: 1px;
    padding: 2px 8px;
    border-radius: 6px;
    background: var(--surface);
    color: var(--text);
  }

  /* Pressing down grows the tile into the whole screen, YouTube's red standing in until it has loaded. */
  .zoom {
    position: fixed;
    inset: 0;
    z-index: 50;
    pointer-events: none;
    visibility: hidden;
    background:
      radial-gradient(120% 120% at 20% 10%, rgba(255, 255, 255, 0.16), transparent 55%),
      linear-gradient(145deg, #ff3b30, #b3121b);
    clip-path: inset(var(--t, 50%) var(--r, 50%) var(--b, 50%) var(--l, 50%) round 72px);
    transition:
      clip-path 520ms var(--ease),
      visibility 0s 520ms;
  }
  .zoom.cover {
    visibility: visible;
    clip-path: inset(0 0 0 0 round 0);
    transition:
      clip-path 520ms var(--ease),
      visibility 0s;
  }
  .play {
    position: absolute;
    left: var(--cx);
    top: var(--cy);
    width: 186px;
    translate: -50% -50%;
    fill: #fff;
    transition:
      left 520ms var(--ease),
      top 520ms var(--ease),
      scale 520ms var(--ease),
      opacity 300ms var(--ease) 220ms;
  }
  .cover .play {
    left: 50%;
    top: 50%;
    scale: 1.6;
    opacity: 0;
  }
  .status {
    position: absolute;
    left: 50%;
    top: 50%;
    translate: -50% -50%;
    display: flex;
    align-items: center;
    gap: 20px;
    font-size: 32px;
    font-weight: 700;
    color: #fff;
    white-space: nowrap;
    opacity: 0;
    transition: opacity 200ms var(--ease);
  }
  .cover .status {
    opacity: 1;
    transition: opacity 300ms var(--ease) 420ms;
  }
  .status :global(.spinner) {
    border-color: rgba(255, 255, 255, 0.3);
    border-top-color: #fff;
  }
</style>
