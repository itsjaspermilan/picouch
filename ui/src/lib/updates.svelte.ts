import { api, type Updates } from './api'
import { onEvent } from './input'

/** Mirrors the daemon's view of system updates. */
class UpdatesStore {
  state = $state<Updates>({ supported: false, count: 0, security: 0, restartNeeded: false })
  /** This screen has seen an update run, so it should hear how it ended. */
  watching = $state(false)

  /** Something for the user to do: install updates or restart for them. */
  get pending() {
    return this.state.supported && (this.state.count > 0 || this.state.restartNeeded)
  }

  /** An update is running; the screen belongs to its progress. */
  get running() {
    const phase = this.state.progress?.phase
    return !!phase && phase !== 'failed'
  }

  /** A run this screen watched has failed: say so until dismissed. */
  get failed() {
    return this.watching && this.state.progress?.phase === 'failed'
  }

  start() {
    onEvent('updates', (u: Updates) => this.set(u))
    onEvent('open', () => this.refresh())
  }

  refresh() {
    api.updates().then((u) => this.set(u)).catch(() => {})
  }

  async install() {
    this.set(await api.installUpdates())
  }

  /** Puts a failed update's message away. */
  dismiss() {
    this.watching = false
  }

  private set(u: Updates) {
    this.state = u
    if (this.running) this.watching = true
  }
}

export const updates = new UpdatesStore()
