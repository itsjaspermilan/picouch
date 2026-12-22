// PiCouch remote card: a touchpad like the Apple TV remote. Swipe to move
// (one step per swipe distance, so a long swipe moves several times), tap to
// select, and Back / Home / Play-Pause below. Loaded by the PiCouch integration.

const STEP = 56 // px of travel per arrow press
const TAP_SLOP = 12 // px a tap may wander
const TAP_TIME = 350 // ms a tap may last

class PiCouchRemoteCard extends HTMLElement {
  setConfig(config) {
    if (!config.entity || !config.entity.startsWith('remote.')) {
      throw new Error('Set entity to a PiCouch remote, e.g. remote.living_room_picouch')
    }
    this._config = config
    this._queue = Promise.resolve()
    if (!this.shadowRoot) this._build()
  }

  set hass(hass) {
    this._hass = hass
    this._render()
  }

  getCardSize() {
    return 7
  }

  getGridOptions() {
    return { columns: 12, rows: 'auto', min_columns: 6 }
  }

  static getStubConfig(hass) {
    const entity = Object.keys(hass.states).find((id) => id.startsWith('remote.') && id.includes('picouch'))
    return { entity: entity || 'remote.picouch' }
  }

  get _player() {
    return this._config.media_player || this._config.entity.replace(/^remote\./, 'media_player.')
  }

  _build() {
    const root = this.attachShadow({ mode: 'open' })
    root.innerHTML = `
      <style>
        :host { display: block; }
        ha-card { padding: 16px; background: #15171c; color: #f2f4f8; border-radius: 24px; overflow: hidden; }
        .top { display: flex; align-items: center; gap: 12px; min-height: 40px; margin-bottom: 14px; }
        .now { flex: 1; min-width: 0; }
        .now .title { font-size: 16px; font-weight: 600; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
        .now .sub { font-size: 13px; color: #8b93a3; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
        .pad {
          position: relative; aspect-ratio: 1; border-radius: 22px; overflow: hidden;
          background: radial-gradient(circle at 50% 40%, #2a2e37, #1d2027 70%);
          box-shadow: inset 0 1px 0 rgba(255,255,255,0.06);
          touch-action: none; user-select: none; -webkit-user-select: none; cursor: pointer;
          -webkit-tap-highlight-color: transparent;
        }
        .pad .hint {
          position: absolute; inset: 0; display: grid; place-items: center; pointer-events: none;
          color: rgba(255,255,255,0.18); font-size: 14px; letter-spacing: 0.04em;
        }
        .dot {
          position: absolute; width: 64px; height: 64px; margin: -32px 0 0 -32px; border-radius: 50%;
          background: rgba(255,255,255,0.14); pointer-events: none; opacity: 0; transition: opacity 160ms;
        }
        .dot.on { opacity: 1; }
        .flash { position: absolute; inset: 0; pointer-events: none; opacity: 0; }
        .flash.go { animation: flash 260ms ease-out; }
        .flash.up { background: linear-gradient(to bottom, rgba(245,165,36,0.28), transparent 45%); }
        .flash.down { background: linear-gradient(to top, rgba(245,165,36,0.28), transparent 45%); }
        .flash.left { background: linear-gradient(to right, rgba(245,165,36,0.28), transparent 45%); }
        .flash.right { background: linear-gradient(to left, rgba(245,165,36,0.28), transparent 45%); }
        .flash.select { background: radial-gradient(circle, rgba(245,165,36,0.30), transparent 60%); }
        @keyframes flash { from { opacity: 1; } to { opacity: 0; } }
        .buttons { display: grid; grid-template-columns: repeat(3, 1fr); gap: 14px; margin-top: 16px; }
        button {
          display: grid; place-items: center; height: 64px; border: 0; border-radius: 999px;
          background: #262a32; color: #f2f4f8; cursor: pointer; -webkit-tap-highlight-color: transparent;
          transition: transform 90ms, background 90ms;
        }
        button:active { transform: scale(0.94); background: #323743; }
        button ha-icon { --mdc-icon-size: 28px; }
        .power { width: 40px; height: 40px; background: transparent; }
        .power.on ha-icon { color: #f5a524; }
      </style>
      <ha-card>
        <div class="top">
          <div class="now"><div class="title"></div><div class="sub"></div></div>
          <button class="power" title="TV power"><ha-icon icon="mdi:power"></ha-icon></button>
        </div>
        <div class="pad">
          <div class="flash"></div>
          <div class="dot"></div>
          <div class="hint">Swipe to move · tap to select</div>
        </div>
        <div class="buttons">
          <button data-key="back" title="Back"><ha-icon icon="mdi:chevron-left"></ha-icon></button>
          <button data-key="home" title="Home"><ha-icon icon="mdi:television"></ha-icon></button>
          <button data-key="playpause" title="Play / Pause"><ha-icon icon="mdi:play-pause"></ha-icon></button>
        </div>
      </ha-card>`
    this._pad = root.querySelector('.pad')
    this._dot = root.querySelector('.dot')
    this._flash = root.querySelector('.flash')
    this._hint = root.querySelector('.hint')
    root.querySelectorAll('[data-key]').forEach((b) =>
      b.addEventListener('click', () => this._send(b.dataset.key)),
    )
    root.querySelector('.power').addEventListener('click', () => this._power())
    this._bindPad()
  }

