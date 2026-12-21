import type { Item } from './api'
import { episodeCode } from './format'
import { nav } from './nav.svelte'
import { toast } from './toast.svelte'
import Detail from '../screens/Detail.svelte'

/** Opens the page for an item. Seasons and episodes open their show, scrolled to them. */
export function openItem(item: Item) {
  if (item.type === 'Episode' && item.seriesId) {
    return nav.push(Detail, { id: item.seriesId, episodeId: item.id, seasonId: item.seasonId })
  }
  if (item.type === 'Season' && item.seriesId) {
    return nav.push(Detail, { id: item.seriesId, seasonId: item.id })
  }
  nav.push(Detail, { id: item.id })
}

/** Starts playback. The player arrives in milestone 3. */
export function play(item: Item, opts: { fromStart?: boolean } = {}) {
  const what = item.type === 'Episode' ? `${item.seriesName} ${episodeCode(item)}` : item.name
  toast.show(`${opts.fromStart || !item.position ? 'Play' : 'Resume'} “${what}” — the player is coming soon`)
}
