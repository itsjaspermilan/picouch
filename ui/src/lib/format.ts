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

/** "8:30 PM", in the TV's time zone. */
export function timeOfDay(d: Date, ampm = true): string {
  const h = d.getHours()
  const t = `${h % 12 || 12}:${String(d.getMinutes()).padStart(2, '0')}`
  return ampm ? `${t} ${h < 12 ? 'AM' : 'PM'}` : t
}

/** "7:30 – 8:00 PM"; "11:30 AM – 12:30 PM" when it crosses noon or midnight. */
export function timeRange(start: Date, end: Date): string {
  const same = start.getHours() < 12 === end.getHours() < 12
  return `${timeOfDay(start, !same)} – ${timeOfDay(end)}`
}

/** What's left of a programme: "23 min left", "1h 5m left", or "Starts 9:00 PM". */
export function airing(start: Date, end: Date, now: Date): string {
  if (start > now) return `Starts ${timeOfDay(start)}`
  const m = Math.max(1, Math.round((end.getTime() - now.getTime()) / 60_000))
  return m < 60 ? `${m} min left` : `${Math.floor(m / 60)}h ${m % 60 ? `${m % 60}m ` : ''}left`
}
