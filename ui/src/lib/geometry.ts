export type Direction = 'up' | 'down' | 'left' | 'right'

export interface Rect {
  left: number
  top: number
  right: number
  bottom: number
}

/**
 * Picks the best candidate to move focus to from `from` in direction `dir`.
 * Candidates lined up with the current element (overlapping on the cross axis)
 * always win; diagonal ones are only used when nothing lines up. Within a tier
 * the nearest wins, with centre alignment as tiebreaker. With `diagonal: false`
 * nothing that doesn't line up is considered, e.g. at the end of a row.
 */
export function pickNext<T>(
  from: Rect,
  candidates: { rect: Rect; item: T }[],
  dir: Direction,
  { diagonal = true }: { diagonal?: boolean } = {},
): T | null {
  const horizontal = dir === 'left' || dir === 'right'
  const sign = dir === 'right' || dir === 'down' ? 1 : -1
  const fromCenter = center(from)

  let best: T | null = null
  let bestScore = Infinity
  for (const { rect, item } of candidates) {
    const c = center(rect)
    const along = horizontal ? (c.x - fromCenter.x) * sign : (c.y - fromCenter.y) * sign
    if (along <= 1) continue

    const gap = horizontal
      ? sign > 0 ? rect.left - from.right : from.left - rect.right
      : sign > 0 ? rect.top - from.bottom : from.top - rect.bottom
    const crossGap = horizontal
      ? Math.max(0, Math.max(rect.top, from.top) - Math.min(rect.bottom, from.bottom))
      : Math.max(0, Math.max(rect.left, from.left) - Math.min(rect.right, from.right))
    const crossOffset = horizontal ? Math.abs(c.y - fromCenter.y) : Math.abs(c.x - fromCenter.x)

    if (crossGap > 0 && !diagonal) continue
    const tier = crossGap > 0 ? 1e6 : 0
    const score = tier + Math.max(0, gap) + crossGap * 2 + crossOffset * 0.1
    if (score < bestScore) {
      bestScore = score
      best = item
    }
  }
  return best
}

function center(r: Rect) {
  return { x: (r.left + r.right) / 2, y: (r.top + r.bottom) / 2 }
}
