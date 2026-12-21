<script lang="ts">
  import { discover, library, type DItem, type Item } from '../lib/api'
  import { openDItem } from '../lib/discover'
  import { openItem } from '../lib/open'
  import Card from './Card.svelte'
  import DiscoverCard from './DiscoverCard.svelte'
  import Keyboard from './Keyboard.svelte'
  import Spinner from './Spinner.svelte'

  let query = $state('')
  let results = $state<Item[]>([])
  /** Seerr matches that aren't in the library, to request. */
  let elsewhere = $state<DItem[]>([])
  let searching = $state(false)
  let error = $state('')
  let generation = 0

  $effect(() => {
    const term = query.trim()
    const gen = ++generation
    if (!term) {
      results = []
      elsewhere = []
      searching = false
      return
    }
    searching = true
    const t = setTimeout(async () => {
      discover
        .search(term)
        .then((page) => {
          if (gen === generation) elsewhere = page.items.filter((i) => i.status !== 'available')
        })
        // Without Seerr, search is just the library.
        .catch(() => gen === generation && (elsewhere = []))
      try {
        const page = await library.search(term)
        if (gen === generation) {
          results = page.items
          error = ''
        }
      } catch (e) {
        if (gen === generation) error = (e as Error).message
      } finally {
        if (gen === generation) searching = false
      }
    }, 300)
    return () => clearTimeout(t)
  })
</script>

<div class="search">
  <div class="keys">
    <Keyboard bind:value={query} compact />
  </div>
  <div class="results">
    {#if error}
      <p class="hint error">{error}</p>
    {:else if !query.trim()}
      <p class="hint">Find movies, shows and episodes in your library — or anything else to request.</p>
    {:else if searching && !results.length && !elsewhere.length}
      <div class="hint"><Spinner /></div>
    {:else if !results.length && !elsewhere.length}
      <p class="hint">No matches for “{query.trim()}”.</p>
    {:else}
      {#if results.length}
        <h3>In your library</h3>
        <div class="grid" data-focus-group>
          {#each results as it (it.id)}
            <Card item={it} width={220} onselect={openItem} subtitle={it.type === 'Episode' ? undefined : String(it.year ?? '')} />
          {/each}
        </div>
      {/if}
      {#if elsewhere.length}
        <h3>Not in your library <span>· request it</span></h3>
        <div class="grid" data-focus-group>
          {#each elsewhere as it (it.key)}
            <DiscoverCard item={it} width={220} onselect={openDItem} />
          {/each}
        </div>
      {/if}
    {/if}
  </div>
</div>

<style>
  .search {
    height: 100%;
    display: grid;
    grid-template-columns: 640px 1fr;
    gap: 64px;
    padding: 48px var(--safe-x) 0;
    box-sizing: border-box;
    min-height: 0;
  }
  .results {
    overflow-y: auto;
    scrollbar-width: none;
    min-height: 0;
    scroll-padding-block: 20px 60px;
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(4, 220px);
    justify-content: space-between;
    gap: 8px 0;
    padding: 16px 12px 48px;
  }
  h3 {
    font-size: 24px;
    font-weight: 700;
    padding: 16px 12px 0;
  }
  h3 span {
    color: var(--accent);
    font-weight: 600;
  }
  .hint {
    padding-top: 120px;
    font-size: 26px;
    color: var(--text-dim);
  }
  .error {
    color: var(--danger);
  }
</style>
