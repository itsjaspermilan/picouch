import { music, type Item } from './api'
import { nav } from './nav.svelte'
import { toast } from './toast.svelte'
import Album from '../screens/Album.svelte'
import Artist from '../screens/Artist.svelte'
import Detail from '../screens/Detail.svelte'
import NowPlaying from '../screens/NowPlaying.svelte'
import Player from '../screens/Player.svelte'

/** Opens the page for an item. Seasons and episodes open their show, scrolled to them. */
export function openItem(item: Item) {
  if (item.type === 'Episode' && item.seriesId) {
    return nav.push(Detail, { id: item.seriesId, episodeId: item.id, seasonId: item.seasonId })
  }
  if (item.type === 'Season' && item.seriesId) {
    return nav.push(Detail, { id: item.seriesId, seasonId: item.id })
  }
  if (item.type === 'MusicAlbum') return nav.push(Album, { item })
  if (item.type === 'MusicArtist') return nav.push(Artist, { item })
  // A song plays its album from there.
  if (item.type === 'Audio') return playMusic({ id: item.id })
  nav.push(Detail, { id: item.id })
}

/** Plays an item, resuming where this profile left off unless fromStart. */
export function play(item: Item, opts: { fromStart?: boolean } = {}) {
  nav.push(Player, { item, fromStart: opts.fromStart ?? false })
}

/** Starts music and shows Now Playing; the music carries on behind the shell. */
export async function playMusic(opts: { id?: string; startId?: string; shuffle?: boolean }) {
  try {
    await music.play(opts)
    openNowPlaying()
  } catch (e) {
    toast.show((e as Error).message)
  }
}

export function openNowPlaying() {
  if (nav.stack.at(-1)?.component !== NowPlaying) nav.push(NowPlaying)
}
