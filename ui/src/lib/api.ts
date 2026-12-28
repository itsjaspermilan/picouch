export interface Server {
  id: string
  name: string
  url: string
}

export interface Profile {
  id: string
  name: string
  hasImage: boolean
  signedIn: boolean
  /** Theme colour (#rrggbb); missing means the default amber. */
  accent?: string
}

/** Device-wide preferences, shared by every profile, plus the active profile's track choices. */
export interface Settings {
  /** Play every video and song at the same loudness (measured once per video). */
  levelVolume: boolean
  /** Soften loud scenes and lift quiet ones in videos. */
  nightMode: boolean
  /** "small", "" (normal), "large" or "larger"; picked in the player's Subtitles panel. */
  subtitleSize: string
  /** Whether the active profile's videos play in the language they were made in when they have it. */
  originalAudio: boolean
  /** The active profile's audio language (ISO 639-2, e.g. "eng"), used when the original isn't there. */
  audioLanguage: string
  /** Whether the active profile's videos start with subtitles in subtitleLanguage. */
  subtitles: boolean
  subtitleLanguage: string
}

export interface Status {
  version: string
  hostname: string
  server: Server | null
  activeProfile: Profile | null
}

export interface YouTubeState {
  running: boolean
  visible: boolean
  loading: boolean
  profile?: string
  /** Profiles signed in to YouTube. */
  signedIn?: string[]
}

export interface WifiNetwork {
  ssid: string
  signal: number
  connected: boolean
  secured: boolean
}

export interface UpdateProgress {
  phase: 'checking' | 'downloading' | 'installing' | 'restarting' | 'failed'
  percent: number
  /** The package being installed, or why it failed. */
  detail?: string
}

export interface Updates {
  /** False when this PiCouch can't install updates itself (e.g. development). */
  supported: boolean
  count: number
  security: number
  /** Updates are installed but need a restart to take effect. */
  restartNeeded: boolean
  checkedAt?: string
  progress?: UpdateProgress
}

export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message)
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new ApiError(0, "Can't reach PiCouch")
  }
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new ApiError(res.status, data.error ?? `Something went wrong (${res.status})`)
  return data as T
}

// Response cache: screens render the last known data straight away (peek) and
// refresh it in the background, so moving around never shows a spinner twice.

interface Cached {
  text: string
  at: number
}

const cache = new Map<string, Cached>()
const inflight = new Map<string, Promise<string>>()
const cacheLimit = 300
/** A just-fetched (e.g. prefetched) response is reused instead of asking again. */
const freshFor = 10_000

async function fetchText(path: string): Promise<string> {
  let res: Response
  try {
    res = await fetch(path)
  } catch {
    throw new ApiError(0, "Can't reach PiCouch")
  }
  const text = await res.text()
  if (!res.ok) {
    let message = `Something went wrong (${res.status})`
    try {
      message = JSON.parse(text).error ?? message
    } catch {
      // Not JSON; keep the generic message.
    }
    throw new ApiError(res.status, message)
  }
  return text
}

function cachedGet(path: string): Promise<string> {
  const hit = cache.get(path)
  if (hit && Date.now() - hit.at < freshFor) return Promise.resolve(hit.text)
  let pending = inflight.get(path)
  if (!pending) {
    pending = fetchText(path)
      .then((text) => {
        cache.delete(path)
        cache.set(path, { text, at: Date.now() })
        if (cache.size > cacheLimit) cache.delete(cache.keys().next().value!)
        return text
      })
      .finally(() => inflight.delete(path))
    inflight.set(path, pending)
  }
  return pending
}

export interface Endpoint<A extends unknown[], T> {
  (...args: A): Promise<T>
  /** The last response for these arguments, however old, or undefined. */
  peek(...args: A): T | undefined
}

/** A cached GET endpoint. Every call returns a private copy, so screens may change what they get. */
function cached<A extends unknown[], R, T = R>(path: (...args: A) => string, map?: (raw: R) => T): Endpoint<A, T> {
  const parse = (text: string) => {
    const raw = JSON.parse(text) as R
    return map ? map(raw) : (raw as unknown as T)
  }
  const fn = async (...args: A) => parse(await cachedGet(path(...args)))
  fn.peek = (...args: A) => {
    const hit = cache.get(path(...args))
    return hit ? parse(hit.text) : undefined
  }
  return fn
}

