import type { Item } from './api'

/** 5400 → "1h 30m"; 2700 → "45m". */
export function duration(seconds?: number): string {
  if (!seconds) return ''
  const m = Math.round(seconds / 60)
  if (m < 60) return `${m}m`
  return `${Math.floor(m / 60)}h ${m % 60 ? `${m % 60}m` : ''}`.trim()
}

/** 2160 → "36:00"; 3725 → "1:02:05". */
export function clock(seconds = 0): string {
  const s = Math.floor(seconds % 60)
  const m = Math.floor(seconds / 60) % 60
  const h = Math.floor(seconds / 3600)
  const pad = (n: number) => String(n).padStart(2, '0')
  return h ? `${h}:${pad(m)}:${pad(s)}` : `${m}:${pad(s)}`
}

/** "S1 · E3", "S1 · E3–4", or "" for non-episodes. */
export function episodeCode(it: Pick<Item, 'season' | 'episode' | 'episodeEnd'>): string {
  if (it.episode == null) return ''
  const ep = it.episodeEnd && it.episodeEnd !== it.episode ? `${it.episode}–${it.episodeEnd}` : `${it.episode}`
  return it.season != null ? `S${it.season} · E${ep}` : `E${ep}`
}

export function remaining(it: Item): string {
  if (!it.runtime || !it.position) return ''
  return `${duration(it.runtime - it.position)} left`
}

export function years(it: Item): string {
  if (!it.year) return ''
  if (it.type !== 'Series') return String(it.year)
  if (it.status === 'Ended' && it.endYear && it.endYear !== it.year) return `${it.year}–${it.endYear}`
  if (it.status === 'Continuing') return `${it.year}–`
  return String(it.year)
}

/** The title a card should show: the show's name for seasons, otherwise the item's. */
export function cardTitle(it: Item): string {
  if (it.type === 'Season') return it.seriesName ?? it.name
  if (it.type === 'Episode') return it.seriesName ?? it.name
  return it.name
}

export function isMusic(it: Pick<Item, 'type'>): boolean {
  return it.type === 'MusicAlbum' || it.type === 'MusicArtist' || it.type === 'Audio'
}

export function cardSubtitle(it: Item): string {
  if (it.type === 'MusicAlbum' || it.type === 'Audio') return it.artist ?? ''
  if (it.type === 'Episode') return [episodeCode(it), it.name].filter(Boolean).join('  ')
  if (it.type === 'Season') return it.name
  return ''
}
