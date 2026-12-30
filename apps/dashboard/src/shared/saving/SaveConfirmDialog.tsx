import { useContext, useState } from 'react'
import { getApolloContext } from '@apollo/client/react'
import { Trans, useLingui } from '@lingui/react/macro'
import { plural } from '@lingui/core/macro'
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'
import { ErrorNotice } from '@/shared/errors/ErrorNotice'
import { readError } from '@/shared/errors/readError'

import type { SectionDiffEntry } from './saveRegistry'

export type { SectionDiffEntry }

export type ChangeSection = {
  id: string
  title: string
  diff: SectionDiffEntry[]
}

/** One section's before → after rows - the Save dialog's list, also used to review a stored draft */
export function DiffRows({ entries }: { entries: SectionDiffEntry[] }) {
  return (
    <ul className="grid gap-1">
      {entries.map((d, i) => (
        <li key={i} className="grid grid-cols-[7rem_1fr] gap-2 text-xs">
          <span className="text-muted-foreground">{d.label}</span>
          {d.kind === 'add' ? (
            <span className="min-w-0 break-all">
              <span className="mr-1.5 font-semibold text-success">+</span>
              <span className="font-medium">{d.after || '(new)'}</span>
            </span>
          ) : d.kind === 'remove' ? (
            <span className="min-w-0 break-all">
              <span className="mr-1.5 font-semibold text-destructive">−</span>
              <span className="text-muted-foreground line-through">{d.before || d.label}</span>
            </span>
          ) : (
            <span className="min-w-0">
              <span className="break-all text-muted-foreground line-through">{d.before || '-'}</span>
              <span className="mx-1.5 text-muted-foreground">→</span>
              <span className="break-all font-medium">{d.after || '-'}</span>
            </span>
          )}
        </li>
      ))}
    </ul>
  )
}

/** Generic "review pending changes before saving" modal - The caller computes
 *  one or more `ChangeSection`s, each grouping a few diff rows (label / old /
 *  new), and the dialog renders them in a divided list - The active scope is
 *  shown at the top so admins know what context the writes will land in */