/** Something changed (watched, requested, playback ended): refetch everything next time, but keep showing it meanwhile. */
export function markStale() {
  for (const entry of cache.values()) entry.at = 0
}

/** Forget everything, e.g. when another profile takes over. */
export function clearCache() {
  cache.clear()
}

/** `current` if `fresh` holds the same data, so unchanged refreshes don't re-render. */
export function keep<T>(current: T, fresh: T): T {
  return JSON.stringify(current) === JSON.stringify(fresh) ? current : fresh
}

export const api = {
  status: () => request<Status>('GET', '/api/status'),
  youtube: () => request<YouTubeState>('GET', '/api/youtube'),
  openYouTube: () => request<YouTubeState>('POST', '/api/youtube/open'),
  signOutYouTube: () => request<void>('DELETE', '/api/youtube/account'),
  discover: () => request<Server[]>('GET', '/api/setup/discover'),
  setServer: (address: string) => request<Server>('POST', '/api/setup/server', { address }),
  forgetServer: () => request<void>('DELETE', '/api/setup/server'),
  profiles: () => request<Profile[]>('GET', '/api/profiles'),
  avatarUrl: (id: string) => `/api/profiles/${id}/avatar`,
  passwordLogin: (id: string, password: string) =>
    request<Profile>('POST', `/api/profiles/${id}/password`, { password }),
  activate: (id: string) => {
    clearCache()
    return request<Profile>('POST', `/api/profiles/${id}/activate`)
  },
  signOut: (id: string) => request<void>('POST', `/api/profiles/${id}/signout`),
  settings: () => request<Settings>('GET', '/api/settings'),
  wifi: () => request<WifiNetwork[]>('GET', '/api/system/wifi'),
  connectWifi: (ssid: string, password: string) => request<void>('POST', '/api/system/wifi', { ssid, password }),
  updates: () => request<Updates>('GET', '/api/system/updates'),
  installUpdates: () => request<Updates>('POST', '/api/system/updates'),
  setSettings: (changes: Partial<Settings>) => request<Settings>('PUT', '/api/settings', changes),
  /** Saves a profile's theme colour; '' goes back to the default. */
  setAccent: (id: string, accent: string) => request<void>('PUT', `/api/profiles/${id}/accent`, { accent }),
  startQuickConnect: () => request<{ id: string; code: string }>('POST', '/api/quickconnect'),
  /** Resolves to the signed-in profile, or null while still waiting. */
  pollQuickConnect: async (id: string) => {
    const res = await request<Profile | { state: 'pending' }>('GET', `/api/quickconnect/${id}`)
    return 'state' in res ? null : res
  },
}

export interface Images {
  poster?: string
  thumb?: string
  backdrop?: string
  logo?: string
}

export interface Item {
  id: string
  type: 'Movie' | 'Series' | 'Season' | 'Episode' | string
  name: string
  seriesId?: string
  seriesName?: string
  seasonId?: string
  season?: number
  episode?: number
  episodeEnd?: number
  year?: number
  premiere?: string
  endYear?: number
  status?: string
  overview?: string
  tagline?: string
  genres?: string[]
  rating?: string
  score?: number
  critics?: number
  runtime?: number
  childCount?: number
  unplayed?: number
  played: boolean
  favorite: boolean
  progress?: number
  position?: number
  /** Music: the performing artist, album and place on the album. */
  artist?: string
  artistId?: string
  album?: string
  albumId?: string
  track?: number
  disc?: number
  /** Live TV: the channel and what's on it, for a programme shown like an item. */
  live?: { channel: string; start: string; end: string }
  images: Images
}

export interface Person {
  id: string
  name: string
  role?: string
  type: string
  image?: string
}

export interface ItemDetail extends Item {
  people?: Person[]
  studios?: string[]
  media?: { video?: string; audio?: string[]; subtitles?: string[] }
  trailers?: string[]
}

