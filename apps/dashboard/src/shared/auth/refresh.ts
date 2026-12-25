import { ADMIN_GRAPHQL_ENDPOINT } from '@/lib/api-endpoint'
import { getAuthStoredState, setAuthStoredState, type AuthState } from './auth'

// Access tokens live 15 min. A wave of 401s, through Apollo or a plain fetch, shares one refresh

const REFRESH_MUTATION = /* GraphQL */ `
  mutation RefreshToken($token: String!) {
    refreshToken(token: $token) {
      accessToken
      refreshToken
      admin {
        id
        email
        firstName
        lastName
        isSuperuser
        roles {
          id
          slug
          name
        }
      }
    }
  }
`

// How a refresh ended. Only `rejected` means the session is over: the server looked at the refresh token and said no,
// or there is none to send. `unreachable` is everything that says nothing about the session - the laptop woke up
// offline, the server answered 502 or a rate limit - and the session is kept for the next try
export type RefreshOutcome =
  | { status: 'renewed'; auth: AuthState }
  | { status: 'rejected' }
  | { status: 'unreachable' }

let refreshPromise: Promise<RefreshOutcome> | null = null

type RefreshBody = {
  data?: { refreshToken?: AuthState | null } | null
  errors?: { extensions?: { class?: unknown } }[]
}

async function performRefresh(): Promise<RefreshOutcome> {
  const auth = getAuthStoredState()
  if (!auth?.refreshToken) return { status: 'rejected' }
  try {
    const res = await fetch(ADMIN_GRAPHQL_ENDPOINT, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        query: REFRESH_MUTATION,
        variables: { token: auth.refreshToken },
      }),
    })
    if (!res.ok) return { status: 'unreachable' }
    const json = (await res.json()) as RefreshBody
    const p = json.data?.refreshToken
    if (p && !json.errors?.length) {
      setAuthStoredState(p)
      return { status: 'renewed', auth: p }
    }
    // The server's own word that the token is no good - any other error is the server's trouble, not the session's
    const refused = json.errors?.some((e) => e.extensions?.class === 'UNAUTHENTICATED') ?? false
    return { status: refused ? 'rejected' : 'unreachable' }
  } catch {
    return { status: 'unreachable' }
  }
}

export function refreshSession(): Promise<RefreshOutcome> {
  if (!refreshPromise) {
    refreshPromise = performRefresh().finally(() => {
      refreshPromise = null
    })
  }
  return refreshPromise
}
