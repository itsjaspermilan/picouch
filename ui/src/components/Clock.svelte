<script lang="ts">
  import { onMount } from 'svelte'

  let now = $state(new Date())
  onMount(() => {
    const t = setInterval(() => (now = new Date()), 1000)
    return () => clearInterval(t)
  })
  const time = $derived(now.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }))
</script>

<span class="clock">{time}</span>

<style>
  .clock {
    font-family: var(--mono);
    font-size: 26px;
    color: var(--text-dim);
  }
</style>
