import { describe, expect, it } from 'vitest'
import type { LiveChannel } from './api'
import { cellAt, cells, recentChannels } from './guide'

const T = Date.parse('2026-12-22T20:00:00Z')
const min = 60_000
const at = (m: number) => new Date(T + m * min).toISOString()
const channel = (programs: [number, number][], extra: Partial<LiveChannel> = {}): LiveChannel => ({
  id: 'c',
  name: 'C',
  favorite: false,
  programs: programs.map(([s, e], i) => ({ id: `p${i}`, title: `P${i}`, start: at(s), end: at(e) })),
  ...extra,
})

describe('guide cells', () => {
  it('clips programmes to the window and fills the gaps', () => {
    const row = cells(channel([[-30, 30], [60, 90], [80, 100], [150, 240]]), T, T + 180 * min)
    expect(row.map((c) => [(c.start - T) / min, (c.end - T) / min, c.program?.id ?? null])).toEqual([
      [0, 30, 'p0'],
      [30, 60, null],
      [60, 90, 'p1'],
      [90, 100, 'p2'],
      [100, 150, null],
      [150, 180, 'p3'],
    ])
    expect(cellAt(row, T + 45 * min)).toBe(1)
    expect(cellAt(row, T + 500 * min)).toBe(5)
  })

  it('gives a channel with no guide one empty cell', () => {
    expect(cells(channel([]), T, T + 60 * min)).toEqual([{ start: T, end: T + 60 * min, program: null }])
  })

  it('puts recently watched channels before favourites', () => {
    const chs = [
      channel([], { id: 'fav', favorite: true }),
      channel([], { id: 'old', lastPlayed: at(-600) }),
      channel([], { id: 'none' }),
      channel([], { id: 'new', lastPlayed: at(-5), favorite: true }),
    ]
    expect(recentChannels(chs).map((c) => c.id)).toEqual(['new', 'old', 'fav'])
  })
})