export function SaveConfirmDialog({
  open,
  scopeLabel,
  sections,
  saving,
  error,
  onCancel,
  onConfirm,
}: {
  open: boolean
  scopeLabel: string
  sections: ChangeSection[]
  saving: boolean
  /** Why the save did not go through: the error itself, or a sentence of the page's own. Nothing when it has not failed */
  error: unknown
  onCancel: () => void
  onConfirm: () => void
}) {
  const { t } = useLingui()
  const totalChanges = sections.reduce((n, s) => n + s.diff.length, 0)
  const reload = useReloadAfter(error)
  // The answer to the save never came - nothing says whether the server applied it, so this is not "Save failed"
  const unconfirmed = !!error && readError(error).kind === 'unreachable'
  // The record was read again and holds everything that was staged: the save went through after all
  const confirmedSaved = unconfirmed && reload.state === 'done' && sections.length === 0
  return (
    <AlertDialog open={open} onOpenChange={(v) => { if (!v) onCancel() }}>
      <AlertDialogContent className="sm:max-w-xl">
        <AlertDialogHeader>
          <AlertDialogTitle>{plural(totalChanges, { one: 'Save # change?', other: 'Save # changes?' })}</AlertDialogTitle>
          <AlertDialogDescription>
            <Trans>Review the pending updates below before applying them.</Trans>
          </AlertDialogDescription>
        </AlertDialogHeader>

        <div className="grid gap-3">
          <div className="flex flex-wrap items-center gap-2 rounded-md border bg-muted/40 px-3 py-2 text-xs">
            <span className="font-medium uppercase tracking-wide text-muted-foreground"><Trans>Scope</Trans></span>
            <span className="font-semibold">{scopeLabel}</span>
          </div>

          <div className="scrollbar-accent max-h-[18rem] overflow-y-auto rounded-md border">
            {sections.length === 0 ? (
              <p className="p-3 text-xs text-muted-foreground">
                {confirmedSaved ? <Trans>Nothing is left to save.</Trans> : <Trans>No pending changes.</Trans>}
              </p>
            ) : (
              <ul className="divide-y">
                {sections.map((section) => (
                  <li key={section.id} className="px-3 py-2.5">
                    <p className="mb-1.5 text-xs font-semibold tracking-tight">{section.title}</p>
                    <DiffRows entries={section.diff} />
                  </li>
                ))}
              </ul>
            )}
          </div>

          {unconfirmed ? (
            <Unconfirmed reload={reload} saved={confirmedSaved} saving={saving} />
          ) : error ? (
            <ErrorNotice error={error} fallback={t`Save failed.`} />
          ) : null}
        </div>

        <AlertDialogFooter>
          <AlertDialogCancel disabled={saving}>{confirmedSaved ? <Trans>Close</Trans> : <Trans>Cancel</Trans>}</AlertDialogCancel>
          <AlertDialogAction
            disabled={saving || sections.length === 0}
            onClick={(e) => { e.preventDefault(); onConfirm() }}
          >
            {saving ? t`Saving…` : plural(totalChanges, { one: 'Apply # change', other: 'Apply # changes' })}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}

type Reload = ReturnType<typeof useReloadAfter>

// Reading the record again, for the failure it was asked for: a save that fails anew starts over with nothing reloaded.
// Every query on the page is read again, since a page's record is often several of them. What the admin staged is local
// to the page and stays; each form compares it with what the record now holds, so the dialog lists only what is unsaved
function useReloadAfter(error: unknown) {
  // Read off the context rather than through useApolloClient, which throws where there is no client: the dialog is also
  // rendered by tests and stories that have none, and there it simply has no reload to offer
  const client = useContext(getApolloContext()).client
  const [run, setRun] = useState<{ after: unknown; state: 'busy' | 'done' | 'failed' } | null>(null)
  const state = run && run.after === error ? run.state : 'idle'

  async function start() {
    if (!client) return
    setRun({ after: error, state: 'busy' })
    try {
      const results = await client.refetchQueries({
        include: 'active',
        // Asked beside the page, not through it. A refetch through the page's own query turns its `loading` on, and a
        // page that shows a placeholder while it loads would take the form - with everything staged in it, and this
        // dialog - off the screen. Read this way, the answer lands in the cache and the page just sees a newer record
        onQueryUpdated: (active) => client.query({ query: active.query, variables: active.variables, fetchPolicy: 'network-only' }),
      })
      const failed = results.some((r) => !!(r as { error?: unknown } | undefined)?.error)
      setRun({ after: error, state: failed ? 'failed' : 'done' })
    } catch {
      setRun({ after: error, state: 'failed' })
    }
  }

  return { state, start, available: !!client }
}

// What the dialog says in place of "Save failed" when the save's answer never arrived, and after the record was read again
function Unconfirmed({ reload, saved, saving }: { reload: Reload; saved: boolean; saving: boolean }) {
  if (saved) {
    return (
      <div role="status" className="rounded-md border border-success/40 bg-success-soft px-3 py-2 text-sm text-success">
        <p className="font-medium"><Trans>The save went through</Trans></p>
        <p><Trans>The record was reloaded and holds every change you staged.</Trans></p>
      </div>
    )
  }
  if (reload.state === 'done') {
    return (
      <div role="status" className="rounded-md border border-info/40 bg-info-soft px-3 py-2 text-sm text-info">
        <p className="font-medium"><Trans>The record was reloaded</Trans></p>
        <p><Trans>What is listed above is not in it yet. Apply it again to save it.</Trans></p>
      </div>
    )
  }
  return (
    <div role="alert" data-error-kind="unreachable" className="rounded-md border border-warning/40 bg-warning-soft px-3 py-2 text-left text-sm text-warning">
      <p className="font-medium"><Trans>We could not confirm whether this was saved</Trans></p>
      <p>
        <Trans>
          The server could not be reached for its answer, so it may or may not have applied these changes. Reload the record to see what it
          holds now - what you staged stays here, and only what is still unsaved will be listed.
        </Trans>
      </p>
      {reload.state === 'failed' ? (
        <p className="mt-1.5 font-medium"><Trans>The record could not be reloaded: the server is still out of reach. Try again in a moment.</Trans></p>
      ) : null}
      {reload.available ? (
        <Button type="button" variant="outline" size="sm" className="mt-2" disabled={saving || reload.state === 'busy'} onClick={() => void reload.start()}>
          {reload.state === 'busy' ? <Trans>Reloading…</Trans> : <Trans>Reload record</Trans>}
        </Button>
      ) : null}
    </div>
  )
}
