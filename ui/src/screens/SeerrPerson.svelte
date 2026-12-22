<script lang="ts">
  import { cascade } from '../lib/motion'
  import { onMount, untrack } from 'svelte'
  import { discover, keep, tmdb, type DItem, type DPerson } from '../lib/api'
  import { openDItem } from '../lib/discover'
  import Backdrop from '../components/Backdrop.svelte'
  import DiscoverCard from '../components/DiscoverCard.svelte'
  import Spinner from '../components/Spinner.svelte'

  /** A person's best-known work, from TMDB through Seerr. */
  let { id, name }: { id: number; name: string } = $props()

  let person = $state<DPerson | null>(untrack(() => discover.person.peek(id)) ?? null)
  let error = $state('')
  let focused = $state<DItem | null>(null)

  onMount(async () => {
    try {
      const fresh = await discover.person(id)
      person = person ? keep(person, fresh) : fresh
    } catch (e) {
      if (!person) error = (e as Error).message
    }
  })

  const life = $derived.by(() => {
    if (!person?.born) return ''
    const born = new Date(person.born)
    const end = person.died ? new Date(person.died) : new Date()
    const age = Math.floor((end.getTime() - born.getTime()) / (365.25 * 864e5))
    const fmt = (d: Date) => d.toLocaleDateString('en-GB', { day: 'numeric', month: 'long', year: 'numeric' })
    return person.died ? `${fmt(born)} – ${fmt(end)} (${age})` : `Born ${fmt(born)} (${age})`
  })
  const inLibrary = $derived(person?.credits.filter((c) => c.status === 'available').length ?? 0)
</script>

<div class="person">
  <Backdrop url={tmdb(focused?.backdrop ?? person?.credits[0]?.backdrop, 1280, 'backdrop')} dim={0.88} />
  <div class="layout">
    <header>
      {#if person?.image}<img src={tmdb(person.image, 200, 'profile')} alt="" />{/if}
      <div class="who">
        <p class="kicker">{person?.department === 'Directing' ? 'Director' : person?.department === 'Writing' ? 'Writer' : 'Cast'}</p>
        <h1>{person?.name ?? name}</h1>
        {#if life || person?.place}<p class="life">{[life, person?.place].filter(Boolean).join('  ·  ')}</p>{/if}
        {#if person?.biography}<p class="bio">{person.biography}</p>{/if}
      </div>
    </header>

    <div class="scroller">
      {#if error}
        <p class="hint error">{error}</p>
      {:else if !person}
        <div class="hint"><Spinner /></div>
      {:else}
        <h2>
          Known for
          {#if inLibrary}<span class="count">{inLibrary} in your library</span>{/if}
        </h2>
        <div class="grid" data-focus-group {@attach cascade}>
          {#each person.credits as it, i (it.key)}
            <DiscoverCard item={it} width={210} autofocus={i === 0} onselect={openDItem} onfocus={(f) => (focused = f)} />
          {/each}
        </div>
      {/if}
    </div>
  </div>
</div>

<style>
  .person {
    position: absolute;
    inset: 0;
  }
  .layout {
    position: absolute;
    inset: 0;
    display: grid;
    grid-template-rows: auto 1fr;
  }
  header {
    display: flex;
    gap: 40px;
    align-items: flex-end;
    padding: 56px var(--safe-x) 16px;
  }
  header img {
    width: 180px;
    height: 180px;
    border-radius: 50%;
    object-fit: cover;
    box-shadow: 0 12px 32px rgba(0, 0, 0, 0.5);
  }
  .who {
    display: flex;
    flex-direction: column;
    gap: 10px;
    max-width: 1300px;
  }
  .kicker {
    font-family: var(--mono);
    font-size: 16px;
    letter-spacing: 2.5px;
    text-transform: uppercase;
    color: var(--accent);
  }
  h1 {
    font-size: 60px;
    font-weight: 800;
    letter-spacing: -1px;
    line-height: 1;
  }
  .life {
    font-size: 20px;
    color: var(--text-dim);
  }
  .bio {
    font-size: 20px;
    line-height: 1.5;
    color: #c9ced8;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .scroller {
    overflow-y: auto;
    scrollbar-width: none;
    min-height: 0;
    scroll-padding-block: 40px 60px;
  }
  h2 {
    font-size: 28px;
    margin: 24px var(--safe-x) 0;
    display: flex;
    gap: 18px;
    align-items: baseline;
  }
  .count {
    font-size: 18px;
    font-weight: 600;
    color: rgb(86, 200, 132);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(7, 210px);
    justify-content: space-between;
    gap: 8px 0;
    padding: 24px var(--safe-x) 80px;
  }
  .hint {
    padding: 80px var(--safe-x);
    color: var(--text-dim);
  }
  .error {
    color: var(--danger);
  }
</style>
