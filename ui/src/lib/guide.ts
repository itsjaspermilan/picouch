import type { LiveChannel, LiveProgram } from './api'

/** One box in a channel's guide row; gaps in the guide become cells with no programme. */
export interface Cell {
  start: number
  end: number
  program: LiveProgram | null
}

/** The guide is laid out in half hours. */
export const slot = 30 * 60_000

/** A channel's row from `from` to `to` (ms), with every moment covered by exactly one cell. */
export function cells(ch: LiveChannel, from: number, to: number): Cell[] {
  const out: Cell[] = []
  let t = from
  const progs = ch.programs
    .map((p) => ({ start: Date.parse(p.start), end: Date.parse(p.end), program: p }))
    .filter((c) => c.end > from && c.start < to)
    .sort((a, b) => a.start - b.start)
  for (const c of progs) {
    const start = Math.max(c.start, t)
    if (c.end <= start) continue // overlaps the one before
    if (start > t) out.push({ start: t, end: start, program: null })
    out.push({ start, end: Math.min(c.end, to), program: c.program })
    t = Math.min(c.end, to)
    if (t >= to) break
  }
  if (t < to) out.push({ start: t, end: to, program: null })
  return out
}

/** The index of the cell airing at time `t`. */
export function cellAt(row: Cell[], t: number): number {
  const i = row.findIndex((c) => c.end > t)
  return i < 0 ? row.length - 1 : i
}

/** Channels for the "On now" row: the ones you watched lately, then favourites. */
export function recentChannels(chs: LiveChannel[], limit = 12): LiveChannel[] {
  const played = chs
    .filter((c) => c.lastPlayed)
    .sort((a, b) => Date.parse(b.lastPlayed!) - Date.parse(a.lastPlayed!))
  const favs = chs.filter((c) => c.favorite && !c.lastPlayed)
  return [...played, ...favs].slice(0, limit)
}
