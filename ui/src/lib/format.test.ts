import { describe, expect, it } from 'vitest'
import { airing, clock, duration, episodeCode, timeRange, years } from './format'
import type { Item } from './api'

const base: Item = { id: 'x', type: 'Series', name: 'X', played: false, favorite: false, images: {} }

describe('format', () => {
  it('formats durations and clocks', () => {
    expect(duration(2700)).toBe('45m')
    expect(duration(5400)).toBe('1h 30m')
    expect(duration(7200)).toBe('2h')
    expect(clock(3725)).toBe('1:02:05')
    expect(clock(2160)).toBe('36:00')
  })

  it('formats episode codes including double episodes', () => {
    expect(episodeCode({ season: 1, episode: 3 })).toBe('S1 · E3')
    expect(episodeCode({ season: 2, episode: 3, episodeEnd: 4 })).toBe('S2 · E3–4')
    expect(episodeCode({})).toBe('')
  })

  it('shows year ranges only for series', () => {
    expect(years({ ...base, year: 2005, endYear: 2013, status: 'Ended' })).toBe('2005–2013')
    expect(years({ ...base, year: 2021, endYear: 2026, status: 'Continuing' })).toBe('2021–')
    expect(years({ ...base, type: 'Movie', year: 2020, endYear: 2020 })).toBe('2020')
  })

  it('formats programme times', () => {
    const at = (h: number, m = 0) => new Date(2026, 11, 22, h, m)
    expect(timeRange(at(19, 30), at(20))).toBe('7:30 – 8:00 PM')
    expect(timeRange(at(11, 30), at(12, 30))).toBe('11:30 AM – 12:30 PM')
    expect(timeRange(at(23, 30), at(0, 30))).toBe('11:30 PM – 12:30 AM')
    expect(airing(at(20), at(21), at(20, 37))).toBe('23 min left')
    expect(airing(at(20), at(22), at(20, 55))).toBe('1h 5m left')
    expect(airing(at(21), at(22), at(20, 55))).toBe('Starts 9:00 PM')
  })
})
