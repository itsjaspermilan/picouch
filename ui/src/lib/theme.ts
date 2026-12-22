import { session } from './session.svelte'

/** Theme colours a profile can pick; the first is PiCouch's own amber. */
export const ACCENTS = [
  { name: 'Amber', color: '#f5a524' },
  { name: 'Tangerine', color: '#ff7a3d' },
  { name: 'Rose', color: '#f2577f' },
  { name: 'Violet', color: '#a47bff' },
  { name: 'Blue', color: '#4c9dff' },
  { name: 'Teal', color: '#2ec4b6' },
  { name: 'Green', color: '#5ccb6a' },
  { name: 'Lemon', color: '#e8d13c' },
] as const

export const DEFAULT_ACCENT: string = ACCENTS[0].color

/** Shows a colour across the UI; it fades in (see --accent in theme.css). */
export function showAccent(color?: string | null) {
  document.documentElement.style.setProperty('--accent', color || DEFAULT_ACCENT)
}

/**
 * Puts back the colour of whoever is watching, after a screen previewed others.
 * Call it from onDestroy. It is deferred because Svelte hands teardown code the
 * state from before the change that destroyed the screen, e.g. the old profile.
 */
export function restoreAccent() {
  queueMicrotask(() => showAccent(session.profile?.accent))
}
