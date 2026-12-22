<script lang="ts">
  import { cascade } from '../lib/motion'
  import { onMount, untrack } from 'svelte'
  import { img, keep, library, type Item, type Person } from '../lib/api'
  import { openItem } from '../lib/open'
  import Card from '../components/Card.svelte'
  import Spinner from '../components/Spinner.svelte'

  let { person }: { person: Person } = $props()
  let items = $state<Item[] | null>(untrack(() => library.personItems.peek(person.id))?.items ?? null)
  let error = $state('')

  onMount(async () => {
    try {
      const fresh = (await library.personItems(person.id)).items
      items = items ? keep(items, fresh) : fresh
    } catch (e) {
      if (items) return
      error = (e as Error).message
      items = []
    }
  })
</script>

<div class="people">
  <header>
    {#if person.image}<img src={img(person.image, 140)} alt="" />{/if}
    <div>
      <h1>{person.name}</h1>
      <p>In your library</p>
    </div>
  </header>
  {#if items === null}
    <Spinner />
  {:else if error}
    <p class="error">{error}</p>
  {:else}
    <div class="grid" data-focus-group {@attach cascade}>
      {#each items as it (it.id)}
        <Card item={it} width={210} onselect={openItem} />
      {/each}
    </div>
  {/if}
</div>

<style>
  .people {
    position: absolute;
    inset: 0;
    overflow-y: auto;
    scrollbar-width: none;
    padding: var(--safe-y) var(--safe-x);
    box-sizing: border-box;
    scroll-padding-block: 140px 80px;
  }
  header {
    display: flex;
    align-items: center;
    gap: 32px;
    margin-bottom: 40px;
  }
  header img {
    width: 120px;
    height: 120px;
    border-radius: 50%;
    object-fit: cover;
  }
  h1 {
    font-size: 52px;
  }
  header p {
    color: var(--text-dim);
    margin-top: 6px;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(7, 210px);
    justify-content: space-between;
    gap: 24px 0;
    padding-top: 20px;
  }
  .error {
    color: var(--danger);
  }
</style>
