import type { Attachment } from 'svelte/attachments'

const ease = 'cubic-bezier(0.2, 0.8, 0.2, 1)'

export function reducedMotion(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches
}

/**
 * Items added to the container after it's on screen (a row that finished
 * loading, the next season's episodes) rise and fade in one after another.
 * Uses the `translate` property, so it never fights focus transforms.
 */
export const cascade: Attachment<HTMLElement> = (el) => {
  if (typeof MutationObserver === 'undefined') return
  const mo = new MutationObserver((records) => {
    if (reducedMotion()) return
    let i = 0
    for (const r of records) {
      for (const n of r.addedNodes) {
        if (!(n instanceof HTMLElement) || n.classList.contains('ghost')) continue
        // Only the first screenful is worth animating.
        if (i >= 12) return
        n.animate(
          [
            { opacity: 0, translate: '0 24px' },
            { opacity: 1, translate: '0 0' },
          ],
          { duration: 420, delay: i++ * 40, easing: ease, fill: 'backwards' },
        )
      }
    }
  })
  mo.observe(el, { childList: true })
  return () => mo.disconnect()
}

/** A quick squeeze, so OK feels like pressing a real button. */
export function press(el: HTMLElement) {
  if (reducedMotion() || typeof el.animate !== 'function') return
  el.animate([{ scale: '1' }, { scale: '0.94' }, { scale: '1' }], { duration: 220, easing: ease })
}
