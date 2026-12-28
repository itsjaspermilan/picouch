<script lang="ts">
  import type { Lyrics } from '../lib/api'
  import { currentLine } from '../lib/lyrics'

  let { lyrics, position, duration }: { lyrics: Lyrics; position: number; duration: number } = $props()

  let height = $state(0)
  let list: HTMLOListElement
  const lines: HTMLLIElement[] = $state([])

  const current = $derived(currentLine(lyrics, position))

  // Synced lyrics keep the sung line a little above the middle; plain ones drift down with the song.
  const offset = $derived.by(() => {
    if (!height || !lines.length) return 0
    if (!lyrics.synced) {
      const spare = Math.max(0, list.scrollHeight - height)
      return duration ? -spare * Math.min(1, position / duration) : 0
    }
    const line = lines[Math.max(0, current)]
    return line ? height * 0.4 - (line.offsetTop + line.offsetHeight / 2) : 0
  })
</script>

<div class={['lyrics', { synced: lyrics.synced }]} bind:clientHeight={height}>
  <ol bind:this={list} style:translate="0 {offset}px">
    {#each lyrics.lines as line, i (i)}
      <li bind:this={lines[i]} class={{ on: i === current, past: i < current }}>{line.text.trim() || '♪'}</li>
    {/each}
  </ol>
</div>

<style>
  .lyrics {
    position: relative;
    flex: 1;
    min-height: 0;
    margin-top: 40px;
    overflow: hidden;
    mask-image: linear-gradient(transparent, #000 14%, #000 78%, transparent);
  }
  ol {
    list-style: none;
    margin: 0;
    padding: 0;
    transition: translate 700ms var(--ease);
  }
  li {
    padding: 10px 0;
    font-size: 30px;
    font-weight: 600;
    line-height: 1.3;
    color: rgba(255, 255, 255, 0.75);
  }
  .synced ol {
    padding-bottom: 50%;
  }
  .synced li {
    padding: 14px 0;
    font-size: 42px;
    font-weight: 800;
    letter-spacing: -0.5px;
    color: rgba(255, 255, 255, 0.32);
    transform-origin: left center;
    transition:
      color 400ms var(--ease),
      scale 400ms var(--ease);
  }
  .synced li.past {
    color: rgba(255, 255, 255, 0.2);
  }
  .synced li.on {
    color: var(--text);
    scale: 1.04;
  }
</style>
