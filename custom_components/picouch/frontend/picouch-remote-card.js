// PiCouch remote card: a touchpad like the Apple TV remote. Swipe to move
// (one step per swipe distance, so a long swipe moves several times), tap to
// select, and Back / Home / Play-Pause below; hold Home for "Who's watching?". With a mouse (a computer) it
// shows a d-pad instead, and the arrow keys work once the card is clicked.
// Set `mode: touchpad` or `mode: buttons` to choose. In a panel view (or with
// `fill: true`) it fills the screen and doesn't scroll. Loaded by the PiCouch integration.

const STEP = 56 // px of travel per arrow press
const TAP_SLOP = 12 // px a tap may wander
const TAP_TIME = 350 // ms a tap may last
const HOLD = 600 // ms holding Home takes to log off
// PiCouch's couch, the same shapes as the logo; cut lines come from the mask.
const COUCH = `<svg class="couch" viewBox="84 136 344 240" aria-hidden="true">
  <mask id="couch"><g fill="#fff" stroke="#000" stroke-width="24" paint-order="stroke">
    <rect x="146" y="144" width="220" height="124" rx="38"/><rect x="140" y="252" width="232" height="84" rx="22"/>
    <rect x="92" y="210" width="84" height="132" rx="36"/><rect x="336" y="210" width="84" height="132" rx="36"/>
    <rect x="120" y="328" width="26" height="40" rx="9" stroke="none"/><rect x="366" y="328" width="26" height="40" rx="9" stroke="none"/>
  </g><path d="M236 174 L236 232 L286 203 Z" stroke="#000" stroke-width="12" stroke-linejoin="round"/></mask>
  <rect x="84" y="136" width="344" height="240" fill="currentColor" mask="url(#couch)"/>
</svg>`
const MOUSE = window.matchMedia('(hover: hover) and (pointer: fine)')
const KEYBOARD = {
  ArrowUp: 'up',
  ArrowDown: 'down',
  ArrowLeft: 'left',
  ArrowRight: 'right',
  Enter: 'select',
  Backspace: 'back',
  Escape: 'back',
  ' ': 'playpause',
}

class PiCouchRemoteCard extends HTMLElement {
  setConfig(config) {
    if (!config.entity || !config.entity.startsWith('remote.')) {
      throw new Error('Set entity to a PiCouch remote, e.g. remote.living_room_picouch')
    }
    this._config = config
    this._queue = Promise.resolve()
    if (!this.shadowRoot) this._build()
    this._applyMode()
  }

  connectedCallback() {
    this._onMouse = () => this._applyMode()
    MOUSE.addEventListener('change', this._onMouse)
  }

  disconnectedCallback() {
    MOUSE.removeEventListener('change', this._onMouse)
  }

  // Home Assistant sets this on the card of a panel view.
  set isPanel(panel) {
    this._panel = panel
    this._applyMode()
  }

  _applyMode() {
    if (!this.shadowRoot) return
    const mode = this._config.mode
    const buttons = mode === 'buttons' || (mode !== 'touchpad' && MOUSE.matches)
    this.shadowRoot.querySelector('ha-card').classList.toggle('buttons', buttons)
    this.toggleAttribute('fill', this._config.fill ?? !!this._panel)
  }

  set hass(hass) {
    this._hass = hass
    this._render()
  }

