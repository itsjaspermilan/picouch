<script lang="ts">
  import { onMount } from 'svelte'
  import { seerr, type SeerrFound } from '../lib/api'
  import Button from './Button.svelte'
  import Keyboard from './Keyboard.svelte'
  import Spinner from './Spinner.svelte'

  /** Connects PiCouch to a Seerr server: found automatically, or typed in. */
  let { onconnected }: { onconnected: () => void } = $props()

  let found = $state<SeerrFound[] | null>(null)
  let typing = $state(false)
  let address = $state('')
  let busy = $state(false)
  let error = $state('')

  onMount(async () => {
    try {
      found = await seerr.detect()
    } catch {
      found = []
    }
    if (!found.length) typing = true
  })

  async function connect(to: string) {
    if (busy || !to.trim()) return
    busy = true
    error = ''
    try {
      const st = await seerr.connect(to)
      if (st.error) error = st.error
      else onconnected()
    } catch (e) {
      error = (e as Error).message
    }
    busy = false
  }

  const host = (url: string) => url.replace(/^https?:\/\//, '')
</script>

<section class="setup">
  <div class="intro">
    <p class="kicker">Discover</p>
    <h1>Find something new.<br />Ask for it with a click.</h1>
    <p>
      Connect <strong>Seerr</strong> to browse what's trending, explore by genre, mood or studio, and request anything that
      isn't in your library yet. Everyone is signed in automatically with their own profile.
    </p>
    {#if found === null}
      <p class="status"><Spinner /> Looking for Seerr on your network…</p>
    {:else if !typing}
      <div class="choices" data-focus-group>
        {#each found as f, i (f.url)}
          <Button
            variant="primary"
            autofocus={i === 0}
            label={`Connect to ${host(f.url)}`}
            onselect={() => connect(f.url)}
          />
        {/each}
        <Button label="Enter address" onselect={() => (typing = true)} />
      </div>
      <p class="found">
        {#each found as f (f.url)}<span>Found {f.name} {f.version ? `v${f.version}` : ''} at <code>{host(f.url)}</code></span>{/each}
      </p>
    {/if}
    <p class="status">
      {#if busy}<Spinner /> Connecting…{:else if error}<span class="error">{error}</span>{/if}
    </p>
  </div>
  {#if typing}
    <Keyboard bind:value={address} mode="url" submitLabel="Connect" onsubmit={() => connect(address)} />
  {/if}
</section>

<style>
  .setup {
    height: 100%;
    display: grid;
    grid-template-columns: 1fr auto;
    align-items: center;
    gap: 96px;
    padding: 0 var(--safe-x) var(--safe-y);
    box-sizing: border-box;
    background: radial-gradient(900px 500px at 20% 90%, color-mix(in srgb, var(--accent) 10%, transparent), transparent 70%);
  }
  .intro {
    display: flex;
    flex-direction: column;
    gap: 24px;
    max-width: 980px;
  }
  .kicker {
    font-family: var(--mono);
    font-size: 18px;
    letter-spacing: 3px;
    text-transform: uppercase;
    color: var(--accent);
  }
  h1 {
    font-size: 68px;
    font-weight: 800;
    letter-spacing: -1.5px;
    line-height: 1.08;
  }
  p {
    font-size: 26px;
    line-height: 1.5;
    color: var(--text-dim);
  }
  strong {
    color: var(--text);
  }
  .choices {
    display: flex;
    gap: 20px;
    margin-top: 16px;
  }
  .found {
    display: flex;
    flex-direction: column;
    font-size: 20px;
  }
  code {
    font-family: var(--mono);
    color: var(--text);
  }
  .status {
    min-height: 44px;
    display: flex;
    gap: 14px;
    align-items: center;
  }
  .error {
    color: var(--danger);
  }
</style>
