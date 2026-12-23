<script lang="ts">
  import type { Profile } from '../lib/api'
  import { focusable } from '../lib/focus'
  import { updates } from '../lib/updates.svelte'
  import Avatar from './Avatar.svelte'
  import Clock from './Clock.svelte'

  export interface Tab {
    id: string
    label: string
  }

  let {
    tabs,
    active = $bindable(),
    profile,
    onprofile,
    onsettings,
  }: {
    tabs: Tab[]
    active: string
    profile: Profile | null
    onprofile: () => void
    onsettings: () => void
  } = $props()

  // A pill slides to the current tab instead of each tab lighting up on its own.
  let tabsEl: HTMLElement
  let pill = $state({ x: 0, w: 0 })
  let placed = $state(false)

  function measure() {
    const b = tabsEl?.querySelector<HTMLElement>('button.active')
    if (!b) return
    pill = { x: b.offsetLeft, w: b.offsetWidth }
    // Appear in place the first time; slide from then on.
    if (!placed) requestAnimationFrame(() => (placed = true))
  }

  $effect(() => {
    void active
    void tabs.length
    measure()
  })
  // Tabs change size as the font arrives or labels change; follow them.
  $effect(() => {
    void tabs.length
    const ro = new ResizeObserver(measure)
    ro.observe(tabsEl)
    for (const b of tabsEl.querySelectorAll('button')) ro.observe(b)
    document.fonts?.addEventListener('loadingdone', measure)
    return () => {
      ro.disconnect()
      document.fonts?.removeEventListener('loadingdone', measure)
    }
  })
</script>

<nav>
  <div class="tabs" data-focus-group bind:this={tabsEl}>
    <span
      class={['pill', { placed }]}
      style:width="{pill.w}px"
      style:translate="{pill.x}px 0"
      style:opacity={pill.w ? 1 : 0}
    ></span>
    {#each tabs as tab (tab.id)}
      <button
        class={{ active: active === tab.id }}
        {@attach focusable({ onFocus: () => (active = tab.id), autofocus: active === tab.id })}
      >
        {tab.label}
      </button>
    {/each}
  </div>
  <div class="right">
    <Clock />
    {#if profile}
      <button
        class="settings"
        aria-label={updates.pending ? 'Settings, updates available' : 'Settings'}
        {@attach focusable({ onSelect: onsettings })}
      >
        {#if updates.pending}<span class="dot"></span>{/if}
        <svg viewBox="0 0 24 24" aria-hidden="true">
          <path
            d="M19.14 12.94c.04-.3.06-.61.06-.94 0-.32-.02-.64-.07-.94l2.03-1.58a.49.49 0 0 0 .12-.61l-1.92-3.32a.49.49 0 0 0-.59-.22l-2.39.96c-.5-.38-1.03-.7-1.62-.94l-.36-2.54a.48.48 0 0 0-.48-.41h-3.84c-.24 0-.43.17-.47.41l-.36 2.54c-.59.24-1.13.57-1.62.94l-2.39-.96a.49.49 0 0 0-.59.22L2.74 8.87c-.12.21-.08.47.12.61l2.03 1.58c-.05.3-.09.63-.09.94s.02.64.07.94l-2.03 1.58a.49.49 0 0 0-.12.61l1.92 3.32c.12.22.37.29.59.22l2.39-.96c.5.38 1.03.7 1.62.94l.36 2.54c.05.24.24.41.48.41h3.84c.24 0 .44-.17.47-.41l.36-2.54c.59-.24 1.13-.56 1.62-.94l2.39.96c.22.08.47 0 .59-.22l1.92-3.32c.12-.22.07-.47-.12-.61zM12 15.6a3.6 3.6 0 1 1 0-7.2 3.6 3.6 0 0 1 0 7.2z"
          />
        </svg>
      </button>
      <button class="me" aria-label="Switch profile" {@attach focusable({ onSelect: onprofile })}>
        <Avatar {profile} size={52} />
      </button>
    {/if}
  </div>
</nav>

<style>
  nav {
    display: flex;
    align-items: center;
    justify-content: space-between;
    padding: var(--safe-y) var(--safe-x) 0;
  }
  .tabs {
    position: relative;
    display: flex;
    gap: 6px;
    padding: 6px;
    border-radius: 999px;
    background: var(--glass);
    backdrop-filter: blur(24px);
  }
  .tabs button {
    font: inherit;
    font-size: 24px;
    font-weight: 600;
    color: var(--text-dim);
    background: none;
    border: 0;
    border-radius: 999px;
    padding: 12px 28px;
    position: relative;
    transition: color 200ms var(--ease);
  }
  .tabs button.active {
    color: var(--text);
  }
  .tabs:has(:global([data-focused])) button.active {
    color: var(--bg);
  }
  .pill {
    position: absolute;
    top: 6px;
    bottom: 6px;
    left: 0;
    border-radius: 999px;
    background: var(--surface-strong);
    /* Placed with translate, not transform: scale applies before transform and would stretch the offset. */
  }
  .pill.placed {
    transition:
      translate 340ms var(--ease),
      width 340ms var(--ease),
      background 200ms var(--ease),
      scale 200ms var(--ease);
  }
  .tabs:has(:global([data-focused])) .pill {
    background: var(--text);
    scale: 1.05;
  }
  .right {
    display: flex;
    align-items: center;
    gap: 28px;
  }
  .settings {
    width: 58px;
    height: 58px;
    display: grid;
    place-items: center;
    border: 0;
    border-radius: 50%;
    background: var(--glass);
    color: var(--text-dim);
    transition:
      transform 160ms var(--ease),
      background 160ms var(--ease),
      color 160ms var(--ease);
  }
  .settings {
    position: relative;
  }
  /* Updates are waiting: a small accent dot, like an app badge, that pings once. */
  .dot {
    position: absolute;
    top: 2px;
    right: 2px;
    width: 16px;
    height: 16px;
    border-radius: 50%;
    background: var(--accent);
    box-shadow: 0 0 0 3px var(--bg);
  }
  .dot::after {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: 50%;
    background: var(--accent);
    animation: ping 1.6s var(--ease) 600ms 2 both;
  }
  @keyframes ping {
    from {
      opacity: 0.8;
    }
    to {
      opacity: 0;
      scale: 2.6;
    }
  }
  .settings svg {
    width: 30px;
    height: 30px;
    fill: currentColor;
  }
  .settings:global([data-focused]) {
    transform: scale(1.15);
    background: var(--text);
    color: var(--bg);
  }
  .me {
    border: 0;
    padding: 3px;
    background: none;
    border-radius: 50%;
    transition:
      transform 160ms var(--ease),
      box-shadow 160ms var(--ease);
  }
  .me:global([data-focused]) {
    transform: scale(1.15);
    box-shadow: 0 0 0 4px var(--accent);
  }
</style>
