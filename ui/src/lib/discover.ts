import type { DItem, Tile } from './api'
import { nav } from './nav.svelte'
import Collection from '../screens/Collection.svelte'
import Detail from '../screens/Detail.svelte'
import SeerrPerson from '../screens/SeerrPerson.svelte'
import Surprise from '../screens/Surprise.svelte'
import Title from '../screens/Title.svelte'

/** Titles already in the library open their library page; everything else the Seerr title page. */
export function openDItem(item: DItem) {
  if (item.type === 'person') return nav.push(SeerrPerson, { id: item.id, name: item.title })
  if (item.status === 'available' && item.libraryId) return nav.push(Detail, { id: item.libraryId })
  nav.push(Title, { type: item.type, id: item.id, preview: item })
}

/** A tile opens a wall of everything in its source. */
export function openTile(tile: Tile) {
  if (tile.src === 'surprise') return nav.push(Surprise, {})
  nav.push(Collection, { src: tile.src, title: tile.title, caption: tile.caption, image: tile.image, logo: tile.logo })
}

/** Short badge text for a title's status, or '' when there's nothing to say. */
export function statusLabel(item: Pick<DItem, 'status' | 'request'>): string {
  if (item.request === 'declined') return 'Declined'
  if (item.request === 'failed') return 'Failed'
  switch (item.status) {
    case 'available':
      return 'In library'
    case 'partial':
      return 'Partly in library'
    case 'processing':
      return 'Downloading'
    case 'requested':
      return item.request === 'approved' ? 'Approved' : 'Requested'
  }
  return ''
}

/** "Fri 12 Dec" for upcoming dates, the year otherwise. */
export function releaseLabel(item: DItem, now = new Date()): string {
  if (!item.date) return ''
  const d = new Date(item.date + 'T12:00:00')
  if (isNaN(d.getTime())) return ''
  if (d <= now) return String(d.getFullYear())
  const sameYear = d.getFullYear() === now.getFullYear()
  return d.toLocaleDateString('en-GB', {
    weekday: sameYear ? 'short' : undefined,
    day: 'numeric',
    month: 'short',
    year: sameYear ? undefined : 'numeric',
  })
}
