<script lang="ts">
  import { onMount } from 'svelte'
  import { api, tmdb } from './lib/api'
  import { focusScope } from './lib/focus'
  import { onEvent, onKey, startInput } from './lib/input'
  import { nav } from './lib/nav.svelte'
  import { player } from './lib/player.svelte'
  import { session } from './lib/session.svelte'
  import { toast } from './lib/toast.svelte'
  import Toast from './components/Toast.svelte'
  import Home from './screens/Home.svelte'
  import Profiles from './screens/Profiles.svelte'
  import Welcome from './screens/Welcome.svelte'

  let ready = $state(false)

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

  onMount(() => {
    player.start()
    startInput()
    // Lowest-priority handler: screens can override by registering their own.
    const off = onKey((key) => {
      if (key === 'back') return nav.back()
      if (key === 'home' && session.profile) {
        nav.reset(Home)
        return true
      }
      return false
    })
    // "Dune is ready to watch" — not while a film is playing.
    const offNotify = onEvent('notify', (n: { title: string; message: string; image?: string }) => {
      if (player.state.state !== 'idle') return
      toast.showCard({ title: n.title, message: n.message, image: tmdb(n.image, 300, 'backdrop') })
    })
    boot()
    return () => {
      off()
      offNotify()
    }
  })
</script>

{#if !ready}
  <div class="splash"><h1>Pi<span>Couch</span></h1></div>
{/if}

{#each nav.stack as entry, i (entry.id)}
  <div
    class={['screen', { hidden: i < nav.stack.length - 1 }]}
    inert={i < nav.stack.length - 1}
    {@attach focusScope}
  >
    <entry.component {...entry.props} />
  </div>
{/each}

<Toast />

<style>
  .splash {
    position: fixed;
    inset: 0;
    display: grid;
    place-items: center;
  }
  .splash h1 {
    font-size: 128px;
    font-weight: 800;
    letter-spacing: -4px;
  }
  .splash span {
    color: var(--accent);
  }
  .screen {
    position: fixed;
    inset: 0;
    animation: screen-in 280ms var(--ease);
  }
  .hidden {
    visibility: hidden;
  }
</style>
