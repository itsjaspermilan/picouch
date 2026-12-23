<script lang="ts">
  import { img, type LiveChannel } from '../lib/api'
  import { focusable } from '../lib/focus'

  /** A channel and what's on it now, for the "On now" row. */
  let {
    channel,
    now,
    onselect,
    onfocus,
  }: { channel: LiveChannel; now: number; onselect: () => void; onfocus?: () => void } = $props()

  const program = $derived(channel.programs.find((p) => Date.parse(p.end) > now))
  const progress = $derived.by(() => {
    if (!program) return 0
    const start = Date.parse(program.start)
    return Math.min(1, Math.max(0, (now - start) / (Date.parse(program.end) - start)))
  })
  let failed = $state(false)
</script>

<button class="card" data-id={channel.id} {@attach focusable({ onSelect: onselect, onFocus: onfocus })}>
  <div class="art">
    {#if channel.logo && !failed}
      <img src={img(channel.logo, 320)} alt={channel.name} loading="lazy" decoding="async" onerror={() => (failed = true)} />
    {:else}
      <span class="fallback">{channel.name}</span>
    {/if}
    <span class="live">LIVE</span>
    {#if progress}
      <span class="progress"><span style:width="{progress * 100}%"></span></span>
    {/if}
  </div>
  <div class="label">
    <span class="title">{program?.title ?? channel.name}</span>
    <span class="sub"><span class="num">{channel.number ?? ''}</span> {channel.name}</span>
  </div>
</button>

<style>
  .card {
    flex: none;
    width: 340px;
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    text-align: left;
    scroll-snap-align: start;
  }
  .art {
    position: relative;
    aspect-ratio: 16 / 9;
    border-radius: var(--radius);
    overflow: hidden;
    display: grid;
    place-items: center;
    background:
      radial-gradient(circle at 50% 40%, rgba(255, 255, 255, 0.1), transparent 70%),
      linear-gradient(135deg, #1c212b, #12151c);
    box-shadow: 0 6px 18px rgba(0, 0, 0, 0.25);
    transition:
      transform 220ms var(--ease),
      box-shadow 220ms var(--ease);
  }
  img {
    max-width: 70%;
    max-height: 46%;
    object-fit: contain;
    filter: drop-shadow(0 4px 16px rgba(0, 0, 0, 0.5));
  }
  .fallback {
    padding: 20px;
    text-align: center;
    font-size: 26px;
    font-weight: 700;
    color: var(--text-dim);
  }
  .live {
    position: absolute;
    top: 12px;
    left: 12px;
    padding: 3px 9px;
    border-radius: 6px;
    background: #e5484d;
    color: #fff;
    font-size: 15px;
    font-weight: 800;
    letter-spacing: 1px;
  }
  .progress {
    position: absolute;
    left: 16px;
    right: 16px;
    bottom: 14px;
    height: 6px;
    border-radius: 3px;
    background: rgba(255, 255, 255, 0.2);
    overflow: hidden;
  }
  .progress span {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .card:global([data-focused]) .art {
    transform: scale(1.08) translateY(-6px);
    box-shadow:
      0 0 0 4px var(--accent),
      0 24px 48px rgba(0, 0, 0, 0.55);
  }
  .label {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-top: 18px;
  }
  .title {
    font-size: 22px;
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .sub {
    font-size: 19px;
    color: var(--text-dim);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .num {
    font-family: var(--mono);
  }
</style>
