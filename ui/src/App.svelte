<script lang="ts">
  import { onMount } from 'svelte'
  import { api, markStale, tmdb } from './lib/api'
  import { cubicOut } from 'svelte/easing'
  import { fade } from 'svelte/transition'
  import type { TransitionConfig } from 'svelte/transition'
  import { focusEngine, focusScope } from './lib/focus'
  import { onEvent, onKey, onPower, startInput } from './lib/input'
  import { nav } from './lib/nav.svelte'
  import { music } from './lib/music.svelte'
  import { openNowPlaying } from './lib/open'
  import { player } from './lib/player.svelte'
  import { session } from './lib/session.svelte'
  import { play, soundsWhen, warmUpSounds } from './lib/sound'
  import { showAccent } from './lib/theme'
  import { toast } from './lib/toast.svelte'
  import { updates } from './lib/updates.svelte'
  import MiniPlayer from './components/MiniPlayer.svelte'
  import RemoteStatus from './components/RemoteStatus.svelte'
  import Toast from './components/Toast.svelte'
  import UpdateOverlay from './components/UpdateOverlay.svelte'
  import Home from './screens/Home.svelte'
  import NowPlaying from './screens/NowPlaying.svelte'
  import Player from './screens/Player.svelte'
  import Profiles from './screens/Profiles.svelte'
  import Welcome from './screens/Welcome.svelte'

  let ready = $state(false)
  const topScreen = $derived(nav.stack.at(-1)?.component)

  // Pages slide in from the right and back out to the right; the page underneath
  // drifts left (see .below). Starting over (Home, profile switch) cross-fades.
  const slide = 140
  function screenIn(_: HTMLElement): TransitionConfig {
    // Logging off: the old screen sinks away first, then "Who's watching?" settles in.
    if (nav.direction === 'logoff') {
      return { delay: 260, duration: 520, easing: cubicOut, css: (t) => `opacity: ${t}; transform: scale(${1.06 - 0.06 * t})` }
    }
    if (nav.direction === 'reset') {
      return { duration: 320, easing: cubicOut, css: (t) => `opacity: ${t}; transform: scale(${0.98 + 0.02 * t})` }
    }
    return { duration: 380, easing: cubicOut, css: (t, u) => `opacity: ${t}; transform: translateX(${u * slide}px)` }
  }
  function screenOut(node: HTMLElement): TransitionConfig {
    // Leaving now: stop taking focus and keys while it animates away.
    node.inert = true
    focusEngine.popScope(node)
    if (nav.direction === 'logoff') {
      return {
        duration: 480,
        easing: cubicOut,
        css: (t, u) => `opacity: ${t}; transform: scale(${1 - 0.12 * u}); filter: blur(${u * 14}px) brightness(${1 - 0.5 * u})`,
      }
    }
    if (nav.direction === 'reset') return { duration: 220, css: (t) => `opacity: ${t}` }
    return { duration: 320, easing: cubicOut, css: (t, u) => `opacity: ${t}; transform: translateX(${u * slide}px)` }
  }

  async function boot() {
    for (;;) {
      try {
        session.status = await api.status()
        break
      } catch {
        await new Promise((r) => setTimeout(r, 1000))
      }
    }
    nav.reset(await startScreen())
    ready = true
  }

  /** Like a TV box: come back as whoever was watching last. */
  async function startScreen() {
    const status = session.status!
    if (!status.server) return Welcome
    if (status.activeProfile) {
      try {
        session.profile = await api.activate(status.activeProfile.id)
        return Home
      } catch {
        // Signed out or unreachable: let them pick.
      }
    }
    return Profiles
  }

  /** Power button: stop for the night and hand the TV back to "Who's watching?". */
  function logOff() {
    const last = session.profile
    if (!last) return
    session.profile = null
    play('logoff')
    nav.reset(Profiles, { loggedOff: last.id }, 'logoff')
  }

  $effect(() => showAccent(session.profile?.accent))

  onMount(() => {
    player.start()
    music.start()
    updates.start()
    // The shell is hidden behind a video, so it stays quiet then.
    soundsWhen(() => player.state.state === 'idle')
    warmUpSounds()
    startInput()
    onPower(logOff)
    // Lowest-priority handler: screens can override by registering their own.
    const off = onKey((key) => {
      if (key === 'back') return nav.back()
      if (key === 'home' && session.profile) {
        nav.reset(Home)
        return true
      }
      // Keyboard media keys (the remote's go straight to the daemon).
      if (music.active && (key === 'playpause' || key === 'next' || key === 'previous' || key === 'stop')) {
        music.command(key)
        return true
      }
      if (key === 'menu' && music.active && session.profile) {
        openNowPlaying()
        return true
      }
      return false
    })
    // "Dune is ready to watch" — not while a film is playing.
    const offNotify = onEvent('notify', (n: { title: string; message: string; image?: string }) => {
      if (player.state.state !== 'idle') return
      toast.showCard({ title: n.title, message: n.message, image: tmdb(n.image, 300, 'backdrop') })
    })
    // Request statuses and Seerr settings change on the server side.
    const offRequests = onEvent('requests', markStale)
    const offSeerr = onEvent('seerr', markStale)
    boot()
    return () => {
      off()
      offNotify()
      offRequests()
      offSeerr()
    }
  })
</script>

{#if !ready}
  <div class="splash" out:fade={{ duration: 400 }}><h1>Pi<span>Couch</span></h1></div>
{/if}

{#each nav.stack as entry, i (entry.id)}
  <div
    class={['screen', { below: i < nav.stack.length - 1 }]}
    inert={i < nav.stack.length - 1}
    in:screenIn
    out:screenOut
    {@attach focusScope}
  >
    <entry.component {...entry.props} />
  </div>
{/each}

<Toast />
<RemoteStatus />
<MiniPlayer hidden={!session.profile || topScreen === NowPlaying || topScreen === Player} />
{#if updates.running || updates.failed}
  <UpdateOverlay />
{/if}

<style>
  .splash {
    position: fixed;
    inset: 0;
    display: grid;
    place-items: center;
  }
  .splash h1 {
    animation: splash-in 900ms var(--ease) backwards;
    font-size: 128px;
    font-weight: 800;
    letter-spacing: -4px;
  }
  .splash span {
    color: var(--accent);
  }
  @keyframes splash-in {
    from {
      opacity: 0;
      scale: 0.94;
      filter: blur(8px);
    }
  }
  .screen {
    position: fixed;
    inset: 0;
    transition:
      transform 380ms var(--ease),
      opacity 380ms var(--ease),
      visibility 0s;
  }
  .below {
    opacity: 0;
    visibility: hidden;
    transform: translateX(-80px);
    transition:
      transform 380ms var(--ease),
      opacity 300ms var(--ease),
      visibility 0s 380ms;
  }
</style>