export interface HomeRow {
  id: string
  title: string
  style: 'landscape' | 'poster'
  items: Item[]
}

export interface Page {
  items: Item[]
  total: number
}

export type BrowseKind = 'movies' | 'shows' | 'albums' | 'artists'
export type BrowseSort = 'added' | 'name' | 'year' | 'rating' | 'recent'

export interface BrowseOptions {
  sort?: BrowseSort
  start?: number
  limit?: number
  unwatched?: boolean
}

export const library = {
  home: cached<[], HomeRow[]>(() => '/api/home'),
  browse: cached<[BrowseKind, BrowseOptions?], Page>((kind, opts = {}) => {
    const q = new URLSearchParams()
    if (opts.sort) q.set('sort', opts.sort)
    if (opts.start) q.set('start', String(opts.start))
    if (opts.limit) q.set('limit', String(opts.limit))
    if (opts.unwatched) q.set('unwatched', '1')
    return `/api/browse/${kind}?${q}`
  }),
  search: cached<[string], Page>((term) => `/api/search?q=${encodeURIComponent(term)}`),
  item: cached<[string], ItemDetail>((id) => `/api/items/${id}`),
  seasons: cached<[string], Item[]>((id) => `/api/items/${id}/seasons`),
  episodes: cached<[string, string?], Item[]>(
    (id, seasonId) => `/api/items/${id}/episodes${seasonId ? `?season=${seasonId}` : ''}`,
  ),
  nextUp: cached<[string], { item: Item | null }, Item | null>((id) => `/api/items/${id}/nextup`, (r) => r.item),
  personItems: cached<[string], Page>((id) => `/api/people/${id}/items`),
  similar: cached<[string], Item[]>((id) => `/api/items/${id}/similar`),
  setPlayed: async (id: string, played: boolean) => {
    await request<void>('PUT', `/api/items/${id}/played`, { played })
    markStale()
  },
  setFavorite: async (id: string, favorite: boolean) => {
    await request<void>('PUT', `/api/items/${id}/favorite`, { favorite })
    markStale()
  },
}

let prefetchTimer: ReturnType<typeof setTimeout> | undefined

/** Warm the cache for what's likely opened next, once focus rests on it for a moment. */
export function prefetch(load: () => Promise<unknown>) {
  clearTimeout(prefetchTimer)
  prefetchTimer = setTimeout(() => load().catch(() => {}), 350)
}

/** Everything a library page needs to open instantly. */
export function prefetchItem(item: Item) {
  prefetch(async () => {
    const id = (item.type === 'Episode' || item.type === 'Season') && item.seriesId ? item.seriesId : item.id
    const detail = await library.item(id)
    if (detail.type === 'Series') {
      const [seasons, next] = await Promise.all([
        library.seasons(id),
        item.type === 'Episode' ? library.item(item.id) : library.nextUp(id),
      ])
      const season = (item.type === 'Season' ? item.id : undefined) ?? next?.seasonId ?? seasons[0]?.id
      if (season) await library.episodes(id, season)
    }
  })
}

export interface PlayerState {
  state: 'idle' | 'loading' | 'playing' | 'paused' | 'error'
  itemId?: string
  title?: string
  type?: string
  /** Live TV: the channel's name; title is then what's on. */
  channel?: string
  position: number
  duration: number
  error?: string
}

export interface LiveProgram {
  id: string
  title: string
  episode?: string
  overview?: string
  /** RFC 3339 */
  start: string
  end: string
  image?: string
}

export interface LiveChannel {
  id: string
  name: string
  number?: string
  logo?: string
  favorite: boolean
  lastPlayed?: string
  programs: LiveProgram[]
}

export interface LiveGuide {
  start: string
  end: string
  channels: LiveChannel[]
}

/** Hours of guide the Live TV tab shows. */
export const guideHours = 4

export const live = {
  /** Channels in number order with `hours` of guide from the current half hour; 0 is just what's on now. */
  guide: cached<[number], LiveGuide>((hours) => `/api/live?hours=${hours}`),
}

