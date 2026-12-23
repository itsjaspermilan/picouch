<script lang="ts">
  import { fade } from 'svelte/transition'
  import { onKey } from '../lib/input'
  import { updates } from '../lib/updates.svelte'

  const progress = $derived(updates.state.progress)
  const percent = $derived(Math.max(0, Math.min(100, progress?.percent ?? 0)))
  const restarting = $derived(progress?.phase === 'restarting')

  const status = $derived.by(() => {
    switch (progress?.phase) {
      case 'downloading':
        return 'Downloading updates'
      case 'installing':
        return progress.detail ? `Installing ${progress.detail}` : 'Installing updates'
      case 'restarting':
        return 'Restarting. Back in a minute.'
      default:
        return 'Getting ready'
    }
  })

  // The ring: r = 120, so the circumference is 2πr.
  const C = 2 * Math.PI * 120

  // Nothing else may happen while the system changes underneath; after a
  // failure, OK or Back puts the message away.
  $effect(() =>
    onKey((key) => {
      if (updates.failed && (key === 'select' || key === 'back' || key === 'home')) updates.dismiss()
      return true
    }),
  )
</script>

<div class="overlay" transition:fade={{ duration: 400 }}>
  {#if updates.failed}
    <div class="body">
      <div class="badge">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M11 7h2v7h-2zm0 9h2v2h-2zM12 2 1 21h22z" /></svg>
      </div>
      <h1>The update didn't finish</h1>
      <p>{progress?.detail || 'Something went wrong.'} PiCouch keeps working as before; you can try again later from Settings.</p>
      <p class="key">Press OK to go back</p>
    </div>
  {:else}
    <div class="body">
      <div class={['ring', { restarting, waiting: !progress || progress.phase === 'checking' }]}>
        <svg viewBox="0 0 280 280" aria-hidden="true">
          <circle class="track" cx="140" cy="140" r="120" />
          <circle
            class="fill"
            cx="140"
            cy="140"
            r="120"
            stroke-dasharray={C}
            stroke-dashoffset={C * (1 - percent / 100)}
          />
        </svg>
        <span class="pct">
          {#if restarting}
            <svg class="power" viewBox="0 0 24 24" aria-hidden="true"
              ><path d="M13 3h-2v10h2zm4.83 2.17-1.42 1.42A6.92 6.92 0 0 1 19 12a7 7 0 1 1-11.42-5.42L6.17 5.17A8.93 8.93 0 0 0 3 12a9 9 0 0 0 18 0c0-2.74-1.23-5.18-3.17-6.83" /></svg
            >
          {:else}
            <span>{Math.round(percent)}<small>%</small></span>
          {/if}
        </span>
      </div>
      <h1>Updating Pi<span>Couch</span></h1>
      {#key status}
        <p class="status" in:fade={{ duration: 250 }}>{status}</p>
      {/key}
      <p class="hint">Leave the TV on. PiCouch restarts by itself when it's done.</p>
    </div>
  {/if}
</div>

<style>
  .overlay {
    position: fixed;
    inset: 0;
    z-index: 100;
    display: grid;
    place-items: center;
    background:
      radial-gradient(1200px 700px at 50% 120%, color-mix(in srgb, var(--accent) 18%, transparent), transparent 70%),
      color-mix(in srgb, var(--bg) 97%, transparent);
    backdrop-filter: blur(30px);
  }
  .body {
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    max-width: 1100px;
  }
  .ring {
    position: relative;
    width: 280px;
    height: 280px;
    margin-bottom: 56px;
    border-radius: 50%;
    box-shadow: 0 0 90px color-mix(in srgb, var(--accent) 22%, transparent);
  }
  .ring svg {
    width: 100%;
    height: 100%;
    transform: rotate(-90deg);
  }
  circle {
    fill: none;
    stroke-width: 14;
  }
  .track {
    stroke: var(--surface-strong);
  }
  .fill {
    stroke: var(--accent);
    stroke-linecap: round;
    transition: stroke-dashoffset 900ms var(--ease);
  }
  /* Before apt reports progress, a short arc circles instead of sitting at 0%. */
  .waiting svg {
    animation: spin 1.4s linear infinite;
  }
  .waiting .fill {
    stroke-dashoffset: 620;
  }
  .restarting {
    animation: breathe 2.4s var(--ease) infinite;
  }
  .pct {
    position: absolute;
    inset: 0;
    display: grid;
    place-items: center;
    font-family: var(--mono);
    font-size: 64px;
    font-weight: 600;
  }
  .pct small {
    font-size: 32px;
    color: var(--text-dim);
  }
  .waiting .pct {
    opacity: 0;
  }
  .ring .power {
    width: 96px;
    height: 96px;
    transform: none;
    fill: var(--accent);
  }
  h1 {
    font-size: 64px;
    font-weight: 800;
    letter-spacing: -1px;
  }
  h1 span {
    color: var(--accent);
  }
  .status {
    margin-top: 20px;
    height: 44px;
    font-size: 34px;
    font-weight: 600;
  }
  .hint,
  .body p:not(.status, .key) {
    margin-top: 28px;
    font-size: 26px;
    color: var(--text-dim);
    line-height: 1.4;
  }
  .key {
    margin-top: 48px;
    font-family: var(--mono);
    font-size: 22px;
    letter-spacing: 2px;
    text-transform: uppercase;
    color: var(--text-dim);
  }
  .badge {
    width: 140px;
    height: 140px;
    border-radius: 50%;
    display: grid;
    place-items: center;
    margin-bottom: 48px;
    background: color-mix(in srgb, #ff6b6b 18%, transparent);
  }
  .badge svg {
    width: 72px;
    height: 72px;
    fill: #ff6b6b;
  }
  @keyframes spin {
    to {
      transform: rotate(270deg);
    }
  }
  @keyframes breathe {
    50% {
      scale: 1.06;
      opacity: 0.75;
    }
  }
</style>
