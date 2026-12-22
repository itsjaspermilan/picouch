<script lang="ts">
  import { onMount } from 'svelte'
  import { focusEngine } from '../lib/focus'
  import { onKey } from '../lib/input'
  import { nav } from '../lib/nav.svelte'
  import { session } from '../lib/session.svelte'
  import DiscoverFeed from '../components/DiscoverFeed.svelte'
  import HomeFeed from '../components/HomeFeed.svelte'
  import LibraryGrid from '../components/LibraryGrid.svelte'
  import SearchPanel from '../components/SearchPanel.svelte'
  import TopBar, { type Tab } from '../components/TopBar.svelte'
  import YouTubePanel from '../components/YouTubePanel.svelte'
  import Profiles from './Profiles.svelte'

  const tabs: Tab[] = [
    { id: 'home', label: 'Home' },
    { id: 'movies', label: 'Movies' },
    { id: 'shows', label: 'Shows' },
    { id: 'live', label: 'Live TV' },
    { id: 'youtube', label: 'YouTube' },
    { id: 'discover', label: 'Discover' },
    { id: 'search', label: 'Search' },
  ]
  const comingSoon: Record<string, string> = {
    live: 'Channels and the TV guide from Jellyfin Live TV.',
  }

  let active = $state('home')
  let root: HTMLElement
  let bar: HTMLElement
  /** The tab bar tucks away while you browse content, like the hero should have the stage. */
  let browsing = $state(false)

  function focusActiveTab() {
    const el = bar.querySelector<HTMLElement>('.tabs button.active')
    if (el) focusEngine.focus(el)
  }

  onMount(() =>
    // Back from content returns to the tab bar; Back on a tab returns to Home.
    onKey((key) => {
      if (key !== 'back') return false
      if (!focusEngine.within(bar)) {
        focusActiveTab()
        return true
      }
      if (active !== 'home') {
        active = 'home'
        queueMicrotask(focusActiveTab)
        return true
      }
      return false
    }, root),
  )
</script>

<div class="home" bind:this={root} onfocusin={(e) => (browsing = !bar.contains(e.target as Node))}>
  <div class={['bar', { browsing }]} bind:this={bar}>
    <TopBar {tabs} bind:active profile={session.profile} onprofile={() => nav.push(Profiles)} />
  </div>

  <main>
    {#if active === 'home'}
      <HomeFeed />
    {:else if active === 'movies'}
      <LibraryGrid kind="movies" />
    {:else if active === 'shows'}
      <LibraryGrid kind="shows" />
    {:else if active === 'discover'}
      <DiscoverFeed />
    {:else if active === 'search'}
      <SearchPanel />
    {:else if active === 'youtube'}
      <YouTubePanel />
    {:else}
      <div class="soon">
        <h1>{tabs.find((t) => t.id === active)?.label}</h1>
        <p>{comingSoon[active]} Coming soon.</p>
      </div>
    {/if}
  </main>
</div>

<style>
  .home {
    position: absolute;
    inset: 0;
    display: grid;
    grid-template-rows: auto 1fr;
    background:
      radial-gradient(1200px 600px at 85% -10%, rgba(245, 165, 36, 0.12), transparent 60%),
      var(--bg);
  }
  .bar {
    position: relative;
    z-index: 2;
    transition:
      opacity 260ms var(--ease),
      transform 260ms var(--ease);
  }
  .bar.browsing {
    opacity: 0.35;
  }
  main {
    min-height: 0;
  }
  .soon {
    height: 100%;
    box-sizing: border-box;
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
