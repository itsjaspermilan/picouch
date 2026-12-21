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
