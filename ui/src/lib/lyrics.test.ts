import { describe, expect, it } from 'vitest'
import { currentLine } from './lyrics'

const synced = {
  synced: true,
  lines: [
    { text: 'one', at: 10 },
    { text: 'two', at: 14.5 },
    { text: 'three', at: 20 },
  ],
}

describe('currentLine', () => {
  it('follows the song, slightly ahead of the voice', () => {
    expect(currentLine(synced, 0)).toBe(-1)
    expect(currentLine(synced, 9.8)).toBe(0)
    expect(currentLine(synced, 14)).toBe(0)
    expect(currentLine(synced, 14.3)).toBe(1)
    expect(currentLine(synced, 300)).toBe(2)
  })

  it('has no current line without timings', () => {
    expect(currentLine({ synced: false, lines: [{ text: 'one' }] }, 50)).toBe(-1)
  })
})
