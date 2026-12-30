import { t } from '@lingui/core/macro'
import { readError } from './readError'

// The one-line form of a failure, for a toast, an inline `text-destructive` line or a state string.
//
// `fallback` is the caller's own plain sentence for what did not happen ("Save failed."). A refusal is shown in the
// server's words; a fault is the fallback and the reference to quote, never what the server said; a server that could
// not be reached says so in its own sentence, so it is not mistaken for a refusal. Where there is room for a block,
// ErrorNotice shows the same and adds the copy button and the detail.
//
// Without a fallback - under a heading that already says what failed - a fault reads "Something went wrong."
export function errorText(err: unknown, fallback: string = t`Something went wrong.`): string {
  const e = readError(err)
  switch (e.kind) {
    case 'fault':
      return e.requestId ? `${fallback} Reference: ${e.requestId}` : fallback
    case 'unreachable':
      return e.message
    default:
      return e.message || fallback
  }
}
