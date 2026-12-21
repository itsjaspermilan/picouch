<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { discover, tmdb, type DItem } from '../lib/api'
  import { openDItem } from '../lib/discover'
  import Backdrop from '../components/Backdrop.svelte'
  import Button from '../components/Button.svelte'

  /** "Surprise me": a reel of posters spins and lands on something well-liked you don't have yet. */
  const step = 292 // poster width + gap
  const landAt = 27

  let reel = $state<DItem[]>([])
  let pick = $state<DItem | null>(null)
  let offset = $state(0)
  let spinning = $state(false)
  let revealed = $state(false)
  let error = $state('')
  let pool: DItem[] = []

  async function roll() {
    error = ''
    revealed = false
    try {
      const [p, a, b] = await Promise.all([
        discover.surprise(),
        pool.length ? Promise.resolve(null) : discover.list('trending').catch(() => null),
        pool.length ? Promise.resolve(null) : discover.list('popular:movie').catch(() => null),
      ])
      if (!pool.length) pool = [...(a?.items ?? []), ...(b?.items ?? [])].filter((i) => i.poster)
      const filler = pool.length ? pool : [p]
      const items: DItem[] = []
      for (let i = 0; i < landAt + 4; i++) items.push(filler[Math.floor(Math.random() * filler.length)])
      items[landAt] = p
      // Reset without animating, then spin.
      spinning = false
      offset = 0
      reel = items.map((it, i) => ({ ...it, key: `${it.key}-${i}` }))
      pick = p
      await tick()
      requestAnimationFrame(() =>
        requestAnimationFrame(() => {
          spinning = true
          offset = -(landAt * step) + (1920 / 2 - 260 / 2) - 96
        }),
      )
    } catch (e) {
      error = (e as Error).message
    }
  }

  onMount(roll)

  const meta = $derived(
    pick
      ? [pick.year, pick.type === 'tv' ? 'Series' : 'Movie', ...(pick.genres ?? []).slice(0, 2)].filter(Boolean).join('  ·  ')
      : '',
  )
</script>

<div class="surprise">
  <Backdrop url={revealed ? tmdb(pick?.backdrop, 1280, 'backdrop') : undefined} dim={0.6} delay={0} />

  <div class="stage">
    <p class="kicker">Surprise me</p>
    <div class="window">
      <div
        class={['reel', { spinning }]}
        style:transform="translateX({offset}px)"
        ontransitionend={(e) => e.target === e.currentTarget && (revealed = true)}
      >
        {#each reel as it, i (it.key)}
          <div class={['poster', { chosen: revealed && i === landAt }]}>
            {#if it.poster}<img src={tmdb(it.poster, 260)} alt="" />{/if}
          </div>
        {/each}
      </div>
    </div>

    <div class={['info', { show: revealed }]}>
      {#if error}
        <p class="error">{error}</p>
        <Button label="Try again" autofocus onselect={roll} />
      {:else if pick && revealed}
        <h1>{pick.title}</h1>
        <p class="meta">{meta}{#if pick.score}<span class="score">★ {pick.score.toFixed(1)}</span>{/if}</p>
        {#if pick.overview}<p class="overview">{pick.overview}</p>{/if}
        <div class="actions" data-focus-group>
          <Button variant="primary" label="Take a look" autofocus onselect={() => pick && openDItem(pick)} />
          <Button label="⚄ Roll again" onselect={roll} />
        </div>
      {/if}
    </div>
  </div>
</div>

<style>
  .surprise {
    position: absolute;
    inset: 0;
  }
  .stage {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    padding-top: 64px;
  }
  .kicker {
    text-align: center;
    font-family: var(--mono);
    font-size: 18px;
    letter-spacing: 4px;
    text-transform: uppercase;
    color: var(--accent);
  }
  .window {
    margin-top: 40px;
    height: 430px;
    overflow: hidden;
    mask-image: linear-gradient(90deg, transparent, black 18%, black 82%, transparent);
  }
  .reel {
    display: flex;
    gap: 32px;
    padding: 20px var(--safe-x);
    will-change: transform;
  }
  .reel.spinning {
    transition: transform 2600ms cubic-bezier(0.12, 0.7, 0.12, 1);
  }
  .poster {
    flex: none;
    width: 260px;
    aspect-ratio: 2 / 3;
    border-radius: var(--radius);
    overflow: hidden;
    background: var(--surface);
    transition:
      transform 400ms var(--ease),
      box-shadow 400ms var(--ease),
      opacity 400ms var(--ease);
  }
  .reel.spinning .poster:not(.chosen) {
    opacity: 0.55;
  }
  .poster.chosen {
    transform: scale(1.1);
    box-shadow:
      0 0 0 5px var(--accent),
      0 30px 60px rgba(0, 0, 0, 0.6);
    opacity: 1;
  }
  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .info {
    margin: 36px auto 0;
    width: 1100px;
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    gap: 16px;
    opacity: 0;
    transform: translateY(16px);
    transition:
      opacity 400ms var(--ease),
      transform 400ms var(--ease);
  }
  .info.show {
    opacity: 1;
    transform: none;
  }
  h1 {
    font-size: 56px;
    font-weight: 800;
    letter-spacing: -1px;
  }
  .meta {
    font-size: 22px;
    color: var(--text-dim);
  }
  .score {
    color: var(--accent);
    margin-left: 18px;
  }
  .overview {
    font-size: 22px;
    line-height: 1.5;
    color: #c9ced8;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .actions {
    display: flex;
    gap: 20px;
    margin-top: 8px;
  }
  .error {
    color: var(--danger);
    font-size: 24px;
  }
</style>
