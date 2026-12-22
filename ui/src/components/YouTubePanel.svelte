<script lang="ts">
  import { onMount } from 'svelte'
  import { api, type YouTubeState } from '../lib/api'
  import { onEvent } from '../lib/input'
  import { session } from '../lib/session.svelte'
  import { toast } from '../lib/toast.svelte'
  import Button from './Button.svelte'
  import Spinner from './Spinner.svelte'

  let yt = $state<YouTubeState | null>(null)
  let opening = $state(false)
  let confirmSignOut = $state(false)
  let confirmTimer: ReturnType<typeof setTimeout> | undefined

  const mine = $derived(!!yt?.running && yt.profile === session.profile?.id)
  const name = $derived(session.profile?.name ?? 'you')

  onMount(() => {
    api.youtube().then((s) => (yt = s)).catch(() => {})
    const off = onEvent('youtube', (s: YouTubeState) => {
      yt = s
      if (s.visible && !s.loading) opening = false
      if (!s.running) opening = false
    })
    return () => {
      off()
      clearTimeout(confirmTimer)
    }
  })

  async function open() {
    if (opening) return
    opening = true
    try {
      yt = await api.openYouTube()
      if (yt.visible && !yt.loading) opening = false
    } catch (e) {
      opening = false
      toast.show(e instanceof Error ? e.message : 'YouTube didn’t start')
    }
  }

  async function signOut() {
    if (!confirmSignOut) {
      confirmSignOut = true
      clearTimeout(confirmTimer)
      confirmTimer = setTimeout(() => (confirmSignOut = false), 4000)
      return
    }
    clearTimeout(confirmTimer)
    confirmSignOut = false
    try {
      await api.signOutYouTube()
      toast.show(`Signed ${name} out of YouTube`)
    } catch (e) {
      toast.show(e instanceof Error ? e.message : 'Couldn’t sign out of YouTube')
    }
  }
</script>

<section class="youtube">
  <div class="glyph" aria-hidden="true">
    <svg viewBox="0 0 24 24"><path d="M9 7.5v9l7.5-4.5z" /></svg>
  </div>

  <div class="copy">
    <h1>YouTube</h1>
    <p class="lede">
      {name}’s own YouTube — subscriptions, history and Premium, signed in with {name}’s Google account.
    </p>

    <div class="actions">
      <Button
        variant="primary"
        label={opening ? 'Opening…' : mine ? 'Back to YouTube' : 'Open YouTube'}
        onselect={open}
      />
      <Button
        variant="quiet"
        label={confirmSignOut ? 'Press again to sign out' : 'Sign out of YouTube'}
        onselect={signOut}
      />
      {#if opening}<Spinner />{/if}
    </div>

    <p class="hint">
      <span class="mono">HOME</span> on your remote, or <span class="mono">BACK</span> on YouTube’s home screen, brings
      you back here. First time? Pick <em>Sign in</em> and scan the code with your phone.
    </p>
  </div>
</section>

<style>
  .youtube {
    height: 100%;
    box-sizing: border-box;
    padding: 0 var(--safe-x) calc(var(--safe-y) + 24px);
    display: flex;
    align-items: flex-end;
    gap: 64px;
  }
  .glyph {
    flex: none;
    width: 320px;
    aspect-ratio: 1;
    border-radius: 72px;
    display: grid;
    place-items: center;
    background:
      radial-gradient(120% 120% at 20% 10%, rgba(255, 255, 255, 0.22), transparent 55%),
      linear-gradient(145deg, #ff3b30, #b3121b);
    box-shadow:
      0 40px 80px rgba(179, 18, 27, 0.35),
      inset 0 1px 0 rgba(255, 255, 255, 0.25);
  }
  .glyph svg {
    width: 58%;
    fill: #fff;
    filter: drop-shadow(0 6px 12px rgba(0, 0, 0, 0.25));
  }
  .copy {
    display: flex;
    flex-direction: column;
    gap: 20px;
    max-width: 1100px;
  }
  h1 {
    font-size: 88px;
    font-weight: 800;
    letter-spacing: -2px;
    line-height: 1;
  }
  .lede {
    font-size: 30px;
    color: var(--text-dim);
    line-height: 1.35;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 16px;
    margin-top: 12px;
    font-size: 26px;
  }
  .hint {
    margin-top: 20px;
    font-size: 22px;
    color: var(--text-dim);
    line-height: 1.5;
  }
  .mono {
    font-family: var(--mono);
    font-size: 18px;
    letter-spacing: 1px;
    padding: 2px 8px;
    border-radius: 6px;
    background: var(--surface);
    color: var(--text);
  }
</style>
