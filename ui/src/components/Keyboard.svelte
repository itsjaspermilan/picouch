<script lang="ts">
  import { onMount } from 'svelte'
  import { focusable } from '../lib/focus'

  let {
    value = $bindable(''),
    mode = 'text',
    submitLabel = 'Done',
    onsubmit,
    compact = false,
  }: {
    value?: string
    mode?: 'text' | 'url' | 'password'
    submitLabel?: string
    /** Without onsubmit there is no submit key (e.g. live search). */
    onsubmit?: () => void
    compact?: boolean
  } = $props()

  let root: HTMLElement

  type KeyDef = { label: string; insert?: string; action?: 'shift' | 'symbols' | 'delete' | 'submit'; wide?: number }

  let shift = $state(false)
  let symbols = $state(false)

  const letters = ['qwertyuiop', 'asdfghjkl', 'zxcvbnm']
  const symbolRows = ['1234567890', '-/:;()$&@"', ".,?!'_%+="]

  const rows = $derived.by((): KeyDef[][] => {
    const src = symbols ? symbolRows : letters
    const toKeys = (s: string) =>
      [...s].map((c) => {
        const ch = shift && !symbols ? c.toUpperCase() : c
        return { label: ch, insert: ch }
      })
    const urlKeys: KeyDef[] = [
      { label: ':', insert: ':' },
      { label: '/', insert: '/' },
      { label: '.', insert: '.' },
    ]
    return [
      toKeys(src[0]),
      toKeys(src[1]),
      ...(symbols && mode === 'password' ? [toKeys('*^~`|\\[]{}<>')] : []),
      [
        symbols ? { label: '#', insert: '#' } : { label: '⇧', action: 'shift' },
        ...toKeys(src[2]),
        { label: '⌫', action: 'delete' },
      ],
      [
        { label: symbols ? 'abc' : '123', action: 'symbols', wide: 2 },
        ...(mode === 'url' ? urlKeys : []),
        { label: 'space', insert: ' ', wide: (mode === 'url' ? 3 : 5) + (onsubmit ? 0 : 3) },
        ...(onsubmit ? [{ label: submitLabel, action: 'submit', wide: 3 } as KeyDef] : []),
      ],
    ]
  })

  function press(k: KeyDef) {
    if (k.insert) {
      value += k.insert
      // One-shot shift, like a phone keyboard.
      if (shift) shift = false
    } else if (k.action === 'delete') value = value.slice(0, -1)
    else if (k.action === 'shift') shift = !shift
    else if (k.action === 'symbols') symbols = !symbols
    else if (k.action === 'submit') onsubmit?.()
  }

  // Typing on a physical keyboard works too.
  onMount(() => {
    const onKeydown = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.altKey || e.metaKey || root.closest('[inert]')) return
      // Space and Enter stay "OK" so a keyboard can drive the on-screen keys like a remote.
      if (e.key.length === 1 && e.key !== ' ') value += e.key
      else if (e.key === 'Backspace') value = value.slice(0, -1)
      else return
      e.preventDefault()
    }
    window.addEventListener('keydown', onKeydown, true)
    return () => window.removeEventListener('keydown', onKeydown, true)
  })

  const display = $derived(mode === 'password' ? '•'.repeat(value.length) : value)
</script>

<div class={["keyboard", { compact }]} bind:this={root}>
  <div class={['field', { password: mode === 'password' }]}>
    <span>{display}</span><i class="caret"></i>
  </div>
  {#each rows as row, r (r)}
    <div class="row" data-focus-group data-focus-fresh>
      {#each row as k, c (c)}
        <button
          class={{ action: !!k.action, submit: k.action === 'submit', on: k.action === 'shift' && shift }}
          style:flex={k.wide ?? 1}
          {@attach focusable({ onSelect: () => press(k), autofocus: r === 0 && k.label.toLowerCase() === 'q' })}
        >
          {k.label}
        </button>
      {/each}
    </div>
  {/each}
</div>

<style>
  .keyboard {
    display: flex;
    flex-direction: column;
    gap: 12px;
    width: 1040px;
  }
  .compact {
    width: 640px;
    gap: 10px;
  }
  .compact .row {
    gap: 10px;
  }
  .compact button {
    height: 60px;
    font-size: 24px;
    border-radius: 12px;
  }
  .compact .field {
    height: 72px;
    font-size: 32px;
    margin-bottom: 12px;
  }
  .field {
    height: 84px;
    border-radius: var(--radius);
    background: var(--surface);
    display: flex;
    align-items: center;
    padding: 0 28px;
    font-size: 36px;
    margin-bottom: 20px;
    white-space: pre;
    overflow: hidden;
  }
  .field.password span {
    letter-spacing: 6px;
  }
  .caret {
    width: 3px;
    height: 44px;
    margin-left: 2px;
    background: var(--accent);
    animation: blink 1s steps(1) infinite;
  }
  @keyframes blink {
    50% {
      opacity: 0;
    }
  }
  .row {
    display: flex;
    gap: 12px;
  }
  button {
    flex: 1;
    height: 72px;
    font: inherit;
    font-size: 28px;
    color: var(--text);
    background: var(--surface);
    border: 0;
    border-radius: 14px;
    transition:
      transform 120ms var(--ease),
      background 120ms var(--ease),
      color 120ms var(--ease);
  }
  .action {
    color: var(--text-dim);
    font-size: 24px;
  }
  .on {
    color: var(--accent);
  }
  .submit {
    color: var(--accent);
    font-weight: 600;
  }
  button:global([data-focused]) {
    background: var(--text);
    color: var(--bg);
    transform: scale(1.08);
  }
  .submit:global([data-focused]) {
    background: var(--accent);
    color: var(--accent-text);
  }
</style>
