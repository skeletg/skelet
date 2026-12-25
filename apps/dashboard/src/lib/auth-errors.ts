import { CombinedGraphQLErrors } from '@apollo/client/errors'

// The code the backend stamps on an error from a request with no valid session (auth.ErrUnauthenticated). It is the
// only thing read here: an error's message is written for people, and "gift card has expired" or "this offer has
// expired" matched a pattern that looked for "expired" - which renewed the session and sent the mutation a second time
const UNAUTHENTICATED = 'UNAUTHENTICATED'

export function graphQLErrorCodes(error: unknown): string[] {
  if (!CombinedGraphQLErrors.is(error)) return []
  return error.errors.flatMap((e) => (typeof e.extensions?.code === 'string' ? [e.extensions.code] : []))
}

// True when the session, not the request, is what the server refused - the cue to renew it and ask again
export function isUnauthError(error: unknown): boolean {
  if (!error) return false
  if (CombinedGraphQLErrors.is(error)) return graphQLErrorCodes(error).includes(UNAUTHENTICATED)
  const maybeHttp = error as { statusCode?: number; status?: number }
  return maybeHttp.statusCode === 401 || maybeHttp.status === 401
}
