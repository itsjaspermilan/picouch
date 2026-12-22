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

  async function loaded(layer: Layer, el: HTMLImageElement) {
    // Decode first so the fade isn't spent waiting on a big image.
    await el.decode().catch(() => {})
    layer.loaded = true
    // Drop older layers once the new one has faded in.
    setTimeout(() => (layers = layers.filter((l) => l.id >= layer.id)), 700)
  }
</script>

<div class="backdrop" style:--dim={dim}>
  {#each layers as layer (layer.id)}
    <img class={{ loaded: layer.loaded }} src={layer.src} alt="" onload={(e) => loaded(layer, e.currentTarget as HTMLImageElement)} />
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
  }
  /* Keyframes rather than a transition: a cached image can load before the browser
     ever drew it hidden, and then a transition has nothing to fade from. */
  img.loaded {
    opacity: 1;
    animation:
      backdrop-fade 600ms var(--ease),
      backdrop-settle 1200ms var(--ease);
  }
  @keyframes backdrop-fade {
    from {
      opacity: 0;
    }
  }
  @keyframes backdrop-settle {
    from {
      transform: scale(1.03);
    }
  }
  .shade {
    position: absolute;
    inset: 0;
    background:
      linear-gradient(90deg, rgba(11, 13, 18, 0.92) 0%, rgba(11, 13, 18, calc(var(--dim) * 0.9)) 45%, rgba(11, 13, 18, 0) 75%),
      linear-gradient(0deg, var(--bg) 0%, rgba(11, 13, 18, var(--dim)) 45%, rgba(11, 13, 18, 0.1) 100%);
  }
</style>
