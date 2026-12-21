/**
 * Scrolls focused elements into view in a way that agrees with CSS scroll snapping.
 *
 * `scrollIntoView({block: 'nearest'})` scrolls just far enough to show the element,
 * which usually lands between snap points; mandatory snapping then pulls the list
 * to the closest snap point — often the row you just left — and the focused item
 * ends up off screen. Instead we pick a snap position ourselves: the one nearest to
 * where we are (or are heading) that shows the whole element.
 */

/** Positions along one axis, in scroll coordinates (i.e. relative to scroll offset 0). */
export interface Span {
  start: number
  end: number
}

export interface Viewport {
  /** Where the container is scrolled to, or currently scrolling to. */
  offset: number
  size: number
  max: number
  padStart: number
  padEnd: number
}

/**
 * Chooses the scroll offset that shows `target`. `snaps` are the container's snap
 * offsets (empty if it doesn't snap); `own` is the snap offset of the snap area
 * containing the target, used when no snap offset shows all of it. `margin` is
 * extra room around the target that is kept visible when possible.
 */
export function revealOffset(target: Span, view: Viewport, snaps: number[], own?: number, margin = 0): number {
  const clamp = (n: number) => Math.round(Math.min(Math.max(n, 0), view.max))
  const roomy = { start: target.start - margin, end: target.end + margin }
  const fits = (o: number, t: Span) => t.start >= o + view.padStart - 1 && t.end <= o + view.size - view.padEnd + 1

  if (!snaps.length) {
    if (fits(view.offset, target)) return view.offset
    const t = roomy
    if (t.start < view.offset + view.padStart || t.end - t.start > view.size - view.padStart - view.padEnd)
      return clamp(t.start - view.padStart)
    return clamp(t.end - view.size + view.padEnd)
  }

  const candidates = [...new Set(snaps.map(clamp))]
  for (const t of [roomy, target]) {
    let best: number | null = null
    for (const o of candidates) {
      if (fits(o, t) && (best === null || Math.abs(o - view.offset) < Math.abs(best - view.offset))) best = o
    }
    if (best !== null) return best
  }
  return clamp(own ?? target.start - view.padStart)
}

type Axis = 'y' | 'x'

/** Where each container is animating to, so quick key presses build on it rather than on a mid-scroll position. */
const heading = new WeakMap<HTMLElement, number>()

/** Room for the focus ring and scale-up around the focused element. */
const MARGIN = 16

export function reveal(el: HTMLElement, behavior: ScrollBehavior = 'smooth') {
  // Innermost container first: scrolling a row sideways doesn't move it vertically.
  for (let c = el.parentElement; c && c !== document.body; c = c.parentElement) {
    if (c.hasAttribute('data-own-scroll')) break
    const style = getComputedStyle(c)
    for (const axis of ['x', 'y'] as Axis[]) {
      const overflow = axis === 'y' ? style.overflowY : style.overflowX
      if (overflow !== 'auto' && overflow !== 'scroll') continue
      const scrollSize = axis === 'y' ? c.scrollHeight : c.scrollWidth
      const clientSize = axis === 'y' ? c.clientHeight : c.clientWidth
      if (scrollSize <= clientSize) continue
      scrollAxis(c, el, axis, style, behavior)
    }
  }
}

function scrollAxis(c: HTMLElement, el: HTMLElement, axis: Axis, style: CSSStyleDeclaration, behavior: ScrollBehavior) {
  const y = axis === 'y'
  const scrollPos = y ? c.scrollTop : c.scrollLeft
  const cRect = c.getBoundingClientRect()
  // The shell may be scaled to fit the screen: rects are in screen pixels, scroll offsets in CSS pixels.
  const layoutSize = y ? c.offsetHeight : c.offsetWidth
  const scale = layoutSize ? (y ? cRect.height : cRect.width) / layoutSize || 1 : 1
  const cStart = (y ? cRect.top : cRect.left) + (y ? c.clientTop : c.clientLeft) * scale
  const toScroll = (r: DOMRect) => ({
    start: ((y ? r.top : r.left) - cStart) / scale + scrollPos,
    end: ((y ? r.bottom : r.right) - cStart) / scale + scrollPos,
  })
  const target = toScroll(el.getBoundingClientRect())

  const px = (v: string) => (v.endsWith('px') ? parseFloat(v) : 0)
  const padStart = px(y ? style.scrollPaddingTop : style.scrollPaddingLeft)
  const padEnd = px(y ? style.scrollPaddingBottom : style.scrollPaddingRight)
  const size = y ? c.clientHeight : c.clientWidth
  const max = (y ? c.scrollHeight : c.scrollWidth) - size

  // Snap areas are the snap-aligned elements whose nearest scroll container is `c`.
  const snaps: number[] = []
  let own: number | undefined
  const snapType = style.scrollSnapType
  if (snapType && snapType !== 'none' && (snapType.includes(axis) || snapType.includes('both') || snapType.includes(y ? 'block' : 'inline'))) {
    const area = snapArea(c, el)
    if (area?.parentElement) {
      for (const sib of area.parentElement.children) {
        const o = snapOffset(sib as HTMLElement, toScroll, y, padStart, size)
        if (o === null) continue
        snaps.push(o)
        if (sib === area) own = o
      }
    }
  }

  const offset = heading.get(c) ?? scrollPos
  const next = revealOffset(target, { offset, size, max, padStart, padEnd }, snaps, own, MARGIN)
  if (Math.abs(next - offset) < 1 && Math.abs(next - scrollPos) < 1) return
  heading.set(c, next)
  c.addEventListener('scrollend', () => heading.delete(c), { once: true })
  c.scrollTo({ [y ? 'top' : 'left']: next, behavior })
}

/** The element between `el` and container `c` that snaps in `c`, if any. */
function snapArea(c: HTMLElement, el: HTMLElement): HTMLElement | null {
  const chain: HTMLElement[] = []
  for (let n: HTMLElement | null = el; n && n !== c; n = n.parentElement) chain.push(n)
  let found: HTMLElement | null = null
  // From the container inwards, until we enter another scroll container.
  for (const n of chain.reverse()) {
    const s = getComputedStyle(n)
    if (s.scrollSnapAlign && s.scrollSnapAlign !== 'none') found = n
    if (n !== el && /(auto|scroll)/.test(s.overflowX + s.overflowY)) break
  }
  return found
}

function snapOffset(
  el: HTMLElement,
  toScroll: (r: DOMRect) => Span,
  y: boolean,
  padStart: number,
  size: number,
): number | null {
  const align = getComputedStyle(el).scrollSnapAlign
  if (!align || align === 'none') return null
  // "block inline" when two values are given.
  const parts = align.split(' ')
  const a = (y ? parts[0] : (parts[1] ?? parts[0])) as string
  if (a === 'none') return null
  const r = toScroll(el.getBoundingClientRect())
  if (a === 'center') return (r.start + r.end) / 2 - size / 2
  if (a === 'end') return r.end - size
  return r.start - padStart
}
