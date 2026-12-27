<script lang="ts">
  import { onDestroy, onMount } from 'svelte'
  import { api, type Settings } from '../lib/api'
  import { focusable } from '../lib/focus'
  import { nav } from '../lib/nav.svelte'
  import { session } from '../lib/session.svelte'
  import { ACCENTS, DEFAULT_ACCENT, restoreAccent, showAccent } from '../lib/theme'
  import { toast } from '../lib/toast.svelte'
  import { updates } from '../lib/updates.svelte'
  import Avatar from '../components/Avatar.svelte'
  import Wifi from './Wifi.svelte'

  // svelte-ignore state_referenced_locally
  let saved = $state(session.profile?.accent ?? DEFAULT_ACCENT)
  let focused = $state<string | null>(null)
  const focusedName = $derived(ACCENTS.find((a) => a.color === (focused ?? saved))?.name ?? '')

  let device = $state<Settings | null>(null)
  let youtubeSignedIn = $state(false)
  let confirmSignOut = $state(false)
  let confirmTimer: ReturnType<typeof setTimeout> | undefined
  onMount(() => {
    updates.refresh()
    api.settings().then((s) => (device = s)).catch(() => {})
    api
      .youtube()
      .then((s) => (youtubeSignedIn = !!session.profile && !!s.signedIn?.includes(session.profile.id)))
      .catch(() => {})
    return () => clearTimeout(confirmTimer)
  })

  // Signing out deletes this profile's YouTube data, so it takes a second press.
  async function signOutYouTube() {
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
      youtubeSignedIn = false
      toast.show(`Signed ${session.profile?.name ?? 'you'} out of YouTube`)
    } catch (e) {
      toast.show((e as Error).message)
    }
  }

  const u = $derived(updates.state)
  const updateSummary = $derived.by(() => {
    if (u.count === 0) return 'Updates are installed and take effect after a restart.'
    const n = u.count === 1 ? '1 update is ready' : `${u.count} updates are ready`
    if (u.security === 0) return `${n}.`
    if (u.security === u.count) return `${n}, all security fixes.`
    return `${n}, including ${u.security === 1 ? 'a security fix' : `${u.security} security fixes`}.`
  })
  const checked = $derived.by(() => {
    if (!u.checkedAt) return ''
    const mins = Math.round((Date.now() - Date.parse(u.checkedAt)) / 60000)
    if (mins < 2) return 'Checked just now'
    if (mins < 60) return `Checked ${mins} minutes ago`
    const hours = Math.round(mins / 60)
    return `Checked ${hours === 1 ? 'an hour' : `${hours} hours`} ago`
  })

  async function installUpdates() {
    try {
      await updates.install()
    } catch (e) {
      toast.show((e as Error).message)
    }
  }

  const LANGUAGES: [code: string, name: string][] = [
    ['eng', 'English'],
    ['tam', 'Tamil'],
    ['hin', 'Hindi'],
    ['tel', 'Telugu'],
    ['mal', 'Malayalam'],
    ['kan', 'Kannada'],
    ['spa', 'Spanish'],
    ['fre', 'French'],
    ['ger', 'German'],
    ['ita', 'Italian'],
    ['por', 'Portuguese'],
    ['jpn', 'Japanese'],
    ['kor', 'Korean'],
    ['chi', 'Chinese'],
  ]
  const languageName = (code: string) => LANGUAGES.find(([c]) => c === code)?.[1] ?? code.toUpperCase()

  // OK steps through the languages; the list is short enough for a TV remote.
  async function nextLanguage(key: 'audioLanguage' | 'subtitleLanguage') {
    if (!device) return
    const i = LANGUAGES.findIndex(([c]) => c === device![key])
    try {
      device = await api.setSettings({ [key]: LANGUAGES[(i + 1) % LANGUAGES.length][0] })
    } catch (e) {
      toast.show((e as Error).message)
    }
  }

  async function toggle(key: 'levelVolume' | 'nightMode' | 'originalAudio' | 'subtitles') {
    if (!device) return
    try {
      device = await api.setSettings({ [key]: !device[key] })
    } catch (e) {
      toast.show((e as Error).message)
    }
  }

  // Focus previews a colour; leaving without choosing puts the saved one back.
  onDestroy(restoreAccent)

  function preview(color: string) {
    focused = color
    showAccent(color)
  }

  async function choose(color: string) {
    const profile = session.profile
    if (!profile) return
    const accent = color === DEFAULT_ACCENT ? '' : color
    try {
      await api.setAccent(profile.id, accent)
      saved = color
      session.profile = { ...profile, accent: accent || undefined }
      nav.back()
    } catch (e) {
      toast.show((e as Error).message)
    }
  }
</script>

