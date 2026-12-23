<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { api, type Server } from '../lib/api'
  import { focusable, focusEngine } from '../lib/focus'
  import { nav } from '../lib/nav.svelte'
  import Spinner from '../components/Spinner.svelte'
  import Button from '../components/Button.svelte'
  import Wifi from './Wifi.svelte'
  import ServerAddress from './ServerAddress.svelte'
  import Profiles from './Profiles.svelte'

  let servers = $state<Server[]>([])
  let searching = $state(true)
  let connecting = $state<string | null>(null)
  let error = $state('')
  let manual = $state<HTMLElement>()
  let cards = $state<HTMLElement>()

  async function discover() {
    searching = true
    error = ''
    try {
      servers = await api.discover()
    } catch {
      servers = []
    }
    searching = false
    // Discovery takes a moment; if nobody moved meanwhile, a found server is the obvious choice.
    await tick()
    const first = cards?.querySelector<HTMLElement>('.card')
    if (servers.length && first && focusEngine.current === manual) focusEngine.focus(first)
  }
  onMount(discover)

  async function connect(server: Server) {
    if (connecting) return
    connecting = server.id
    error = ''
    try {
      await api.setServer(server.url)
      nav.reset(Profiles)
    } catch (e) {
      error = (e as Error).message
    }
    connecting = null
  }
</script>

<section class="welcome">
  <img class="mark" src="/icon.svg" alt="" />
  <h1>Welcome to Pi<span>Couch</span></h1>
  <p class="lead">Choose your Jellyfin server to get started.</p>

  <div class="cards" data-focus-group bind:this={cards}>
    {#each servers as server (server.id)}
      <button class="card" {@attach focusable({ onSelect: () => connect(server), autofocus: true })}>
        <span class="icon">◉</span>
        <strong>{server.name}</strong>
        <small>{server.url.replace(/^https?:\/\//, '')}</small>
        {#if connecting === server.id}<Spinner />{/if}
      </button>
    {/each}
    <button class="card" bind:this={manual} {@attach focusable({ onSelect: () => nav.push(ServerAddress) })}>
      <span class="icon">⌨</span>
      <strong>Enter an address</strong>
      <small>IP address or domain name</small>
    </button>
  </div>

  <p class="hint">
    {#if searching}
      <Spinner /> Looking for servers on your network…
    {:else if error}
      <span class="error">{error}</span>
    {:else if servers.length === 0}
      No servers found automatically. Enter its address instead.
    {/if}
  </p>
  <Button label="Wi-Fi" onselect={() => nav.push(Wifi, { onconnected: discover })} />
</section>

<style>
  .welcome {
    height: 100%;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 24px;
  }
  .mark {
    width: 168px;
    height: 168px;
    filter: drop-shadow(0 24px 48px rgba(0, 0, 0, 0.5));
  }
  h1 {
    font-size: 88px;
    font-weight: 800;
    letter-spacing: -2px;
  }
  h1 span {
    color: var(--accent);
  }
  .lead {
    font-size: 32px;
    color: var(--text-dim);
    margin-bottom: 48px;
  }
  .cards {
    display: flex;
    gap: 40px;
  }
  .card {
    width: 360px;
    height: 240px;
    border: 0;
    border-radius: var(--radius-lg);
    background: var(--surface);
    color: var(--text);
    font: inherit;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 10px;
    transition:
      transform 180ms var(--ease),
      background 180ms var(--ease),
      box-shadow 180ms var(--ease);
  }
  .card:global([data-focused]) {
    transform: scale(1.08);
    background: var(--surface-strong);
    box-shadow:
      0 0 0 4px var(--accent),
      0 24px 60px rgba(0, 0, 0, 0.5);
  }
  .icon {
    font-size: 56px;
    color: var(--accent);
  }
  strong {
    font-size: 30px;
  }
  small {
    font-family: var(--mono);
    font-size: 20px;
    color: var(--text-dim);
  }
  .hint {
    min-height: 40px;
    margin-top: 40px;
    color: var(--text-dim);
    display: flex;
    gap: 14px;
    align-items: center;
  }
  .error {
    color: var(--danger);
  }
</style>
