import { focusEngine } from './focus'

export type Key =
  | 'up' | 'down' | 'left' | 'right' | 'select' | 'back' | 'home' | 'menu'
  | 'playpause' | 'next' | 'previous' | 'stop'

/** A handler returns true when it consumed the key. Newest handler runs first. */
export type KeyHandler = (key: Key) => boolean

const handlers: { handler: KeyHandler; owner?: Element }[] = []

/**
 * Registers a key handler. With an owner element, the handler only runs while
 * that element is on the visible screen (not inside an inert, covered screen).
 */
export function onKey(handler: KeyHandler, owner?: Element): () => void {
  const entry = { handler, owner }
  handlers.push(entry)
  return () => {
    const i = handlers.lastIndexOf(entry)
    if (i >= 0) handlers.splice(i, 1)
  }
}

export function dispatchKey(key: Key) {
  for (let i = handlers.length - 1; i >= 0; i--) {
    const { handler, owner } = handlers[i]
    if (owner && (!owner.isConnected || owner.closest('[inert]'))) continue
    if (handler(key)) return
  }
  switch (key) {
    case 'up':
    case 'down':
    case 'left':
    case 'right':
      focusEngine.move(key)
      break
    case 'select':
      focusEngine.select()
      break
  }
}

const keyboardMap: Record<string, Key> = {
  ArrowUp: 'up',
  ArrowDown: 'down',
  ArrowLeft: 'left',
  ArrowRight: 'right',
  Enter: 'select',
  ' ': 'select',
  Escape: 'back',
  Backspace: 'back',
  BrowserBack: 'back',
  GoBack: 'back',
  Home: 'home',
  BrowserHome: 'home',
  ContextMenu: 'menu',
  MediaPlayPause: 'playpause',
  MediaTrackNext: 'next',
  MediaTrackPrevious: 'previous',
  MediaStop: 'stop',
}

/** Wires up the physical keyboard and the daemon's remote-input stream. */
export function startInput() {
  window.addEventListener('keydown', (e) => {
    if (e.defaultPrevented || e.ctrlKey || e.altKey || e.metaKey) return
    const key = keyboardMap[e.key]
    if (!key) return
    e.preventDefault()
    dispatchKey(key)
  })
  connectEvents()
}

type EventListener = (data: any) => void
const listeners = new Map<string, Set<EventListener>>()

/** Subscribes to a daemon event type (other than input), e.g. "player". */
export function onEvent(type: string, fn: EventListener): () => void {
  if (!listeners.has(type)) listeners.set(type, new Set())
  listeners.get(type)!.add(fn)
  return () => listeners.get(type)?.delete(fn)
}

function connectEvents(retryMs = 500) {
  const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/events`)
  ws.onopen = () => {
    retryMs = 500
    listeners.get('open')?.forEach((fn) => fn(undefined))
  }
  ws.onmessage = (msg) => {
    const ev = JSON.parse(msg.data)
    if (ev.type === 'input') dispatchKey(ev.key)
    else listeners.get(ev.type)?.forEach((fn) => fn(ev.data))
  }
  ws.onclose = () => setTimeout(() => connectEvents(Math.min(retryMs * 2, 5000)), retryMs)
}
