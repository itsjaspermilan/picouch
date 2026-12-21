<script lang="ts">
  import { toast } from '../lib/toast.svelte'
</script>

{#if toast.message}
  <div class="toast" role="status">{toast.message}</div>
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
  @keyframes toast-in {
    from {
      opacity: 0;
      transform: translate(-50%, 16px);
    }
  }
</style>
