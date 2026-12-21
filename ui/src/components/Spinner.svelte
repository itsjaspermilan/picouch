<span class="spinner" aria-label="Loading"></span>

<style>
  .spinner {
    display: inline-block;
    width: 28px;
    height: 28px;
    border-radius: 50%;
    border: 3px solid var(--surface-strong);
    border-top-color: var(--accent);
    animation: spin 0.9s linear infinite;
    vertical-align: middle;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
