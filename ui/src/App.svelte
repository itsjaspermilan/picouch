<script lang="ts">
  import { onMount } from 'svelte'
  import { api } from './lib/api'
  import { focusScope } from './lib/focus'
  import { onKey, startInput } from './lib/input'
  import { nav } from './lib/nav.svelte'
  import { session } from './lib/session.svelte'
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
    nav.reset(session.status.server ? Profiles : Welcome)
    ready = true
  }

  onMount(() => {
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
    boot()
    return off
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
