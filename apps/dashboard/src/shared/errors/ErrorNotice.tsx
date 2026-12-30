import { useState } from 'react'
import { Trans, useLingui } from '@lingui/react/macro'
import { CheckIcon, CopyIcon } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { readError } from './readError'

// The block form of a failure, for the surfaces with room for one: the save dialog, a page that could not load, a
// route that threw, a record form. A refusal is the server's sentence. A fault is the caller's plain sentence, the
// reference to quote with a button that copies it, and - on demand - the code, the class and what the server said.
// A server that could not be reached says so. errorText is the one-line form of the same
export function ErrorNotice({
  error,
  title,
  fallback,
  className,
}: {
  /** Whatever was thrown or handed back - read here, so a caller never touches its message */
  error: unknown
  /** What it was that failed ("Couldn't load"), where the block stands in for something and a bare refusal would not say */
  title?: string
  /** The plain sentence for what did not happen, shown when the server failed or said nothing */
  fallback?: string
  className?: string
}) {
  const { t } = useLingui()
  const e = readError(error)
  const plain = fallback ?? t`Something went wrong.`
  const sentence = e.kind === 'fault' ? plain : e.message || plain
  return (
    <div
      role="alert"
      data-error-kind={e.kind}
      className={cn('rounded-md border border-destructive/40 bg-destructive-soft px-3 py-2 text-left text-sm text-destructive', className)}
    >
      {title ? <p className="font-medium">{title}</p> : null}
      <p className="whitespace-pre-line break-words">{sentence}</p>
      {e.kind === 'fault' ? (
        <>
          {e.requestId ? (
            <p className="mt-1.5 flex flex-wrap items-center gap-1.5 text-xs">
              <span><Trans>Reference</Trans></span>
              <code className="rounded bg-background/60 px-1 py-0.5 font-mono">{e.requestId}</code>
              <CopyReference value={e.requestId} />
            </p>
          ) : null}
          <details className="mt-1.5 text-xs">
            <summary className="cursor-pointer select-none"><Trans>Details</Trans></summary>
            <dl className="mt-1 grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
              {e.code ? <Detail term={t`Code`} value={e.code} /> : null}
              {e.class ? <Detail term={t`Class`} value={e.class} /> : null}
              {e.status ? <Detail term={t`Status`} value={String(e.status)} /> : null}
              <Detail term={t`Message`} value={e.raw ?? t`The server sent no message.`} />
            </dl>
          </details>
        </>
      ) : null}
    </div>
  )
}

function Detail({ term, value }: { term: string; value: string }) {
  return (
    <>
      <dt className="opacity-80">{term}</dt>
      <dd className="break-words font-mono">{value}</dd>
    </>
  )
}

function CopyReference({ value }: { value: string }) {
  const { t } = useLingui()
  const [copied, setCopied] = useState(false)
  async function copy() {
    try {
      await navigator.clipboard.writeText(value)
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      // The clipboard is refused outside a secure context - the reference is on screen to select by hand
    }
  }
  return (
    <Button type="button" variant="ghost" size="xs" onClick={() => void copy()} aria-label={t`Copy reference`}>
      {copied ? <CheckIcon /> : <CopyIcon />}
      {copied ? t`Copied` : t`Copy`}
    </Button>
  )
}
