<script lang="ts">
  import { library, type Item } from '../lib/api'
  import { openItem } from '../lib/open'
  import Card from './Card.svelte'
  import Keyboard from './Keyboard.svelte'
  import Spinner from './Spinner.svelte'

  let query = $state('')
  let results = $state<Item[]>([])
  let searching = $state(false)
  let error = $state('')
  let generation = 0

  $effect(() => {
    const term = query.trim()
    const gen = ++generation
    if (!term) {
      results = []
      searching = false
      return
    }
    searching = true
    const t = setTimeout(async () => {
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
      <p class="hint">Find movies, shows and episodes in your library.</p>
    {:else if searching && !results.length}
      <div class="hint"><Spinner /></div>
    {:else if !results.length}
      <p class="hint">No matches for “{query.trim()}”.</p>
    {:else}
      <div class="grid" data-focus-group>
        {#each results as it (it.id)}
          <Card item={it} width={220} onselect={openItem} subtitle={it.type === 'Episode' ? undefined : String(it.year ?? '')} />
        {/each}
      </div>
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
    padding: 16px 12px 80px;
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
