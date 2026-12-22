<script lang="ts">
  import { fly } from 'svelte/transition'
  import { img } from '../lib/api'
  import { music } from '../lib/music.svelte'
  import Eq from './Eq.svelte'

  /** What's playing, tucked in a corner while you browse. Menu opens Now Playing. */
  let { hidden = false }: { hidden?: boolean } = $props()

  const s = $derived(music.state)
  const progress = $derived(s.duration ? Math.min(1, music.position / s.duration) : 0)
</script>

{#if music.active && !hidden}
  <div class="mini" transition:fly={{ y: 40, duration: 320 }}>
    {#key s.image}
      <img src={img(s.image, 72)} alt="" />
    {/key}
    <div class="text">
      <span class="title">{s.title ?? 'Loading…'}</span>
      <span class="artist">{s.artist ?? ''}</span>
    </div>
    <span class="eq"><Eq playing={music.playing} size={20} /></span>
    <span class="hint">☰</span>
    <span class="progress" style:width="{progress * 100}%"></span>
  </div>
{/if}

<style>
  .mini {
    position: fixed;
    right: var(--safe-x);
    bottom: var(--safe-y);
    z-index: 20;
    display: flex;
    align-items: center;
    gap: 16px;
    max-width: 520px;
    padding: 10px 22px 10px 10px;
    border-radius: 18px;
    background: var(--glass);
    backdrop-filter: blur(24px);
    box-shadow: 0 16px 40px rgba(0, 0, 0, 0.45);
    overflow: hidden;
  }
  img {
    width: 64px;
    height: 64px;
    flex: none;
    border-radius: 10px;
    object-fit: cover;
    background: var(--surface);
  }
  .text {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .title,
  .artist {
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .title {
    font-size: 22px;
    font-weight: 600;
  }
  .artist {
    font-size: 18px;
    color: var(--text-dim);
  }
  .eq {
    color: var(--accent);
    display: flex;
  }
  .hint {
    font-size: 18px;
    color: var(--text-dim);
    padding: 2px 8px;
    border: 1px solid var(--surface-strong);
    border-radius: 6px;
  }
  .progress {
    position: absolute;
    left: 0;
    bottom: 0;
    height: 3px;
    background: var(--accent);
    transition: width 250ms linear;
  }
</style>
