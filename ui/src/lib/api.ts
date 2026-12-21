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
  return `${url}${url.includes('?') ? '&' : '?'}w=${Math.round(width * Math.min(2, window.devicePixelRatio || 1))}`
}