  getCardSize() {
    return 8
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
        /* Fill the screen under the header so the page never scrolls. */
        :host([fill]) {
          height: calc(100dvh - var(--header-height, 56px) - env(safe-area-inset-top, 0px)
            - env(safe-area-inset-bottom, 0px));
          overscroll-behavior: none;
        }
        :host([fill]) ha-card {
          box-sizing: border-box; height: 100%; display: flex; flex-direction: column;
          border-radius: 0; padding-bottom: max(16px, env(safe-area-inset-bottom, 0px));
        }
        :host([fill]) .pad { flex: 1 1 0; min-height: 120px; aspect-ratio: auto; }
        /* Round, as big as the space left by the header and buttons allows. */
        :host([fill]) ha-card { container-type: size; }
        :host([fill]) ha-card.buttons .dpad { flex: none; width: min(100%, 420px, calc(100cqh - 250px)); }
        :host([fill]) .row, :host([fill]) .volume { flex: none; }
        :host([fill]) ha-card > * { box-sizing: border-box; width: 100%; max-width: 560px; margin-inline: auto; }
        :host([fill]) ha-card.buttons .dpad { margin-block: auto; }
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
        .dpad { display: none; position: relative; width: min(100%, 300px); aspect-ratio: 1; margin: 0 auto;
          border-radius: 50%; background: radial-gradient(circle at 50% 40%, #2a2e37, #1d2027 70%); }
        ha-card.buttons .pad { display: none; }
        ha-card.buttons .dpad { display: block; }
        .dpad button { position: absolute; width: 33%; height: 33%; border-radius: 50%; background: transparent; }
        .dpad button:hover { background: rgba(255,255,255,0.06); }
        .dpad button:active { background: rgba(255,255,255,0.12); }
        .dpad [data-key=up] { top: 2%; left: 33.5%; }
        .dpad [data-key=down] { bottom: 2%; left: 33.5%; }
        .dpad [data-key=left] { left: 2%; top: 33.5%; }
        .dpad [data-key=right] { right: 2%; top: 33.5%; }
        .dpad [data-key=select] { top: 30%; left: 30%; width: 40%; height: 40%; background: #262a32;
          font-size: 17px; font-weight: 600; letter-spacing: 0.04em; }
        .dpad [data-key=select]:hover { background: #2e333c; }
        .dpad button ha-icon { --mdc-icon-size: 34px; }
        ha-card:focus { outline: none; }
        ha-card:focus-visible { box-shadow: 0 0 0 2px #f5a524; }
        .row { display: grid; grid-template-columns: repeat(3, 1fr); gap: 14px; margin-top: 16px; }
        button {
          display: grid; place-items: center; height: 64px; border: 0; border-radius: 999px;
          background: #262a32; color: #f2f4f8; cursor: pointer; -webkit-tap-highlight-color: transparent;
          transition: transform 90ms, background 90ms;
        }
        button:active { transform: scale(0.94); background: #323743; }
        button ha-icon { --mdc-icon-size: 28px; }
        button { -webkit-touch-callout: none; user-select: none; -webkit-user-select: none; }
        .couch { width: 37px; height: 26px; }
        [data-key=home].holding { background: #4a3714; transition: background ${HOLD}ms linear; }
        .volume { display: grid; grid-template-columns: 1fr 1.2fr 1fr; gap: 14px; margin-top: 14px; }
        .volume button { height: 52px; }
        .mute { display: flex; gap: 8px; justify-content: center; align-items: center; }
        .mute .level { font: 600 15px/1 ui-monospace, monospace; color: #8b93a3; }
        .mute.muted ha-icon { color: #f5a524; }
        .power { width: 40px; height: 40px; background: transparent; }
        .power.on ha-icon { color: #f5a524; }
      </style>
      <ha-card tabindex="0">
        <div class="top">
          <div class="now"><div class="title"></div><div class="sub"></div></div>
          <button class="power" title="TV power"><ha-icon icon="mdi:power"></ha-icon></button>
        </div>
        <div class="pad">
          <div class="flash"></div>
          <div class="dot"></div>
          <div class="hint">Swipe to move · tap to select</div>
        </div>
        <div class="dpad">
          <button data-key="up" title="Up"><ha-icon icon="mdi:chevron-up"></ha-icon></button>
          <button data-key="left" title="Left"><ha-icon icon="mdi:chevron-left"></ha-icon></button>
          <button data-key="select" title="OK">OK</button>
          <button data-key="right" title="Right"><ha-icon icon="mdi:chevron-right"></ha-icon></button>
          <button data-key="down" title="Down"><ha-icon icon="mdi:chevron-down"></ha-icon></button>
        </div>
        <div class="row">
          <button data-key="back" title="Back"><ha-icon icon="mdi:chevron-left"></ha-icon></button>
          <button data-key="home" title="Home (hold: Who's watching?)">${COUCH}</button>
          <button data-key="playpause" title="Play / Pause"><ha-icon icon="mdi:play-pause"></ha-icon></button>
        </div>
        <div class="volume">
          <button data-key="volumedown" title="Volume down"><ha-icon icon="mdi:volume-minus"></ha-icon></button>
          <button data-key="mute" class="mute" title="Mute">
            <ha-icon icon="mdi:volume-high"></ha-icon><span class="level"></span>
          </button>
          <button data-key="volumeup" title="Volume up"><ha-icon icon="mdi:volume-plus"></ha-icon></button>
        </div>
      </ha-card>`
    this._pad = root.querySelector('.pad')
    this._dot = root.querySelector('.dot')
    this._flash = root.querySelector('.flash')
    this._hint = root.querySelector('.hint')
    root.querySelectorAll('[data-key]').forEach((b) => {
      if (b.dataset.key === 'home') this._bindHome(b)
      else b.addEventListener('click', () => this._send(b.dataset.key))
    })
    root.querySelector('.power').addEventListener('click', () => this._power())
    // On a computer, the keyboard works once the card has been clicked.
    const card = root.querySelector('ha-card')
    card.addEventListener('pointerdown', (e) => {
      if (e.pointerType === 'mouse') card.focus({ preventScroll: true })
    })
    card.addEventListener('keydown', (e) => {
      const key = KEYBOARD[e.key]
      if (!key || e.altKey || e.ctrlKey || e.metaKey) return
      e.preventDefault()
      this._send(key)
    })
    this._bindPad()
  }

  // Tap Home to go home; hold it to log off to "Who's watching?".
  _bindHome(b) {
    let timer = null
    let held = false
    const cancel = () => {
      clearTimeout(timer)
      timer = null
      b.classList.remove('holding')
    }
    b.addEventListener('pointerdown', () => {
      held = false
      b.classList.add('holding')
      timer = setTimeout(() => {
        cancel()
        held = true
        this._send('profiles')
      }, HOLD)
    })
    b.addEventListener('pointerup', cancel)
    b.addEventListener('pointerleave', cancel)
    b.addEventListener('pointercancel', cancel)
    b.addEventListener('contextmenu', (e) => e.preventDefault())
    b.addEventListener('click', () => {
      if (held) held = false
      else this._send('home')
    })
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
    window.dispatchEvent(new CustomEvent('haptic', { detail: key === 'profiles' ? 'heavy' : key === 'select' ? 'medium' : 'light' }))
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
    } else if (a.media_artist) {
      sub = a.media_artist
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
    // The level is only known when a soundbar reports it over HDMI-CEC.
    const level = a.volume_level
    const muted = a.is_volume_muted === true
    const mute = this.shadowRoot.querySelector('.mute')
    mute.classList.toggle('muted', muted)
    mute.querySelector('ha-icon').setAttribute('icon', muted ? 'mdi:volume-off' : 'mdi:volume-high')
    mute.querySelector('.level').textContent = typeof level === 'number' ? String(Math.round(level * 100)) : ''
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
