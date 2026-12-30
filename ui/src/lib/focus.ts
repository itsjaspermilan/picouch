import type { Attachment } from 'svelte/attachments'
import { pickNext, type Direction } from './geometry'
import { press } from './motion'
import { reveal } from './reveal'

export interface FocusOptions {
  onSelect?: () => void
  onFocus?: () => void
  autofocus?: boolean
  disabled?: boolean
}

/**
 * Spatial focus engine for remote-control navigation. Focusable elements are
 * registered with `{@attach focusable(...)}`; screens and dialogs attach `focusScope`,
 * and only the newest scope receives focus. Containers marked with
 * `data-focus-group` remember their last focused child, so returning to a row
 * lands where you left it (unless they also have `data-focus-fresh`, as the on-screen
 * keyboard's rows do, where the nearest key is what you expect).
 */
class FocusEngine {
  private options = new Map<HTMLElement, FocusOptions>()
  private scopes: HTMLElement[] = []
  private groupMemory = new WeakMap<HTMLElement, HTMLElement>()
  private scopeMemory = new WeakMap<HTMLElement, HTMLElement>()
  private repairQueued = false
  current: HTMLElement | null = null

  register(el: HTMLElement, opts: FocusOptions) {
    this.options.set(el, opts)
    el.tabIndex = -1
    // autofocus marks the preferred starting point; it never steals focus within a scope.
    if (opts.autofocus && this.inActiveScope(el) && !(this.current && this.inActiveScope(this.current))) {
      queueMicrotask(() => this.focus(el))
    } else this.queueRepair()
  }

  unregister(el: HTMLElement) {
    this.options.delete(el)
    // Attachments re-register when their options change, so only repair later if it stays gone.
    if (this.current === el) this.queueRepair()
  }

  pushScope(el: HTMLElement) {
    const top = this.topScope()
    if (top && this.current) this.scopeMemory.set(top, this.current)
    this.scopes.push(el)
    this.queueRepair()
  }

  popScope(el: HTMLElement) {
    this.scopes = this.scopes.filter((s) => s !== el)
    if (this.current && el.contains(this.current)) this.current = null
    this.queueRepair()
  }

  focus(el: HTMLElement) {
    if (!this.options.has(el) || this.options.get(el)?.disabled || el.closest('[inert]')) return
    if (this.current && this.current !== el) this.current.removeAttribute('data-focused')
    this.current = el
    el.setAttribute('data-focused', '')
    el.focus({ preventScroll: true })
    const group = el.closest<HTMLElement>('[data-focus-group]')
    if (group) this.groupMemory.set(group, el)
    reveal(el)
    this.options.get(el)?.onFocus?.()
  }

  /** Make `el` the remembered item of its focus group without focusing it, e.g. the episode to resume. */
  remember(el: HTMLElement) {
    const group = el.closest<HTMLElement>('[data-focus-group]')
    if (group) this.groupMemory.set(group, el)
  }

  /** Whether focus is currently inside `container`. */
  within(container: Element | null | undefined): boolean {
    return !!container && !!this.current && container.contains(this.current)
  }

  move(dir: Direction): boolean {
    const from = this.current
    if (!from || !from.isConnected) {
      this.repair()
      return this.current !== null
    }
    const fromGroup = from.closest<HTMLElement>('[data-focus-group]')
    const candidates = this.candidates()
      .filter((el) => el !== from)
      .map((el) => ({ item: el, rect: el.getBoundingClientRect() }))
    // Sideways off the end of a row stays put instead of jumping to whatever is diagonal.
    const diagonal = !(fromGroup && (dir === 'left' || dir === 'right'))
    let next = pickNext(from.getBoundingClientRect(), candidates, dir, { diagonal })
    if (!next) return false

    // Entering a different row/group: go back to where we were in it.
    const group = next.closest<HTMLElement>('[data-focus-group]')
    if (group && group !== fromGroup && !group.hasAttribute('data-focus-fresh')) {
      const remembered = this.groupMemory.get(group)
      if (remembered && remembered.isConnected && this.isCandidate(remembered)) next = remembered
    }
    this.focus(next)
    return true
  }

  select(): boolean {
    const opts = this.current && this.options.get(this.current)
    if (!opts?.onSelect || opts.disabled) return false
    press(this.current!)
    opts.onSelect()
    return true
  }

  private topScope(): HTMLElement | null {
    return this.scopes.at(-1) ?? null
  }

  private inActiveScope(el: HTMLElement) {
    const scope = this.topScope()
    return !scope || scope.contains(el)
  }

  private isCandidate(el: HTMLElement) {
    const opts = this.options.get(el)
    return (
      !!opts &&
      !opts.disabled &&
      this.inActiveScope(el) &&
      el.getClientRects().length > 0 &&
      // Hidden-but-alive content (other tabs, covered screens) is inert.
      !el.closest('[inert]')
    )
  }

  private candidates(): HTMLElement[] {
    return [...this.options.keys()].filter((el) => this.isCandidate(el))
  }

  private queueRepair() {
    if (this.repairQueued) return
    this.repairQueued = true
    requestAnimationFrame(() => {
      this.repairQueued = false
      this.repair()
    })
  }

  /** Make sure something sensible in the active scope has focus. */
  private repair() {
    if (this.current && this.current.isConnected && this.isCandidate(this.current)) return
    const scope = this.topScope()
    const remembered = scope && this.scopeMemory.get(scope)
    if (remembered && remembered.isConnected && this.isCandidate(remembered)) return this.focus(remembered)
    const candidates = this.candidates()
    const auto = candidates.find((el) => this.options.get(el)?.autofocus)
    const first = auto ?? candidates.sort(documentOrder)[0]
    if (first) this.focus(first)
  }
}

function documentOrder(a: Node, b: Node) {
  return a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1
}

export const focusEngine = new FocusEngine()

export function focusable(opts: FocusOptions = {}): Attachment<HTMLElement> {
  return (el) => {
    focusEngine.register(el, opts)
    const click = () => {
      focusEngine.focus(el)
      focusEngine.select()
    }
    el.addEventListener('click', click)
    return () => {
      el.removeEventListener('click', click)
      focusEngine.unregister(el)
    }
  }
}

export const focusScope: Attachment<HTMLElement> = (el) => {
  focusEngine.pushScope(el)
  return () => focusEngine.popScope(el)
}
