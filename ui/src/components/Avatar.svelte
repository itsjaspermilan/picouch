<script lang="ts">
  import { api, type Profile } from '../lib/api'

  let { profile, size = 200 }: { profile: Pick<Profile, 'id' | 'name' | 'hasImage'>; size?: number } = $props()

  let failed = $state(false)
  // A stable colour per name for profiles without a picture.
  const hue = $derived([...profile.name].reduce((h, c) => (h * 31 + c.charCodeAt(0)) % 360, 7))
</script>

<div class="avatar" style:--size="{size}px" style:--hue={hue}>
  {#if profile.hasImage && !failed}
    <img src={api.avatarUrl(profile.id)} alt="" onerror={() => (failed = true)} />
  {:else}
    <span>{profile.name.slice(0, 1).toUpperCase()}</span>
  {/if}
</div>

<style>
  .avatar {
    width: var(--size);
    height: var(--size);
    border-radius: 50%;
    overflow: hidden;
    display: grid;
    place-items: center;
    background: linear-gradient(140deg, hsl(var(--hue) 70% 55%), hsl(calc(var(--hue) + 40) 65% 35%));
    flex: none;
  }
  img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  span {
    font-size: calc(var(--size) * 0.42);
    font-weight: 700;
    color: rgba(255, 255, 255, 0.92);
  }
</style>
