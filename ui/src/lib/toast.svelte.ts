/** A richer toast, e.g. "Dune is ready to watch". */
export interface ToastCard {
  title: string
  message?: string
  image?: string
}

class Toasts {
  message = $state<string | null>(null)
  card = $state<ToastCard | null>(null)
  private timer: ReturnType<typeof setTimeout> | undefined

  show(message: string, ms = 3200) {
    this.card = null
    this.message = message
    this.arm(ms)
  }

  showCard(card: ToastCard, ms = 7000) {
    this.message = null
    this.card = card
    this.arm(ms)
  }

  private arm(ms: number) {
    clearTimeout(this.timer)
    this.timer = setTimeout(() => {
      this.message = null
      this.card = null
    }, ms)
  }
}

export const toast = new Toasts()
