<script lang="ts">
  import { tmdb, type Tile } from '../lib/api'
  import { focusable } from '../lib/focus'

  let {
    tile,
    variant = 'tile',
    onselect,
    onfocus,
  }: {
    tile: Tile
    variant?: 'tile' | 'brand'
    onselect: (tile: Tile) => void
    onfocus?: (tile: Tile) => void
  } = $props()

  let failed = $state(false)
  const surprise = $derived(tile.src === 'surprise')
</script>

<button
  class={['tile', variant, { surprise }]}
  style:--hue={tile.hue}
  {@attach focusable({ onSelect: () => onselect(tile), onFocus: () => onfocus?.(tile) })}
>
  {#if variant === 'brand'}
    {#if tile.logo && !failed}
      <img class="logo" src={tmdb(tile.logo, 300, 'logo')} alt={tile.title} onerror={() => (failed = true)} />
    {:else}
      <span class="name">{tile.title}</span>
    {/if}
    {#if tile.caption}<span class="kind">{tile.caption}</span>{/if}
  {:else}
    {#if tile.image}
      <img class="bg" src={tmdb(tile.image, 420, 'backdrop')} alt="" loading="lazy" decoding="async" />
    {/if}
    <div class="tint"></div>
    {#if surprise}<span class="dice" aria-hidden="true">⚄</span>{/if}
    <div class="text">
      <span class="name">{tile.title}</span>
      {#if tile.caption}<span class="caption">{tile.caption}</span>{/if}
    </div>
  {/if}
</button>

<style>
  .tile {
    position: relative;
    flex: none;
    width: 400px;
    aspect-ratio: 16 / 9;
    padding: 0;
    border: 0;
    border-radius: var(--radius);
    overflow: hidden;
    color: var(--text);
    font: inherit;
    text-align: left;
    background: hsl(var(--hue) 45% 22%);
    box-shadow: 0 6px 18px rgba(0, 0, 0, 0.25);
    scroll-snap-align: start;
    transition:
      transform 220ms var(--ease),
      box-shadow 220ms var(--ease);
  }
  .tile:global([data-focused]) {
    transform: scale(1.07) translateY(-6px);
    box-shadow:
      0 0 0 4px var(--accent),
      0 24px 48px rgba(0, 0, 0, 0.55);
  }
  .bg {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
    transform: scale(1.04);
    transition: transform 1600ms var(--ease);
  }
  .tile:global([data-focused]) .bg {
    transform: scale(1.14);
  }
  .tint {
    position: absolute;
    inset: 0;
    background:
      linear-gradient(20deg, hsl(var(--hue) 70% 18% / 0.95) 10%, hsl(var(--hue) 70% 30% / 0.55) 55%, transparent),
      linear-gradient(0deg, rgba(0, 0, 0, 0.35), transparent 50%);
    mix-blend-mode: normal;
  }
  .text {
    position: absolute;
    left: 24px;
    right: 24px;
    bottom: 20px;
    display: flex;
    flex-direction: column;
    gap: 6px;
  }
  .name {
    font-size: 32px;
    font-weight: 800;
    letter-spacing: -0.5px;
    line-height: 1.05;
    text-shadow: 0 2px 12px rgba(0, 0, 0, 0.5);
  }
  .caption {
    font-family: var(--mono);
    font-size: 15px;
    font-weight: 600;
    letter-spacing: 1.5px;
    color: hsl(var(--hue) 90% 82%);
  }
  .surprise {
    background: linear-gradient(135deg, var(--accent), color-mix(in oklab, var(--accent) 45%, #9b2f6b));
  }
  .surprise .tint {
    display: none;
  }
  .surprise .caption {
    color: rgba(255, 255, 255, 0.85);
  }
  .dice {
    position: absolute;
    top: 6px;
    right: 22px;
    font-size: 110px;
    line-height: 1;
    opacity: 0.9;
    transition: transform 500ms var(--ease);
  }
  .surprise:global([data-focused]) .dice {
    transform: rotate(200deg) scale(1.1);
  }

  .brand {
    width: 300px;
    display: grid;
    place-items: center;
    background:
      radial-gradient(120% 120% at 0% 0%, hsl(var(--hue) 60% 32% / 0.9), transparent 70%),
      var(--bg-raised);
  }
  .logo {
    max-width: 64%;
    max-height: 44%;
    object-fit: contain;
    /* TMDB logos come in every colour; white keeps the row calm. */
    filter: brightness(0) invert(1);
    opacity: 0.92;
  }
  .brand .name {
    font-size: 28px;
    text-align: center;
    padding: 0 16px;
  }
  .kind {
    position: absolute;
    bottom: 12px;
    right: 16px;
    font-family: var(--mono);
    font-size: 13px;
    letter-spacing: 1.5px;
    color: rgba(255, 255, 255, 0.5);
  }
</style>
