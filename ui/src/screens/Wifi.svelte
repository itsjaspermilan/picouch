<script lang="ts">
  import { onMount } from 'svelte'
  import Button from '../components/Button.svelte'
  import Keyboard from '../components/Keyboard.svelte'
  import Spinner from '../components/Spinner.svelte'
  import { api, type WifiNetwork } from '../lib/api'
  import { focusable } from '../lib/focus'
  import { onKey } from '../lib/input'
  import { nav } from '../lib/nav.svelte'
  import { toast } from '../lib/toast.svelte'

  let { onconnected }: { onconnected?: () => void } = $props()
  let root: HTMLElement
  let networks = $state<WifiNetwork[]>([])
  let selected = $state<WifiNetwork | null>(null)
  let password = $state('')
  let scanning = $state(true)
  let joining = $state(false)
  let error = $state('')

  async function scan() {
    scanning = true
    error = ''
    try {
      networks = await api.wifi()
    } catch (e) {
      error = (e as Error).message
    } finally {
      scanning = false
    }
  }

  onMount(() => {
    scan()
    return onKey((key) => {
      if (joining) return true
      if (key !== 'back' || !selected) return false
      selected = null
      password = ''
      error = ''
      return true
    }, root)
  })

  async function join() {
    if (!selected || joining) return
    const { ssid } = selected
    joining = true
    error = ''
    try {
      await api.connectWifi(ssid, password)
      toast.show(`Connected to ${ssid}`)
      if (!root.closest('[inert]') && root.isConnected) {
        nav.back()
        onconnected?.()
      }
    } catch (e) {
      error = (e as Error).message
    } finally {
      password = ''
      joining = false
    }
  }
</script>

<section bind:this={root}>
  {#if selected}
    <h1>{selected.ssid}</h1>
    {#if joining}
      <p><Spinner /> Connecting…</p>
    {:else}
      <p class={{ error: !!error }}>{error || (selected.secured ? 'Enter the Wi-Fi password.' : 'This network has no password.')}</p>
      {#if selected.secured}
        <Keyboard bind:value={password} mode="password" submitLabel="Connect" onsubmit={join} />
      {:else}
        <Button label="Connect" variant="primary" onselect={join} />
      {/if}
    {/if}
  {:else}
    <h1>Wi-Fi</h1>
    {#if scanning}
      <p><Spinner /> Looking for networks…</p>
    {:else}
      <p class={{ error: !!error }}>{error || (networks.length ? 'Choose a network for this TV.' : 'No networks found.')}</p>
      {#each networks as network (network.ssid)}
        <button {@attach focusable({ onSelect: () => {
          if (network.connected) toast.show(`Already connected to ${network.ssid}`)
          else selected = network
        } })}>
          <strong>{network.ssid}</strong>
          <span>{network.connected ? 'Connected' : network.secured ? 'Secured' : 'Open'} · {network.signal}%</span>
        </button>
      {/each}
      <Button label="Scan again" onselect={scan} />
    {/if}
  {/if}
</section>

<style>
  section {
    height: 100%;
    box-sizing: border-box;
    overflow-y: auto;
    scrollbar-width: none;
    scroll-padding: var(--safe-y);
    padding: var(--safe-y) 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 22px;
  }
  h1 {
    font-size: 60px;
    max-width: 90%;
    overflow-wrap: anywhere;
  }
  p {
    display: flex;
    gap: 16px;
    color: var(--text-dim);
    margin-bottom: 20px;
  }
  .error {
    color: var(--danger);
  }
  button {
    width: 1040px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 32px;
    padding: 26px 36px;
    border: 0;
    border-radius: var(--radius);
    background: var(--surface);
    color: var(--text);
    font: inherit;
  }
  strong {
    white-space: pre;
    overflow: hidden;
    text-overflow: ellipsis;
    font-size: 30px;
  }
  span {
    flex: none;
    color: var(--text-dim);
  }
  button:global([data-focused]) {
    background: var(--accent);
    color: var(--accent-text);
  }
  button:global([data-focused]) span {
    color: inherit;
  }
</style>
