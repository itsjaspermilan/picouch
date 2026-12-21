import type { Profile, Status } from './api'

/** App-wide state: the daemon status and the profile currently watching. */
export const session = $state<{ status: Status | null; profile: Profile | null }>({
  status: null,
  profile: null,
})
