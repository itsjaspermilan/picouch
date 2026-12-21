<script lang="ts">
  import { img, type Person } from '../lib/api'
  import { focusable } from '../lib/focus'

  let { person, onselect }: { person: Person; onselect: (p: Person) => void } = $props()
  let failed = $state(false)
  const initials = $derived(
    person.name
      .split(/\s+/)
      .map((w) => w[0])
      .slice(0, 2)
      .join(''),
  )
</script>

<button class="person" {@attach focusable({ onSelect: () => onselect(person) })}>
  <div class="photo">
    {#if person.image && !failed}
      <img src={img(person.image, 180)} alt="" loading="lazy" onerror={() => (failed = true)} />
    {:else}
      <span>{initials}</span>
    {/if}
  </div>
  <span class="name">{person.name}</span>
  {#if person.role}<span class="role">{person.role}</span>{:else if person.type === 'Director'}<span class="role"
      >Director</span
    >{/if}
</button>

<style>
  .person {
    flex: none;
    width: 180px;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 6px;
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font: inherit;
    text-align: center;
    scroll-snap-align: start;
  }
  .photo {
    width: 160px;
    height: 160px;
    border-radius: 50%;
    overflow: hidden;
    background: var(--surface);
    display: grid;
    place-items: center;
    margin-bottom: 10px;
    transition:
      transform 220ms var(--ease),
      box-shadow 220ms var(--ease);
  }
  .photo span {
    font-size: 48px;
    font-weight: 700;
    color: var(--text-dim);
  }
  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .person:global([data-focused]) .photo {
    transform: scale(1.1);
    box-shadow: 0 0 0 4px var(--accent);
  }
  .name {
    font-size: 20px;
    font-weight: 600;
  }
  .role {
    font-size: 17px;
    color: var(--text-dim);
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
</style>
