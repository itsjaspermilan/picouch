import { describe, expect, it } from 'vitest'
import { revealOffset } from './reveal'

const view = (offset: number) => ({ offset, size: 500, max: 2000, padStart: 0, padEnd: 0 })
// Rows of 400px snapping at their start.
const rows = [0, 400, 800, 1200, 1600]

describe('revealOffset', () => {
  it('moves to the next row instead of stopping between snap points', () => {
    // A card in the second row, partly below the fold.
    expect(revealOffset({ start: 450, end: 750 }, view(0), rows)).toBe(400)
  })

  it('stays put when the target is already visible', () => {
    expect(revealOffset({ start: 450, end: 750 }, view(400), rows)).toBe(400)
  })

  it('builds on where a scroll is heading during quick presses', () => {
    // Already heading to row 3; row 4's card needs the next snap point.
    expect(revealOffset({ start: 1250, end: 1550 }, view(800), rows)).toBe(1200)
  })

  it('keeps the margin when a snap point allows it, but not at the cost of hiding the target', () => {
    const snaps = [0, 96, 300]
    expect(revealOffset({ start: 120, end: 400 }, view(300), snaps, undefined, 16)).toBe(96)
    expect(revealOffset({ start: 96, end: 400 }, view(0), [96], undefined, 16)).toBe(96)
  })

  it('aligns the target’s own snap area when nothing shows all of it', () => {
    expect(revealOffset({ start: 420, end: 1100 }, view(0), rows, 400)).toBe(400)
  })

  it('scrolls the least amount when the container does not snap', () => {
    expect(revealOffset({ start: 600, end: 700 }, view(0), [])).toBe(200)
    expect(revealOffset({ start: 100, end: 200 }, view(300), [])).toBe(100)
    expect(revealOffset({ start: 1950, end: 2600 }, view(0), [])).toBe(1950)
  })
})