/** A channel as an item to play. */
export function channelItem(ch: LiveChannel): Item {
  return { id: ch.id, type: 'TvChannel', name: ch.name, played: false, favorite: ch.favorite, images: { logo: ch.logo } }
}

export const playback = {
  state: () => request<PlayerState>('GET', '/api/player'),
  play: (id: string, fromStart = false) => request<void>('POST', '/api/player/play', { id, fromStart }),
  stop: () => request<void>('POST', '/api/player/stop'),
  key: (key: string) => request<void>('POST', '/api/player/key', { key }),
}

export interface MusicState {
  state: 'idle' | 'loading' | 'playing' | 'paused' | 'error'
  itemId?: string
  title?: string
  artist?: string
  album?: string
  albumId?: string
  image?: string
  position: number
  duration: number
  /** Place in the queue (0-based) and its length. */
  index: number
  count: number
  /** Whether the song is one of the profile's favourites. */
  favorite?: boolean
  /** Changes whenever a new queue starts. */
  queueId: number
  error?: string
}

export interface Track {
  id: string
  name: string
  artist?: string
  album?: string
  albumId?: string
  image?: string
  duration: number
  favorite?: boolean
}

export type MusicCommand = 'play' | 'pause' | 'playpause' | 'next' | 'previous' | 'stop'

/** A song's lyrics; when synced, every line has the time (seconds) it is sung at. */
export interface Lyrics {
  synced: boolean
  lines: { text: string; at?: number }[]
}

export interface MusicPlay {
  id?: string
  startId?: string
  shuffle?: boolean
  favorites?: boolean
}

export const music = {
  state: () => request<MusicState>('GET', '/api/music'),
  queue: () => request<MusicState & { tracks: Track[] }>('GET', '/api/music/queue'),
  /**
   * Plays an album, artist, playlist or song (its album, from that song); no id with shuffle plays
   * everything, and favorites plays the profile's favourite songs.
   */
  play: (opts: MusicPlay) =>
    request<void>('POST', '/api/music/play', {
      id: opts.id ?? '',
      startId: opts.startId ?? '',
      shuffle: !!opts.shuffle,
      favorites: !!opts.favorites,
    }),
  command: (command: MusicCommand) => request<void>('POST', '/api/music/command', { command }),
  seek: (position: number) => request<void>('POST', '/api/music/command', { command: 'seek', position }),
  playIndex: (index: number) => request<void>('POST', '/api/music/command', { command: 'index', index }),
  /** The profile's favourite songs, in the order favourites play. */
  favorites: cached<[], Item[]>(() => '/api/music/favorites'),
  lyrics: cached<[string], Lyrics>((id) => `/api/music/lyrics/${id}`),
  albumTracks: cached<[string], Item[]>((id) => `/api/music/albums/${id}/tracks`),
  artistAlbums: cached<[string], Item[]>((id) => `/api/music/artists/${id}/albums`),
}

/** Sized artwork URL; widths are in design pixels (1920-wide canvas). */
export function img(url: string | undefined, width: number): string | undefined {
  if (!url) return undefined
  if (/^https?:/.test(url)) return url
  return `${url}${url.includes('?') ? '&' : '?'}w=${Math.round(width * Math.min(2, window.devicePixelRatio || 1))}`
}

// Seerr: discovering and requesting titles that aren't in the library yet.

export interface SeerrStatus {
  configured: boolean
  url?: string
  name?: string
  version?: string
  error?: string
  user?: {
    name: string
    requestMovies: boolean
    requestShows: boolean
    autoApproveMovies: boolean
    autoApproveShows: boolean
    partialSeasons: boolean
  }
}

export interface SeerrFound {
  url: string
  name: string
  version: string
}

export type DStatus = '' | 'requested' | 'processing' | 'partial' | 'available'

/** A movie, show or person from Seerr. Images are TMDB paths; see tmdb(). */
export interface DItem {
  key: string
  id: number
  type: 'movie' | 'tv' | 'person'
  title: string
  year?: number
  date?: string
  overview?: string
  poster?: string
  backdrop?: string
  score?: number
  genres?: string[]
  status?: DStatus
  libraryId?: string
  role?: string
  request?: 'pending' | 'approved' | 'declined' | 'failed'
}

