<script lang="ts">
  import { nav } from '../lib/nav.svelte'
  import { session } from '../lib/session.svelte'
  import TopBar, { type Tab } from '../components/TopBar.svelte'
  import Profiles from './Profiles.svelte'

  const tabs: Tab[] = [
    { id: 'home', label: 'Home' },
    { id: 'movies', label: 'Movies' },
    { id: 'shows', label: 'Shows' },
    { id: 'live', label: 'Live TV' },
    { id: 'youtube', label: 'YouTube' },
    { id: 'requests', label: 'Requests' },
    { id: 'search', label: 'Search' },
  ]
  let active = $state('home')

  const hour = new Date().getHours()
  const greeting = hour < 5 ? 'Good night' : hour < 12 ? 'Good morning' : hour < 18 ? 'Good afternoon' : 'Good evening'
  const tabLabel = $derived(tabs.find((t) => t.id === active)?.label)
</script>

<div class="home">
  <TopBar {tabs} bind:active profile={session.profile} onprofile={() => nav.push(Profiles)} />

  <main>
    {#if active === 'home'}
      <h1>{greeting}{session.profile ? `, ${session.profile.name}` : ''}</h1>
      <p>Continue Watching, Next Up and Recently Added arrive in the next milestone.</p>
    {:else}
      <h1>{tabLabel}</h1>
      <p>Coming soon.</p>
    {/if}
  </main>
</div>

<style>
  .home {
    height: 100%;
    display: grid;
    grid-template-rows: auto 1fr;
    background:
      radial-gradient(1200px 600px at 85% -10%, rgba(245, 165, 36, 0.12), transparent 60%),
      var(--bg);
  }
  main {
    padding: 0 var(--safe-x) var(--safe-y);
    display: flex;
    flex-direction: column;
    justify-content: flex-end;
    gap: 16px;
  }
  h1 {
    font-size: 72px;
    font-weight: 800;
    letter-spacing: -1px;
  }
  p {
    font-size: 28px;
    color: var(--text-dim);
  }
</style>
