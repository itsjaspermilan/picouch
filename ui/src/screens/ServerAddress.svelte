<script lang="ts">
  import { api } from '../lib/api'
  import { nav } from '../lib/nav.svelte'
  import Keyboard from '../components/Keyboard.svelte'
  import Spinner from '../components/Spinner.svelte'
  import Profiles from './Profiles.svelte'

  let address = $state('')
  let busy = $state(false)
  let error = $state('')

  async function connect() {
    if (busy || !address.trim()) return
    busy = true
    error = ''
    try {
      await api.setServer(address)
      nav.reset(Profiles)
    } catch (e) {
      error = (e as Error).message
    }
    busy = false
  }
</script>

<section class="form">
  <div class="intro">
    <h1>Server address</h1>
    <p>For example <code>192.168.1.20</code> or <code>jellyfin.example.com</code>. PiCouch adds the port if needed.</p>
    <p class="status">
      {#if busy}<Spinner /> Connecting…{:else if error}<span class="error">{error}</span>{/if}
    </p>
  </div>
  <Keyboard bind:value={address} mode="url" submitLabel="Connect" onsubmit={connect} />
</section>

<style>
  .form {
    height: 100%;
    display: grid;
    grid-template-columns: 1fr auto;
    align-items: center;
    gap: 96px;
    padding: var(--safe-y) var(--safe-x);
    box-sizing: border-box;
  }
  h1 {
    font-size: 64px;
    font-weight: 800;
    margin-bottom: 24px;
  }
  p {
    font-size: 28px;
    line-height: 1.5;
    color: var(--text-dim);
  }
  code {
    font-family: var(--mono);
    color: var(--text);
  }
  .status {
    margin-top: 32px;
    min-height: 44px;
    display: flex;
    gap: 14px;
    align-items: center;
  }
  .error {
    color: var(--danger);
  }
</style>
