<script lang="ts">
  import { toast } from '../lib/toast.svelte'
</script>

{#if toast.message}
  <div class="toast" role="status">{toast.message}</div>
{:else if toast.card}
  <div class="card" role="status">
    {#if toast.card.image}<img src={toast.card.image} alt="" onerror={(e) => ((e.currentTarget as HTMLElement).style.display = 'none')} />{/if}
    <div class="text">
      <strong>{toast.card.title}</strong>
      {#if toast.card.message}<span>{toast.card.message}</span>{/if}
    </div>
  </div>
{/if}

<style>
  .toast {
    position: fixed;
    left: 50%;
    bottom: 72px;
    transform: translateX(-50%);
    padding: 20px 36px;
    border-radius: 999px;
    background: var(--glass);
    backdrop-filter: blur(24px);
    font-size: 24px;
    font-weight: 600;
    box-shadow: 0 16px 40px rgba(0, 0, 0, 0.4);
    animation: toast-in 240ms var(--ease);
    z-index: 100;
  }
  .card {
    position: fixed;
    top: calc(var(--safe-y) + 96px);
    right: var(--safe-x);
    display: flex;
    align-items: center;
    gap: 24px;
    width: 640px;
    padding: 16px 28px 16px 16px;
    border-radius: var(--radius);
    background: var(--glass);
    backdrop-filter: blur(24px);
    box-shadow:
      inset 4px 0 0 var(--accent),
      0 20px 50px rgba(0, 0, 0, 0.5);
    animation: card-in 360ms var(--ease);
    z-index: 100;
  }
  .card img {
    width: 200px;
    aspect-ratio: 16 / 9;
    object-fit: cover;
    border-radius: 12px;
    flex: none;
  }
  .text {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }
  .text strong {
    font-size: 26px;
    font-weight: 700;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .text span {
    font-size: 20px;
    color: var(--accent);
    font-family: var(--mono);
  }
  @keyframes card-in {
    from {
      opacity: 0;
      transform: translateX(40px);
    }
  }
  @keyframes toast-in {
    from {
      opacity: 0;
      transform: translate(-50%, 16px);
    }
  }
</style>
