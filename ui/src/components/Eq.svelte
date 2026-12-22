<script lang="ts">
  /** Little bouncing bars that mark what's playing; they rest while paused. */
  let { playing = true, size = 22 }: { playing?: boolean; size?: number } = $props()
</script>

<span class={['eq', { playing }]} style:--s="{size}px" aria-hidden="true"><i></i><i></i><i></i></span>

<style>
  .eq {
    display: inline-flex;
    align-items: flex-end;
    gap: calc(var(--s) * 0.14);
    width: var(--s);
    height: var(--s);
    flex: none;
  }
  i {
    flex: 1;
    height: 30%;
    border-radius: 2px;
    background: currentColor;
    transition: height 300ms var(--ease);
  }
  .playing i {
    animation: bounce 900ms ease-in-out infinite alternate;
  }
  .playing i:nth-child(2) {
    animation-duration: 700ms;
    animation-delay: -300ms;
  }
  .playing i:nth-child(3) {
    animation-duration: 1100ms;
    animation-delay: -500ms;
  }
  @keyframes bounce {
    from {
      height: 25%;
    }
    to {
      height: 100%;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .playing i {
      animation: none;
      height: 70%;
    }
  }
</style>
