import { Link, useNavigate } from 'react-router-dom'
import { ArrowLeftIcon, HomeIcon, RotateCcwIcon, SkullIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { ErrorNotice } from './ErrorNotice'

// True of a server that failed, so it is said where nothing else is known or beside a fault's reference. A server that
// refused, or could not be reached, says its own reason instead
const TRANSIENT = 'The server returned an error. This is usually transient - try again in a moment.'

// Full-page failure state for load errors - mirrors the NotFound and Forbidden hero layout but in the destructive palette, so it reads as
// "something is broken" rather than "wrong turn" Pass `onRetry` to expose a Retry button wired to the query's refetch

export function LoadError({
  title = "Couldn't load this page",
  description,
  error,
  onRetry,
  retrying,
}: {
  title?: string
  description?: string
  /** What the failed request threw, as it threw it - or the page's own sentence when nothing was thrown. Shown by ErrorNotice: a refusal in the server's words, a fault as a reference to quote */
  error?: unknown
  /** When provided, renders a Retry button that calls it */
  onRetry?: () => void
  retrying?: boolean
}) {
  const navigate = useNavigate()
  const failed = error != null && error !== ''
  return (
    <div className="relative flex min-h-[70vh] flex-col items-center justify-center gap-5 overflow-hidden px-6 text-center">
      <div className="relative z-10 grid size-16 place-items-center rounded-full bg-background ring-1 ring-destructive/30 shadow-sm">
        <SkullIcon className="size-8 text-destructive" />
      </div>
      <div className="relative z-10 grid gap-1.5">
        <h1 className="text-2xl font-bold tracking-tight">{title}</h1>
        {description ? (
          <p className="max-w-md text-sm text-muted-foreground">{description}</p>
        ) : failed ? null : (
          <p className="max-w-md text-sm text-muted-foreground">{TRANSIENT}</p>
        )}
        {failed ? <ErrorNotice error={error} fallback={TRANSIENT} className="mx-auto mt-2 w-full max-w-xl" /> : null}
      </div>
      <div className="relative z-10 flex flex-wrap items-center justify-center gap-2">
        {onRetry ? (
          <Button onClick={() => onRetry()} disabled={retrying}>
            <RotateCcwIcon className="size-4" />
            {retrying ? 'Retrying…' : 'Retry'}
          </Button>
        ) : null}
        <Button variant="outline" onClick={() => navigate(-1)}>
          <ArrowLeftIcon className="size-4" />
          Go back
        </Button>
        <Button asChild variant="outline">
          <Link to="/">
            <HomeIcon className="size-4" />
            Dashboard
          </Link>
        </Button>
      </div>
    </div>
  )
}