{#snippet updatesGroup()}
  <div class="group">
    <h2>Updates</h2>
    {#if updates.pending}
      <p class="hint">{updateSummary}</p>
      <button class="toggle update" {@attach focusable({ onSelect: installUpdates, autofocus: true })}>
        <span class="label">
          <strong>{u.count > 0 ? 'Update and restart' : 'Restart now'}</strong>
          <span>{u.count > 0 ? 'Takes a few minutes. PiCouch restarts by itself when it’s done.' : 'Takes about a minute.'}</span>
        </span>
        <svg class="arrow" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4 10.6 5.4l5.6 5.6H4v2h12.2l-5.6 5.6L12 20l8-8z" /></svg>
      </button>
    {:else}
      <p class="hint">PiCouch installs security fixes by itself and restarts at night when needed.</p>
      <div class="uptodate">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M9.5 16.2 5.3 12l-1.4 1.4 5.6 5.6 11-11-1.4-1.4z" /></svg>
        <span class="label">
          <strong>{u.progress?.phase === 'failed' ? 'The last update didn’t finish' : 'Up to date'}</strong>
          {#if checked}<span>{checked}</span>{/if}
        </span>
      </div>
    {/if}
  </div>
{/snippet}

<section class="settings">
  <header>
    <h1>Settings</h1>
    {#if session.profile}
      <p class="who"><Avatar profile={session.profile} size={44} /> {session.profile.name}</p>
    {/if}
  </header>

  {#if updates.pending}
    {@render updatesGroup()}
  {/if}

  <div class="group">
    <h2>Colour</h2>
    <p class="hint">Your own accent, used across PiCouch and on “Who's watching?”.</p>
    <div class="swatches" data-focus-group>
      {#each ACCENTS as a (a.color)}
        <button
          class="swatch"
          style:--swatch={a.color}
          aria-label={a.name}
          aria-pressed={a.color === saved}
          {@attach focusable({
            onSelect: () => choose(a.color),
            onFocus: () => preview(a.color),
            autofocus: a.color === saved && !updates.pending,
          })}
        >
          {#if a.color === saved}
            <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M9.5 16.2 5.3 12l-1.4 1.4 5.6 5.6 11-11-1.4-1.4z" /></svg>
          {/if}
        </button>
      {/each}
    </div>
    <p class="name">{focusedName}</p>
  </div>

  {#if device && session.profile}
    <div class="group">
      <h2>Audio and subtitles</h2>
      <p class="hint">Just for {session.profile.name}. Changes made while watching carry on to the next episodes.</p>
      <button
        class="toggle"
        role="switch"
        aria-checked={device.originalAudio}
        {@attach focusable({ onSelect: () => toggle('originalAudio') })}
      >
        <span class="label">
          <strong>Original audio first</strong>
          <span>Play each video in the language it was made in when it has that track.</span>
        </span>
        <span class={['switch', { on: device.originalAudio }]}></span>
      </button>
      <button class="toggle" {@attach focusable({ onSelect: () => nextLanguage('audioLanguage') })}>
        <span class="label">
          <strong>Audio language</strong>
          <span>
            {device.originalAudio ? 'Used when the original language isn\'t there.' : 'Used when a video has it.'}
          </span>
        </span>
        <span class="value">{languageName(device.audioLanguage)}</span>
      </button>
      <button class="toggle" role="switch" aria-checked={device.subtitles} {@attach focusable({ onSelect: () => toggle('subtitles') })}>
        <span class="label">
          <strong>Show subtitles</strong>
          <span>When off, only subtitles for foreign-language parts show.</span>
        </span>
        <span class={['switch', { on: device.subtitles }]}></span>
      </button>
      <button class="toggle" {@attach focusable({ onSelect: () => nextLanguage('subtitleLanguage') })}>
        <span class="label">
          <strong>Subtitle language</strong>
          <span>Used when subtitles are on.</span>
        </span>
        <span class="value">{languageName(device.subtitleLanguage)}</span>
      </button>
    </div>
  {/if}

  <div class="group">
    <h2>Network</h2>
    <button class="toggle" {@attach focusable({ onSelect: () => nav.push(Wifi) })}>
      <span class="label">
        <strong>Wi-Fi</strong>
        <span>Check the connection or join a different network.</span>
      </span>
      <svg class="arrow" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4 10.6 5.4l5.6 5.6H4v2h12.2l-5.6 5.6L12 20l8-8z" /></svg>
    </button>
  </div>

  {#if device}
    <div class="group">
      <h2>Sound</h2>
      <p class="hint">For everyone on this TV.</p>
      <button class="toggle" role="switch" aria-checked={device.levelVolume} {@attach focusable({ onSelect: () => toggle('levelVolume') })}>
        <span class="label">
          <strong>Even out volume</strong>
          <span>Plays every show, film and song at the same level.</span>
        </span>
        <span class={['switch', { on: device.levelVolume }]}></span>
      </button>
      <button class="toggle" role="switch" aria-checked={device.nightMode} {@attach focusable({ onSelect: () => toggle('nightMode') })}>
        <span class="label">
          <strong>Night mode</strong>
          <span>Softens loud scenes and lifts quiet dialogue, for late-night watching.</span>
        </span>
        <span class={['switch', { on: device.nightMode }]}></span>
      </button>
    </div>
  {/if}

  {#if youtubeSignedIn}
    <div class="group">
      <h2>YouTube</h2>
      <p class="hint">Signed in with {session.profile?.name}’s Google account.</p>
      <button class={['toggle', { danger: confirmSignOut }]} {@attach focusable({ onSelect: signOutYouTube })}>
        <span class="label">
          <strong>{confirmSignOut ? 'Press again to sign out' : 'Sign out of YouTube'}</strong>
          <span>Removes the account, history and settings YouTube keeps on this TV.</span>
        </span>
      </button>
    </div>
  {/if}

  {#if u.supported && !updates.pending}
    {@render updatesGroup()}
  {/if}
</section>

<style>
  .settings {
    height: 100%;
    box-sizing: border-box;
    overflow-y: auto;
    scrollbar-width: none;
    scroll-padding: var(--safe-y) 0;
    padding: calc(var(--safe-y) * 1.5) var(--safe-x);
    display: flex;
    flex-direction: column;
    gap: 56px;
    background: radial-gradient(
      1400px 800px at 50% 110%,
      color-mix(in srgb, var(--accent) 22%, transparent),
      transparent 70%
    );
  }
  header {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  h1 {
    font-size: 64px;
    font-weight: 800;
  }
  .who {
    display: flex;
    align-items: center;
    gap: 16px;
    font-size: 28px;
    font-weight: 600;
    color: var(--text-dim);
  }
  h2 {
    font-size: 36px;
    font-weight: 700;
    margin-bottom: 10px;
  }
  .hint {
    font-size: 24px;
    color: var(--text-dim);
    margin-bottom: 40px;
  }
  .swatches {
    display: flex;
    gap: 36px;
  }
  .swatch {
    width: 104px;
    height: 104px;
    border-radius: 50%;
    border: 0;
    padding: 0;
    display: grid;
    place-items: center;
    background: var(--swatch);
    box-shadow: 0 10px 30px rgba(0, 0, 0, 0.4);
    transition:
      transform 180ms var(--ease),
      box-shadow 180ms var(--ease);
  }
  .swatch svg {
    width: 52px;
    height: 52px;
    fill: color-mix(in oklab, var(--swatch) 12%, #000);
  }
  .swatch:global([data-focused]) {
    transform: scale(1.18);
    box-shadow:
      0 0 0 6px var(--bg),
      0 0 0 11px var(--text),
      0 24px 50px rgba(0, 0, 0, 0.5);
  }
  .toggle {
    font: inherit;
    color: var(--text);
    width: min(100%, 1000px);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 48px;
    text-align: left;
    border: 0;
    border-radius: var(--radius-lg);
    padding: 28px 36px;
    background: var(--surface);
    transition:
      transform 160ms var(--ease),
      background 160ms var(--ease);
  }
  .toggle + .toggle {
    margin-top: 16px;
  }
  .toggle:global([data-focused]) {
    transform: scale(1.03);
    background: var(--surface-strong);
    box-shadow: 0 0 0 4px var(--text);
  }
  .toggle.update {
    background: color-mix(in srgb, var(--accent) 16%, var(--surface));
  }
  .toggle.update:global([data-focused]) {
    background: var(--accent);
    color: var(--accent-text);
    box-shadow: none;
  }
  .toggle.update:global([data-focused]) .label span {
    color: inherit;
    opacity: 0.8;
  }
  .arrow {
    flex: none;
    width: 44px;
    height: 44px;
    fill: currentColor;
    transition: translate 200ms var(--ease);
  }
  .toggle.update:global([data-focused]) .arrow {
    translate: 8px 0;
  }
  .uptodate {
    width: min(100%, 1000px);
    box-sizing: border-box;
    display: flex;
    align-items: center;
    gap: 28px;
    padding: 28px 36px;
    border-radius: var(--radius-lg);
    background: var(--surface);
  }
  .uptodate svg {
    flex: none;
    width: 44px;
    height: 44px;
    fill: var(--accent);
  }
  .toggle.danger strong {
    color: #ff6b6b;
  }
  .label {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .label strong {
    font-size: 30px;
    font-weight: 600;
  }
  .label span {
    font-size: 22px;
    color: var(--text-dim);
  }
  .value {
    flex: none;
    font-size: 28px;
    font-weight: 600;
    color: var(--accent);
  }
  .toggle:global([data-focused]) .value {
    color: var(--text);
  }
  .switch {
    flex: none;
    position: relative;
    width: 84px;
    height: 48px;
    border-radius: 999px;
    background: var(--surface-strong);
    transition: background 200ms var(--ease);
  }
  .switch::after {
    content: '';
    position: absolute;
    top: 5px;
    left: 5px;
    width: 38px;
    height: 38px;
    border-radius: 50%;
    background: var(--text);
    transition: transform 200ms var(--ease);
  }
  .switch.on {
    background: var(--accent);
  }
  .switch.on::after {
    transform: translateX(36px);
    background: var(--accent-text);
  }
  .name {
    margin-top: 36px;
    height: 32px;
    font-family: var(--mono);
    font-size: 22px;
    letter-spacing: 2px;
    text-transform: uppercase;
    color: var(--text-dim);
  }
</style>
