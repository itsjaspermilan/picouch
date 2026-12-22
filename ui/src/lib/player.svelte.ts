import { markStale, playback, type PlayerState } from './api'
import { onEvent } from './input'

/** Mirrors the daemon's player so screens can react to playback. */
class PlayerStore {
  state = $state<PlayerState>({ state: 'idle', position: 0, duration: 0 })
  /** Increments whenever playback ends, so screens can refresh progress. */
  ended = $state(0)

  start() {
    onEvent('player', (s: PlayerState) => this.set(s))
    // Jellyfin has saved the resume point: refresh again, as the refresh on
    // going idle may have beaten it (Home straight from the player).
    onEvent('progress', () => {
      markStale()
      this.ended++
    })
    // Catch up after (re)connecting, in case events were missed.
    onEvent('open', () => playback.state().then((s) => this.set(s)).catch(() => {}))
  }

  private set(s: PlayerState) {
    const was = this.state.state
    this.state = s
    if (s.state === 'idle' && was !== 'idle') {
      // Resume points, watched marks and Next Up have moved on.
      markStale()
      this.ended++
    }
  }
}

export const player = new PlayerStore()
