<script lang="ts">
  import type { Profile } from '../lib/api'
  import { focusable } from '../lib/focus'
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
  }: { tabs: Tab[]; active: string; profile: Profile | null; onprofile: () => void } = $props()
</script>

<nav>
  <div class="tabs" data-focus-group>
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
    transition:
      background 160ms var(--ease),
      color 160ms var(--ease),
      transform 160ms var(--ease);
  }
  .tabs button.active {
    color: var(--text);
  }
  .tabs button:global([data-focused]) {
    background: var(--text);
    color: var(--bg);
    transform: scale(1.05);
  }
  .right {
    display: flex;
    align-items: center;
    gap: 28px;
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
