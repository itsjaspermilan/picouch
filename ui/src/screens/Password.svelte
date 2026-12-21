<script lang="ts">
  import { api, type Profile } from '../lib/api'
  import { nav } from '../lib/nav.svelte'
  import { session } from '../lib/session.svelte'
  import Avatar from '../components/Avatar.svelte'
  import Keyboard from '../components/Keyboard.svelte'
  import Spinner from '../components/Spinner.svelte'
  import Home from './Home.svelte'

  let { profile }: { profile: Profile } = $props()

  let password = $state('')
  let busy = $state(false)
  let error = $state('')

  async function signIn() {
    if (busy) return
    busy = true
    error = ''
    try {
      session.profile = await api.passwordLogin(profile.id, password)
      nav.reset(Home)
    } catch (e) {
      error = (e as Error).message
      password = ''
    }
    busy = false
  }
</script>

<section class="form">
  <div class="intro">
    <Avatar {profile} size={160} />
    <h1>Password for {profile.name}</h1>
    <p class="status">
      {#if busy}<Spinner /> Signing in…{:else if error}<span class="error">{error}</span>{:else}No password? Just choose Sign in.{/if}
    </p>
  </div>
  <Keyboard bind:value={password} mode="password" submitLabel="Sign in" onsubmit={signIn} />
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
  .intro {
    display: flex;
    flex-direction: column;
    gap: 28px;
  }
  h1 {
    font-size: 52px;
    font-weight: 700;
  }
  .status {
    min-height: 44px;
    display: flex;
    gap: 14px;
    align-items: center;
    color: var(--text-dim);
  }
  .error {
    color: var(--danger);
  }
</style>
