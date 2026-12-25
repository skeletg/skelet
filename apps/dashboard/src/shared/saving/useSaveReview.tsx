import { useState, type ReactNode } from 'react'
import { useConfigScope } from '@/lib/config-scope'
import { SaveConfirmDialog } from './SaveConfirmDialog'
import type { SectionDiffEntry } from './saveRegistry'

// The header Save of an editor that keeps its own draft - a canvas, a builder - rather than registering sections.
// Save asks for the review; the dialog lists every pending change and applying it runs the editor's own save.
// Nothing to list (a brand-new record nobody has touched) saves without asking, as there is nothing to review

export function useSaveReview({
  title,
  channelId,
  diff,
  ready,
  save,
  saving,
  error,
}: {
  /** The heading over the rows, usually the record's kind: "Flow", "Email" */
  title: string
  /** The channel the record belongs to - the dialog names it as the scope the save lands in */
  channelId: string | null | undefined
  /** The pending changes, read when Save is pressed */
  diff: () => SectionDiffEntry[]
  /** Asked before the review opens - false when the editor has something to fix first, which it says itself */
  ready?: () => boolean
  /** Resolves true when the save went through - anything else keeps the dialog open over the editor's error */
  save: () => Promise<boolean>
  saving: boolean
  error: string | null
}): { request: () => void; reviewing: boolean; dialog: ReactNode } {
  const [entries, setEntries] = useState<SectionDiffEntry[] | null>(null)
  const { channels } = useConfigScope()
  const scopeLabel = channels.find((c) => c.id === channelId)?.name ?? 'Selected channel'

  const request = () => {
    if (ready && !ready()) return
    const pending = diff()
    if (pending.length === 0) void save()
    else setEntries(pending)
  }

  const dialog = (
    <SaveConfirmDialog
      open={entries !== null}
      scopeLabel={scopeLabel}
      sections={entries ? [{ id: 'changes', title, diff: entries }] : []}
      saving={saving}
      error={entries !== null ? error : null}
      onCancel={() => setEntries(null)}
      onConfirm={() => {
        void save().then((ok) => {
          if (ok) setEntries(null)
        })
      }}
    />
  )
  return { request, reviewing: entries !== null, dialog }
}
