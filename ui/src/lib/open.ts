import type { Item } from './api'
import { nav } from './nav.svelte'
import Detail from '../screens/Detail.svelte'
import Player from '../screens/Player.svelte'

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

/** Plays an item, resuming where this profile left off unless fromStart. */
export function play(item: Item, opts: { fromStart?: boolean } = {}) {
  nav.push(Player, { item, fromStart: opts.fromStart ?? false })
}
