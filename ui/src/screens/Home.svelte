<script lang="ts">
  import { onMount } from 'svelte'
  import { cubicOut } from 'svelte/easing'
  import type { TransitionConfig } from 'svelte/transition'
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
  import Settings from './Settings.svelte'

  const tabs: Tab[] = [
    { id: 'home', label: 'Home' },
    { id: 'movies', label: 'Movies' },
    { id: 'shows', label: 'Shows' },
    { id: 'music', label: 'Music' },
    { id: 'live', label: 'Live TV' },
    { id: 'youtube', label: 'YouTube' },
    { id: 'discover', label: 'Discover' },
    { id: 'search', label: 'Search' },
  ]
  const comingSoon: Record<string, string> = {
    live: 'Channels and the TV guide from Jellyfin Live TV.',
  }

  let active = $state('home')
  /** Tabs stay alive once opened, so coming back is instant and keeps your place. */
  let opened = $state<Record<string, boolean>>({ home: true })
  const activeIndex = $derived(tabs.findIndex((t) => t.id === active))
  let lastIndex = 0
  let enterFrom = 120
  $effect.pre(() => {
    // A tab opened for the first time slides in from its side, like the ones already open.
    enterFrom = activeIndex >= lastIndex ? 120 : -120
    lastIndex = activeIndex
    opened[active] = true
  })
  function enter(_: HTMLElement): TransitionConfig {
    const x = enterFrom
    return { duration: 380, easing: cubicOut, css: (t, u) => `opacity: ${t}; transform: translateX(${u * x}px)` }
  }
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
    <TopBar {tabs} bind:active profile={session.profile} onprofile={() => nav.push(Profiles)}
      onsettings={() => nav.push(Settings)}
    />
  </div>

  {#each tabs as tab, i (tab.id)}
    {#if opened[tab.id]}
      <section
        in:enter
        class={['panel', { before: i < activeIndex, after: i > activeIndex }]}
        inert={tab.id !== active}
        aria-hidden={tab.id !== active}
      >
        <div class="content">
          {#if tab.id === 'home'}
            <HomeFeed />
          {:else if tab.id === 'movies'}
            <LibraryGrid kind="movies" />
          {:else if tab.id === 'shows'}
            <LibraryGrid kind="shows" />
          {:else if tab.id === 'music'}
            <LibraryGrid kind="music" />
          {:else if tab.id === 'discover'}
            <DiscoverFeed />
          {:else if tab.id === 'search'}
            <SearchPanel />
          {:else if tab.id === 'youtube'}
            <YouTubePanel />
          {:else}
            <div class="soon">
              <h1>{tab.label}</h1>
              <p>{comingSoon[tab.id]} Coming soon.</p>
            </div>
          {/if}
        </div>
      </section>
    {/if}
  {/each}
</div>

<style>
  .home {
    position: absolute;
    inset: 0;
    display: grid;
    grid-template-rows: auto 1fr;
    background:
      radial-gradient(1200px 600px at 85% -10%, color-mix(in srgb, var(--accent) 12%, transparent), transparent 60%),
      var(--bg);
  }
  .bar {
    grid-area: 1 / 1;
    position: relative;
    z-index: 2;
    transition:
      opacity 260ms var(--ease),
      transform 260ms var(--ease);
  }
  .bar.browsing {
    opacity: 0.35;
  }
  /* Each tab fills the whole screen (its backdrop runs under the bar) and slides
     in from the side it sits on in the tab bar. */
  .panel {
    grid-area: 1 / 1 / 3 / 2;
    display: grid;
    grid-template-rows: subgrid;
    position: relative;
    min-height: 0;
    transition:
      transform 380ms var(--ease),
      opacity 380ms var(--ease),
      visibility 0s;
  }
  .panel.before,
  .panel.after {
    opacity: 0;
    visibility: hidden;
    transition:
      transform 380ms var(--ease),
      opacity 280ms var(--ease),
      visibility 0s 380ms;
  }
  .panel.before {
    transform: translateX(-120px);
  }
  .panel.after {
    transform: translateX(120px);
  }
  .content {
    grid-row: 2;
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
