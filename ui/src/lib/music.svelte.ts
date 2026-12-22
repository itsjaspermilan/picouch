import { music as api, type MusicCommand, type MusicState } from './api'
import { onEvent } from './input'

const idle: MusicState = { state: 'idle', position: 0, duration: 0, index: 0, count: 0, queueId: 0 }

/** Mirrors the daemon's music player, which plays behind the shell. */
class MusicStore {
  state = $state<MusicState>(idle)
  /** Ticks while playing, so the position below moves smoothly. */
  private now = $state(performance.now())
  private at = performance.now()
  private timer: ReturnType<typeof setInterval> | undefined

  readonly active = $derived(this.state.state !== 'idle' && this.state.state !== 'error')
  readonly playing = $derived(this.state.state === 'playing')
  /** Where the song is now; the daemon only says so when it changes course. */
  readonly position = $derived(
    this.state.state === 'playing'
      ? Math.min(this.state.position + (this.now - this.at) / 1000, this.state.duration || Infinity)
      : this.state.position,
  )

  start() {
    onEvent('music', (s: MusicState) => this.set(s))
    onEvent('open', () => api.state().then((s) => this.set(s)).catch(() => {}))
  }

  command(c: MusicCommand) {
    return api.command(c).catch(() => {})
  }

  private set(s: MusicState) {
    this.at = this.now = performance.now()
    this.state = s
    clearInterval(this.timer)
    if (s.state === 'playing') this.timer = setInterval(() => (this.now = performance.now()), 250)
  }
}

export const music = new MusicStore()
