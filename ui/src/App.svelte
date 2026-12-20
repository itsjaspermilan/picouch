<script lang="ts">
  import { onMount } from 'svelte'

  type Status = { version: string; hostname: string }

  let status = $state<Status | null>(null)
  let now = $state(new Date())

  onMount(() => {
    const tick = setInterval(() => (now = new Date()), 1000)
    const poll = async () => {
      try {
        const res = await fetch('/api/status')
        status = res.ok ? await res.json() : null
      } catch {
        status = null
      }
    }
    poll()
    const statusTimer = setInterval(poll, 5000)
    return () => {
      clearInterval(tick)
      clearInterval(statusTimer)
    }
  })

  const time = $derived(now.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }))
</script>

<main>
  <header>
    <span class="clock">{time}</span>
  </header>
  <section class="hero">
    <h1>Pi<span>Couch</span></h1>
    <p>
      {#if status}
        Ready on {status.hostname} · {status.version}
      {:else}
        Connecting…
      {/if}
    </p>
  </section>
</main>

<style>
  main {
    height: 100%;
    display: grid;
    grid-template-rows: auto 1fr;
    padding: 48px 80px;
    box-sizing: border-box;
  }
  header {
    display: flex;
    justify-content: flex-end;
  }
  .clock {
    font-size: 32px;
    color: var(--text-dim);
  }
  .hero {
    align-self: center;
    text-align: center;
  }
  h1 {
    font-size: 128px;
    font-weight: 800;
    letter-spacing: -4px;
    margin: 0;
  }
  h1 span {
    color: var(--accent);
  }
  p {
    font-size: 28px;
    color: var(--text-dim);
  }
</style>
