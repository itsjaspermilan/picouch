import { describe, expect, it } from 'vitest'
import { pickNext, type Rect } from './geometry'

const box = (left: number, top: number, w = 100, h = 100): Rect => ({ left, top, right: left + w, bottom: top + h })
const tiles = (rects: Record<string, Rect>) => Object.entries(rects).map(([item, rect]) => ({ item, rect }))

describe('pickNext', () => {
  const row = tiles({ a: box(0, 500), b: box(120, 500), c: box(240, 500) })

  it('moves to the adjacent tile in a row', () => {
    expect(pickNext(box(120, 500), row, 'right')).toBe('c')
    expect(pickNext(box(120, 500), row, 'left')).toBe('a')
  })

  it('returns null at the edge', () => {
    expect(pickNext(box(240, 500), row, 'right')).toBeNull()
    expect(pickNext(box(0, 500), row, 'up')).toBeNull()
  })

  it('prefers an aligned tile over a closer diagonal one', () => {
    const grid = tiles({ diagonal: box(130, 130), below: box(0, 400) })
    expect(pickNext(box(0, 0), grid, 'down')).toBe('below')
  })

  it('moves from a wide nav bar to the tile underneath it', () => {
    const nav = box(200, 0, 300, 60)
    expect(pickNext(nav, tiles({ a: box(0, 200), b: box(300, 200), c: box(600, 200) }), 'down')).toBe('b')
  })

  it('only falls back to a diagonal tile when allowed', () => {
    const grid = tiles({ tab: box(0, 0) })
    expect(pickNext(box(200, 300), grid, 'left')).toBe('tab')
    expect(pickNext(box(200, 300), grid, 'left', { diagonal: false })).toBeNull()
  })
})