export interface DList {
  items: DItem[]
  page: number
  pages: number
}

export type DRowStyle = 'ranked' | 'poster' | 'landscape' | 'tiles' | 'brands'

export interface DRow {
  id: string
  title: string
  style: DRowStyle
  src: string
}

export interface Tile {
  src: string
  title: string
  caption?: string
  image?: string
  logo?: string
  hue: number
}

export interface DSeason {
  number: number
  name: string
  episodes: number
  year?: number
  status?: DStatus
}

export interface DTitle extends DItem {
  tagline?: string
  certification?: string
  runtime?: number
  seasonCount?: number
  showStatus?: string
  company?: string
  credit?: string
  cast?: { id: number; name: string; role?: string; image?: string }[]
  seasons?: DSeason[]
  trailer?: string
  download?: { progress: number; eta?: string }
  requestedBy?: string
  canRequest: boolean
  autoApprove: boolean
  partialSeasons: boolean
}

export interface DPerson {
  id: number
  name: string
  biography?: string
  born?: string
  died?: string
  place?: string
  image?: string
  department?: string
  credits: DItem[]
}

export type DSort = 'popular' | 'top' | 'new'

export const seerr = {
  status: cached<[], SeerrStatus>(() => '/api/seerr'),
  detect: () => request<SeerrFound[]>('GET', '/api/seerr/detect'),
  connect: async (address: string) => {
    const st = await request<SeerrStatus>('POST', '/api/seerr', { address })
    clearCache()
    return st
  },
  forget: async () => {
    await request<void>('DELETE', '/api/seerr')
    clearCache()
  },
}

export const discover = {
  rows: cached<[], DRow[]>(() => '/api/discover'),
  list: cached<[string, number?, DSort?], DList>((src, page = 1, sort) => {
    const q = new URLSearchParams({ src, page: String(page) })
    if (sort) q.set('sort', sort)
    return `/api/discover/list?${q}`
  }),
  tiles: cached<[string], Tile[]>((set) => `/api/discover/tiles/${set}`),
  title: cached<['movie' | 'tv', number], DTitle>((type, id) => `/api/discover/title/${type}/${id}`),
  request: async (type: 'movie' | 'tv', id: number, seasons?: number[]) => {
    const title = await request<DTitle>('POST', '/api/discover/request', { type, id, seasons })
    markStale()
    return title
  },
  person: cached<[number], DPerson>((id) => `/api/discover/person/${id}`),
  search: cached<[string], DList>((term) => `/api/discover/search?q=${encodeURIComponent(term)}`),
  // Random every time: never cached.
  surprise: () => request<DItem>('GET', '/api/discover/surprise'),
}

/** Warms a Seerr title page (titles already in the library open their library page). */
export function prefetchDItem(item: DItem) {
  if (item.type === 'person') return prefetch(() => discover.person(item.id))
  if (item.status === 'available' && item.libraryId) {
    const id = item.libraryId
    return prefetch(() => library.item(id))
  }
  prefetch(() => discover.title(item.type as 'movie' | 'tv', item.id))
}

const tmdbSizes = {
  poster: [92, 154, 185, 342, 500, 780],
  backdrop: [300, 780, 1280],
  logo: [92, 154, 185, 300, 500],
  profile: [185],
}

/** TMDB artwork URL at the smallest size that's sharp at `width` design pixels. */
export function tmdb(
  path: string | undefined,
  width: number,
  kind: keyof typeof tmdbSizes = 'poster',
): string | undefined {
  if (!path) return undefined
  const want = width * Math.min(2, window.devicePixelRatio || 1)
  const sizes = tmdbSizes[kind]
  const size = sizes.find((s) => s >= want)
  const largest = { poster: 'w780', backdrop: 'original', logo: 'w500', profile: 'h632' }[kind]
  return `https://image.tmdb.org/t/p/${size ? `w${size}` : largest}${path}`
}
