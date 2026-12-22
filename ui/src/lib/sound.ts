/**
 * Navigation sounds, synthesised with Web Audio (no files to load, nothing to decode).
 * Kept short and quiet: they confirm a press, they shouldn't be noticed.
 */
export type Sound = 'move' | 'select' | 'back' | 'bump' | 'logon' | 'logoff'

let ctx: AudioContext | null = null
let out: GainNode | null = null
let lastMove = 0
let allowed: () => boolean = () => true

const volume = 0.5

function context(): AudioContext | null {
  if (!ctx) {
    try {
      ctx = new AudioContext({ latencyHint: 'interactive' })
      out = ctx.createGain()
      out.gain.value = volume
      out.connect(ctx.destination)
    } catch {
      return null
    }
  }
  if (ctx.state === 'suspended') void ctx.resume()
  return ctx
}

/** Sounds only play while `when` is true, e.g. not during a video. */
export function soundsWhen(when: () => boolean) {
  allowed = when
}

/** Opens the audio output early so the first sound isn't late. */
export function warmUpSounds() {
  context()
}

/** One soft tone: frequency glide, quick attack, exponential fade. */
function tone(c: AudioContext, at: number, from: number, to: number, length: number, gain: number, type: OscillatorType = 'sine') {
  const osc = c.createOscillator()
  const env = c.createGain()
  osc.type = type
  osc.frequency.setValueAtTime(from, at)
  if (to !== from) osc.frequency.exponentialRampToValueAtTime(to, at + length)
  env.gain.setValueAtTime(0.0001, at)
  env.gain.exponentialRampToValueAtTime(gain, at + 0.004)
  env.gain.exponentialRampToValueAtTime(0.0001, at + length)
  osc.connect(env).connect(out!)
  osc.start(at)
  osc.stop(at + length + 0.02)
}

export function play(sound: Sound) {
  // Logging on or off always brings the shell to the front, even from a video.
  if (!allowed() && sound !== 'logon' && sound !== 'logoff') return
  const c = context()
  if (!c || !out) return
  const t = c.currentTime + 0.005
  switch (sound) {
    case 'move': {
      // Held arrows repeat quickly; a tick per step is enough.
      const now = performance.now()
      if (now - lastMove < 45) return
      lastMove = now
      tone(c, t, 2100, 1500, 0.035, 0.09)
      break
    }
    case 'select':
      tone(c, t, 880, 880, 0.09, 0.1)
      tone(c, t, 1320, 1320, 0.07, 0.05)
      break
    case 'back':
      tone(c, t, 1180, 760, 0.07, 0.09)
      break
    case 'bump':
      tone(c, t, 190, 150, 0.08, 0.16, 'triangle')
      break
    case 'logon':
      ;[523.25, 659.25, 783.99].forEach((f, i) => tone(c, t + i * 0.07, f, f, 0.32, 0.07))
      break
    case 'logoff':
      ;[783.99, 659.25, 523.25, 392].forEach((f, i) => tone(c, t + i * 0.08, f, f, 0.38, 0.07))
      break
  }
}