  _bindPad() {
    let touch = null
    const pos = (e) => {
      const r = this._pad.getBoundingClientRect()
      return { x: e.clientX - r.left, y: e.clientY - r.top }
    }
    this._pad.addEventListener('pointerdown', (e) => {
      this._pad.setPointerCapture(e.pointerId)
      const p = pos(e)
      touch = { id: e.pointerId, ox: p.x, oy: p.y, sx: p.x, sy: p.y, t: Date.now(), moved: false }
      this._moveDot(p, true)
    })
    this._pad.addEventListener('pointermove', (e) => {
      if (!touch || e.pointerId !== touch.id) return
      const p = pos(e)
      this._moveDot(p, true)
      if (Math.hypot(p.x - touch.sx, p.y - touch.sy) > TAP_SLOP) touch.moved = true
      // Each STEP of travel along the main axis is one arrow press.
      const dx = p.x - touch.ox
      const dy = p.y - touch.oy
      if (Math.max(Math.abs(dx), Math.abs(dy)) < STEP) return
      const key = Math.abs(dx) > Math.abs(dy) ? (dx > 0 ? 'right' : 'left') : dy > 0 ? 'down' : 'up'
      this._send(key)
      touch.ox = p.x
      touch.oy = p.y
    })
    const end = (e) => {
      if (!touch || e.pointerId !== touch.id) return
      if (e.type === 'pointerup' && !touch.moved && Date.now() - touch.t < TAP_TIME) this._send('select')
      touch = null
      this._moveDot(null, false)
    }
    this._pad.addEventListener('pointerup', end)
    this._pad.addEventListener('pointercancel', end)
  }

  _moveDot(p, on) {
    if (p) {
      this._dot.style.left = `${p.x}px`
      this._dot.style.top = `${p.y}px`
    }
    this._dot.classList.toggle('on', on)
    if (on) this._hint.style.opacity = '0'
  }

  _feedback(key) {
    if (['up', 'down', 'left', 'right', 'select'].includes(key)) {
      this._flash.className = 'flash'
      void this._flash.offsetWidth
      this._flash.className = `flash ${key} go`
    }
    // The Home Assistant app turns this into a vibration.
    window.dispatchEvent(new CustomEvent('haptic', { detail: key === 'select' ? 'medium' : 'light' }))
  }

  _send(key) {
    this._feedback(key)
    // One at a time, so a fast swipe arrives in order.
    this._queue = this._queue
      .then(() =>
        this._hass.callService('remote', 'send_command', { entity_id: this._config.entity, command: key }),
      )
      .catch((err) => console.warn('PiCouch remote:', err))
  }

  _power() {
    const on = this._hass.states[this._config.entity]?.state === 'on'
    window.dispatchEvent(new CustomEvent('haptic', { detail: 'medium' }))
    this._hass.callService('remote', on ? 'turn_off' : 'turn_on', { entity_id: this._config.entity })
  }

  _render() {
    if (!this.shadowRoot || !this._hass) return
    const remote = this._hass.states[this._config.entity]
    const player = this._hass.states[this._player]
    const a = player?.attributes || {}
    let title = a.media_title || ''
    let sub = ''
    if (a.media_series_title) {
      sub = title
      title = a.media_series_title
    } else if (remote?.attributes?.current_activity) {
      sub = remote.attributes.current_activity
    }
    if (!title) {
      title = this._config.name || a.friendly_name || 'PiCouch'
      if (!remote || remote.state === 'unavailable') sub = 'Unavailable'
      else if (remote.state !== 'on') sub = 'TV is off'
    }
    this.shadowRoot.querySelector('.title').textContent = title
    this.shadowRoot.querySelector('.sub').textContent = sub
    this.shadowRoot.querySelector('.power').classList.toggle('on', remote?.state === 'on')
  }
}

customElements.define('picouch-remote-card', PiCouchRemoteCard)
window.customCards = window.customCards || []
window.customCards.push({
  type: 'picouch-remote-card',
  name: 'PiCouch remote',
  description: 'A touchpad remote for PiCouch: swipe to move, tap to select.',
  preview: true,
})
