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
  activate: (id: string) => request<Profile>('POST', `/api/profiles/${id}/activate`),
  signOut: (id: string) => request<void>('POST', `/api/profiles/${id}/signout`),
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

export type BrowseKind = 'movies' | 'shows'
export type BrowseSort = 'added' | 'name' | 'year' | 'rating' | 'recent'

export const library = {
  home: () => request<HomeRow[]>('GET', '/api/home'),
  browse: (kind: BrowseKind, opts: { sort?: BrowseSort; start?: number; limit?: number; unwatched?: boolean } = {}) => {
    const q = new URLSearchParams()
    if (opts.sort) q.set('sort', opts.sort)
    if (opts.start) q.set('start', String(opts.start))
    if (opts.limit) q.set('limit', String(opts.limit))
    if (opts.unwatched) q.set('unwatched', '1')
    return request<Page>('GET', `/api/browse/${kind}?${q}`)
  },
  search: (term: string) => request<Page>('GET', `/api/search?q=${encodeURIComponent(term)}`),
  item: (id: string) => request<ItemDetail>('GET', `/api/items/${id}`),
  seasons: (id: string) => request<Item[]>('GET', `/api/items/${id}/seasons`),
  episodes: (id: string, seasonId?: string) =>
    request<Item[]>('GET', `/api/items/${id}/episodes${seasonId ? `?season=${seasonId}` : ''}`),
  nextUp: async (id: string) => (await request<{ item: Item | null }>('GET', `/api/items/${id}/nextup`)).item,
  personItems: (id: string) => request<Page>('GET', `/api/people/${id}/items`),
  similar: (id: string) => request<Item[]>('GET', `/api/items/${id}/similar`),
  setPlayed: (id: string, played: boolean) => request<void>('PUT', `/api/items/${id}/played`, { played }),
  setFavorite: (id: string, favorite: boolean) => request<void>('PUT', `/api/items/${id}/favorite`, { favorite }),
}

export interface PlayerState {
  state: 'idle' | 'loading' | 'playing' | 'paused' | 'error'
  itemId?: string
  title?: string
  position: number
  duration: number
  error?: string
}

export const playback = {
  state: () => request<PlayerState>('GET', '/api/player'),
  play: (id: string, fromStart = false) => request<void>('POST', '/api/player/play', { id, fromStart }),
  stop: () => request<void>('POST', '/api/player/stop'),
  key: (key: string) => request<void>('POST', '/api/player/key', { key }),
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
  status: () => request<SeerrStatus>('GET', '/api/seerr'),
  detect: () => request<SeerrFound[]>('GET', '/api/seerr/detect'),
  connect: (address: string) => request<SeerrStatus>('POST', '/api/seerr', { address }),
  forget: () => request<void>('DELETE', '/api/seerr'),
}

export const discover = {
  rows: () => request<DRow[]>('GET', '/api/discover'),
  list: (src: string, page = 1, sort?: DSort) => {
    const q = new URLSearchParams({ src, page: String(page) })
    if (sort) q.set('sort', sort)
    return request<DList>('GET', `/api/discover/list?${q}`)
  },
  tiles: (set: string) => request<Tile[]>('GET', `/api/discover/tiles/${set}`),
  title: (type: 'movie' | 'tv', id: number) => request<DTitle>('GET', `/api/discover/title/${type}/${id}`),
  request: (type: 'movie' | 'tv', id: number, seasons?: number[]) =>
    request<DTitle>('POST', '/api/discover/request', { type, id, seasons }),
  person: (id: number) => request<DPerson>('GET', `/api/discover/person/${id}`),
  search: (term: string) => request<DList>('GET', `/api/discover/search?q=${encodeURIComponent(term)}`),
  surprise: () => request<DItem>('GET', '/api/discover/surprise'),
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
