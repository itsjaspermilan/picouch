import type { Component } from 'svelte'

export interface ScreenEntry {
  id: number
  component: Component<any>
  props: Record<string, unknown>
}

let nextId = 1

/**
 * Screen stack. Screens below the top stay mounted (hidden), so going back
 * restores their scroll position and focus exactly.
 */
class Nav {
  stack = $state<ScreenEntry[]>([])

  push<P extends Record<string, unknown>>(component: Component<P>, props?: P) {
    this.stack.push({ id: nextId++, component, props: props ?? {} })
  }

  /** Replace the whole stack, e.g. after signing in. */
  reset<P extends Record<string, unknown>>(component: Component<P>, props?: P) {
    this.stack = [{ id: nextId++, component, props: props ?? {} }]
  }

  /** Pop the top screen. Returns false when already at the root. */
  back(): boolean {
    if (this.stack.length <= 1) return false
    this.stack.pop()
    return true
  }
}

export const nav = new Nav()
