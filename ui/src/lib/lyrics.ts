import type { Lyrics } from './api'

/** Lines light up this much early, so they arrive with the voice rather than after it. */
const lead = 0.25

/** The line being sung at `position` seconds, or -1 before the first one. */
export function currentLine(lyrics: Lyrics, position: number): number {
  if (!lyrics.synced) return -1
  const t = position + lead
  let lo = 0
  let hi = lyrics.lines.length - 1
  let found = -1
  while (lo <= hi) {
    const mid = (lo + hi) >> 1
    if ((lyrics.lines[mid].at ?? 0) <= t) {
      found = mid
      lo = mid + 1
    } else {
      hi = mid - 1
    }
  }
  return found
}
