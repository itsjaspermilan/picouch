<script lang="ts">
  import { onMount } from 'svelte'
  import { onEvent } from '../lib/input'

  // After the TV wakes it takes a few seconds before it passes its remote on
  // to PiCouch; this pill says when presses will start working.
  let shown = $state<'waking' | 'ready' | null>(null)
  let timer: ReturnType<typeof setTimeout> | undefined

  function update(remote: string | undefined) {
    clearTimeout(timer)
    if (remote === 'waking') {
      shown = 'waking'
    } else if (remote === 'ready' && shown === 'waking') {
      shown = 'ready'
      timer = setTimeout(() => (shown = null), 1800)
    } else if (remote !== 'ready') {
      shown = null
    }
  }

  onMount(() => {
    const off = onEvent('cec', (s: { remote?: string }) => update(s.remote))
    return () => {
      off()
      clearTimeout(timer)
    }
  })
</script>

{#if shown}
  <div class={['pill', shown]} role="status">
    <span class="dot"></span>
    {shown === 'waking' ? 'Connecting to the TV remote…' : 'Remote ready'}
  </div>
{/if}

<style>
  .pill {
    position: fixed;
    left: var(--safe-x);
    bottom: var(--safe-y);
    display: flex;
    align-items: center;
    gap: 14px;
    padding: 12px 24px 12px 18px;
    border-radius: 999px;
    background: var(--glass);
    backdrop-filter: blur(24px);
    font-size: 20px;
    font-weight: 600;
    box-shadow: 0 12px 32px rgba(0, 0, 0, 0.4);
    animation: pill-in 240ms var(--ease);
    z-index: 110;
  }
  .dot {
    width: 12px;
    height: 12px;
    border-radius: 50%;
    background: var(--accent);
  }
  .waking .dot {
    animation: pulse 1s ease-in-out infinite;
  }
  .ready .dot {
    background: #4ade80;
  }
  @keyframes pulse {
    50% {
      opacity: 0.25;
      transform: scale(0.7);
    }
  }
  @keyframes pill-in {
    from {
      opacity: 0;
      transform: translateY(12px);
    }
  }
</style>
