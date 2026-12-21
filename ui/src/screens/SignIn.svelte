<script lang="ts">
  import { onMount } from 'svelte'
  import { api, ApiError, type Profile } from '../lib/api'
  import { nav } from '../lib/nav.svelte'
  import { session } from '../lib/session.svelte'
  import Avatar from '../components/Avatar.svelte'
  import Button from '../components/Button.svelte'
  import Spinner from '../components/Spinner.svelte'
  import Home from './Home.svelte'
  import Password from './Password.svelte'

  let { profile }: { profile: Profile } = $props()

  let code = $state('')
  let error = $state('')
  let quickConnectId = ''
  let timer: ReturnType<typeof setTimeout> | undefined
  let alive = true

  async function newCode() {
    clearTimeout(timer)
    error = ''
    code = ''
    try {
      const qc = await api.startQuickConnect()
      quickConnectId = qc.id
      code = qc.code
      poll()
    } catch (e) {
      error = (e as Error).message
    }
  }

  function poll() {
    timer = setTimeout(async () => {
      if (!alive) return
      try {
        const signedIn = await api.pollQuickConnect(quickConnectId)
        if (signedIn) {
          session.profile = signedIn
          nav.reset(Home)
          return
        }
      } catch (e) {
        if (e instanceof ApiError && e.status === 410) return newCode()
      }
      poll()
    }, 2000)
  }

  onMount(() => {
    newCode()
    return () => {
      alive = false
      clearTimeout(timer)
    }
  })
</script>

<section class="signin">
  <aside>
    <Avatar {profile} size={260} />
    <h1>{profile.name}</h1>
  </aside>

  <div class="main">
    <h2>Sign in with Quick Connect</h2>
    <ol>
      <li>On your phone or computer, open Jellyfin signed in as <b>{profile.name}</b></li>
      <li>Go to <b>Settings → Quick Connect</b></li>
      <li>Enter this code</li>
    </ol>

    <div class="code">
      {#if code}
        {#each code.split('') as digit, i (i)}<span>{digit}</span>{/each}
      {:else if error}
        <p class="error">{error}</p>
      {:else}
        <Spinner />
      {/if}
    </div>

    {#if code}<p class="waiting"><Spinner /> Waiting for approval…</p>{/if}

    <div class="actions">
      <Button
        label="Use a password instead"
        autofocus
        onselect={() => nav.push(Password, { profile })}
      />
      <Button variant="quiet" label="New code" onselect={newCode} />
    </div>
  </div>
</section>

<style>
  .signin {
    height: 100%;
    display: grid;
    grid-template-columns: 520px 1fr;
    align-items: center;
    padding: var(--safe-y) var(--safe-x);
    box-sizing: border-box;
  }
  aside {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 28px;
  }
  h1 {
    font-size: 48px;
  }
  h2 {
    font-size: 52px;
    font-weight: 700;
    margin-bottom: 28px;
  }
  ol {
    margin: 0 0 44px;
    padding-left: 34px;
    font-size: 28px;
    line-height: 1.7;
    color: var(--text-dim);
  }
  b {
    color: var(--text);
    font-weight: 600;
  }
  .code {
    display: flex;
    gap: 16px;
    min-height: 136px;
    align-items: center;
  }
  .code span {
    width: 100px;
    height: 136px;
    display: grid;
    place-items: center;
    font-family: var(--mono);
    font-size: 80px;
    font-weight: 700;
    border-radius: var(--radius);
    background: var(--surface);
  }
  .waiting {
    margin-top: 28px;
    display: flex;
    gap: 14px;
    align-items: center;
    color: var(--text-dim);
  }
  .actions {
    margin-top: 56px;
    display: flex;
    gap: 24px;
  }
  .error {
    color: var(--danger);
  }
</style>
