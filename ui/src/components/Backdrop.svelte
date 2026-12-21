<script lang="ts">
  import { img } from '../lib/api'

  /** Full-bleed artwork that cross-fades when `url` changes. */
  let { url, dim = 0.55, delay = 220 }: { url?: string; dim?: number; delay?: number } = $props()

  type Layer = { id: number; src: string; loaded: boolean }
  let layers = $state<Layer[]>([])
  let nextId = 0

  $effect(() => {
    const src = img(url, 1920)
    // Wait briefly so fast scrolling doesn't flash every backdrop on the way.
    const t = setTimeout(() => {
      if (!src || layers.at(-1)?.src === src) return
      layers = [...layers.slice(-1), { id: nextId++, src, loaded: false }]
    }, delay)
    return () => clearTimeout(t)
  })

  function loaded(layer: Layer) {
    layer.loaded = true
    // Drop older layers once the new one has faded in.
    setTimeout(() => (layers = layers.filter((l) => l.id >= layer.id)), 700)
  }
</script>

<div class="backdrop" style:--dim={dim}>
  {#each layers as layer (layer.id)}
    <img class={{ loaded: layer.loaded }} src={layer.src} alt="" onload={() => loaded(layer)} />
  {/each}
  <div class="shade"></div>
</div>

<style>
  .backdrop {
    position: absolute;
    inset: 0;
    overflow: hidden;
    background: var(--bg);
  }
  img {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
    opacity: 0;
    transform: scale(1.03);
    transition:
      opacity 600ms var(--ease),
      transform 1200ms var(--ease);
  }
  img.loaded {
    opacity: 1;
    transform: none;
  }
  .shade {
    position: absolute;
    inset: 0;
    background:
      linear-gradient(90deg, rgba(11, 13, 18, 0.92) 0%, rgba(11, 13, 18, calc(var(--dim) * 0.9)) 45%, rgba(11, 13, 18, 0) 75%),
      linear-gradient(0deg, var(--bg) 0%, rgba(11, 13, 18, var(--dim)) 45%, rgba(11, 13, 18, 0.1) 100%);
  }
</style>
