<script lang="ts">
  import { onDestroy, onMount } from 'svelte'
  import { cubicOut } from 'svelte/easing'
  import { fly } from 'svelte/transition'
  import { api, ApiError, type Profile } from '../lib/api'
  import { focusable } from '../lib/focus'
  import { nav } from '../lib/nav.svelte'
  import { session } from '../lib/session.svelte'
  import { play } from '../lib/sound'
  import { restoreAccent, showAccent } from '../lib/theme'
  import Avatar from '../components/Avatar.svelte'
  import Button from '../components/Button.svelte'
  import Spinner from '../components/Spinner.svelte'
  import Home from './Home.svelte'
  import SignIn from './SignIn.svelte'
  import Welcome from './Welcome.svelte'
  import Wifi from './Wifi.svelte'

  /** Set after a log off: who was watching, focused again and the avatars rise in. */
  let { loggedOff }: { loggedOff?: string } = $props()

  let profiles = $state<Profile[] | null>(null)
  let error = $state('')
  let opening = $state<string | null>(null)

  // Decided once, when the screen opens.
  // svelte-ignore state_referenced_locally
  const lastActive = loggedOff ?? session.profile?.id ?? session.status?.activeProfile?.id

  function rise(node: Element, { index }: { index: number }) {
    if (!loggedOff) return { duration: 0 }
    return fly(node, { y: 60, opacity: 0, delay: 380 + index * 70, duration: 560, easing: cubicOut })
  }

  async function load() {
    error = ''
    try {
      profiles = await api.profiles()
    } catch (e) {
      error = (e as Error).message
      profiles = []
    }
  }
  onMount(load)
  // Back to whoever is watching (or the default) when this screen goes away.
  onDestroy(restoreAccent)

  async function choose(p: Profile) {
    if (opening) return
    if (!p.signedIn) return nav.push(SignIn, { profile: p })
    opening = p.id
    try {
      session.profile = await api.activate(p.id)
      play('logon')
      nav.reset(Home)
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) nav.push(SignIn, { profile: { ...p, signedIn: false } })
      else error = (e as Error).message
    }
    opening = null
  }

  async function changeServer() {
    await api.forgetServer().catch(() => {})
    session.profile = null
    nav.reset(Welcome)
  }
</script>

<section class="profiles">
  <h1>Who's watching?</h1>

  {#if profiles === null}
    <Spinner />
  {:else}
    <div class="row" data-focus-group>
      {#each profiles as p, i (p.id)}
        <button
          class="profile"
          in:rise|global={{ index: i }}
          {@attach focusable({
            onSelect: () => choose(p),
            onFocus: () => showAccent(p.accent),
            autofocus: p.id === (lastActive ?? profiles?.[0]?.id),
          })}
        >
          <div class="ring"><Avatar profile={p} size={220} /></div>
          <span class="name">{p.name}</span>
          <span class="state">
            {#if opening === p.id}<Spinner />{:else if !p.signedIn}Sign in{/if}
          </span>
        </button>
      {/each}
    </div>
  {/if}

  <p class="error">{error}</p>

  <!-- Rendered with the profiles so focus starts on a profile, not here. -->
  {#if profiles !== null}
    <footer>
      {#if error}<Button label="Try again" onselect={load} />{/if}
      <Button variant="quiet" label="Wi-Fi" onselect={() => nav.push(Wifi, { onconnected: load })} />
      <Button variant="quiet" label="Change server" onselect={changeServer} />
    </footer>
  {/if}
</section>

<style>
  .profiles {
    height: 100%;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 64px;
    position: relative;
    /* Takes on the focused person's colour; --accent fades between them. */
    background: radial-gradient(
      1400px 900px at 50% 115%,
      color-mix(in srgb, var(--accent) 30%, transparent),
      transparent 70%
    );
  }
  h1 {
    font-size: 64px;
    font-weight: 700;
  }
  .row {
    display: flex;
    gap: 72px;
  }
  .profile {
    border: 0;
    background: none;
    color: var(--text-dim);
    font: inherit;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 22px;
    transition: color 180ms var(--ease);
  }
  .ring {
    border-radius: 50%;
    padding: 6px;
    transition:
      transform 220ms var(--ease),
      box-shadow 220ms var(--ease);
  }
  .profile:global([data-focused]) {
    color: var(--text);
  }
  .profile:global([data-focused]) .ring {
    transform: scale(1.12);
    box-shadow:
      0 0 0 5px var(--accent),
      0 30px 70px rgba(0, 0, 0, 0.55);
  }
  .name {
    font-size: 32px;
    font-weight: 600;
  }
  .state {
    height: 30px;
    font-size: 20px;
    color: var(--text-dim);
  }
  .error {
    color: var(--danger);
    min-height: 32px;
  }
  footer {
    position: absolute;
    bottom: var(--safe-y);
    display: flex;
    gap: 24px;
  }
</style>
