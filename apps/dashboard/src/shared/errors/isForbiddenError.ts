import { readError } from './readError'

// True when the server refused for want of a permission or a scope - the class the backend stamps on every such
// refusal, whatever its sentence says. The cue to show the access page instead of a retryable error
export function isForbiddenError(error: unknown): boolean {
  return error != null && readError(error).class === 'FORBIDDEN'
}
