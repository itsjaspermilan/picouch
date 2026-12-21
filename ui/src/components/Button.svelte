<script lang="ts">
  import { focusable } from '../lib/focus'

  let {
    label,
    onselect,
    variant = 'secondary',
    autofocus = false,
    disabled = false,
  }: {
    label: string
    onselect: () => void
    variant?: 'primary' | 'secondary' | 'quiet'
    autofocus?: boolean
    disabled?: boolean
  } = $props()
</script>

<button class={[variant, { disabled }]} {@attach focusable({ onSelect: onselect, autofocus, disabled })}>
  {label}
</button>

<style>
  button {
    font: inherit;
    font-weight: 600;
    color: var(--text);
    background: var(--surface);
    border: 0;
    border-radius: 999px;
    padding: 16px 40px;
    transition:
      transform 160ms var(--ease),
      background 160ms var(--ease),
      color 160ms var(--ease),
      box-shadow 160ms var(--ease);
  }
  .quiet {
    background: transparent;
    color: var(--text-dim);
  }
  button:global([data-focused]) {
    transform: scale(1.06);
    background: var(--text);
    color: var(--bg);
    box-shadow: 0 12px 32px rgba(0, 0, 0, 0.45);
  }
  .primary:global([data-focused]) {
    background: var(--accent);
    color: var(--accent-text);
  }
  .disabled {
    opacity: 0.4;
  }
</style>
