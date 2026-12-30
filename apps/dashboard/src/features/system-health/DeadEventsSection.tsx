import { useMemo, useState } from 'react'
import { useMutation, useQuery } from '@apollo/client/react'
import { CheckIcon, CopyIcon, RotateCcwIcon } from 'lucide-react'

import { DataTable, DataTableColumnHeader } from '@/components/data-table'
import { type ColumnDef } from '@/components/data-table/tanstack'
import { DetailPageSection } from '@/components/layout/detail-page'
import { Button } from '@/components/ui/button'
import { formatTimestamp } from '@/lib/format'
import { useRefetchWhenShown, useVisiblePollInterval } from '@/lib/visible-poll'
import { usePermissions } from '@/shared/auth/usePermissions'
import { ConfirmDialog } from '@/shared/dialogs/ConfirmDialog'
import type { DeadOutboxEventsQuery } from './DeadEvents.gql'
import { DeadOutboxEventsDocument, RetryDeadOutboxEventDocument } from './DeadEvents.gql'
import { SystemHealthDocument } from './SystemHealth.gql'

type DeadEvent = DeadOutboxEventsQuery['deadOutboxEvents'][number]

// The events the outbox gave up on, under the health check that counts them. Reading them and running one again take scheduler.manage, the
// permission that runs a scheduled job now: without it the server refuses both, so there is nothing to render and nothing is asked.
// Run again is an action on a row behind its own confirm, not an edit to a record - the page stages nothing and has no Save
export function DeadEventsSection() {
  const { has } = usePermissions()
  const canManage = has('scheduler.manage')

  const { data, loading, error, refetch } = useQuery(DeadOutboxEventsDocument, {
    skip: !canManage,
    fetchPolicy: 'cache-and-network',
    pollInterval: useVisiblePollInterval(15_000),
  })
  useRefetchWhenShown(refetch)

  // Awaited with both refetches, so the dialog closes onto a list the row has already left and a check that has counted again
  const [retry] = useMutation(RetryDeadOutboxEventDocument, {
    refetchQueries: [{ query: DeadOutboxEventsDocument }, { query: SystemHealthDocument }],
    awaitRefetchQueries: true,
  })
  const [confirming, setConfirming] = useState<DeadEvent | null>(null)
  // Kept apart from `confirming` so the dialog keeps its text while it closes
  const [lastConfirmed, setLastConfirmed] = useState<DeadEvent | null>(null)

  const columns = useMemo<ColumnDef<DeadEvent>[]>(
    () => [
      {
        accessorKey: 'eventType',
        header: ({ column }) => <DataTableColumnHeader column={column} title="Event" />,
        cell: ({ row }) => <code className="font-mono text-xs">{row.original.eventType}</code>,
      },
      {
        accessorKey: 'createdAt',
        header: ({ column }) => <DataTableColumnHeader column={column} title="Written" />,
        cell: ({ row }) => <span className="text-muted-foreground tabular-nums">{formatTimestamp(row.original.createdAt)}</span>,
      },
      {
        accessorKey: 'diedAt',
        header: ({ column }) => <DataTableColumnHeader column={column} title="Died" />,
        cell: ({ row }) => <span className="tabular-nums">{formatTimestamp(row.original.diedAt)}</span>,
      },
      {
        accessorKey: 'attempts',
        header: ({ column }) => <DataTableColumnHeader column={column} title="Attempts" />,
        cell: ({ row }) => <span className="tabular-nums">{row.original.attempts}</span>,
      },
      {
        accessorKey: 'lastError',
        header: 'Last error',
        enableSorting: false,
        // The whole sentence, wrapped: it is why the row is here, and a clipped one sends the operator to the log for the rest
        cell: ({ row }) => (
          <span className="block max-w-md whitespace-pre-wrap break-words font-mono text-xs text-destructive">{row.original.lastError || '-'}</span>
        ),
      },
      {
        accessorKey: 'requestId',
        header: 'Reference',
        enableSorting: false,
        cell: ({ row }) => <Reference value={row.original.requestId} />,
      },
      {
        id: 'actions',
        size: 120,
        enableSorting: false,
        enableHiding: false,
        cell: ({ row }) => (
          <div className="flex justify-end">
            <Button
              variant="outline"
              size="xs"
              onClick={() => {
                setLastConfirmed(row.original)
                setConfirming(row.original)
              }}
            >
              <RotateCcwIcon />
              Run again
            </Button>
          </div>
        ),
      },
    ],
    [],
  )

  if (!canManage) return null

  const events = data?.deadOutboxEvents ?? []
  const settled = !!data && !error
  const subject = confirming ?? lastConfirmed

  return (
    <DetailPageSection
      title="Dead events"
      description="Events whose subscribers kept failing until the relay gave up on them. Each is kept for 90 days with its last error: fix what it says, then run the event again."
      trailing={settled ? <span className="pt-1 text-xs text-muted-foreground tabular-nums">{events.length === 0 ? 'none' : `${events.length} dead`}</span> : null}
    >
      {settled && events.length === 0 ? (
        <div className="rounded-md border px-4 py-3 text-sm text-muted-foreground">No dead events.</div>
      ) : (
        <DataTable
          columns={columns}
          data={events}
          loading={loading && !data}
          error={error}
          getRowId={(row) => row.id}
          emptyState="No dead events."
          searchPlaceholder="Filter dead events…"
          pageSize={10}
        />
      )}

      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(open) => {
          if (!open) setConfirming(null)
        }}
        title="Run this event again?"
        description={
          subject ? (
            <>
              <code className="font-mono">{subject.eventType}</code> goes back in the queue with its attempts reset, and everything that reacts to it is
              called again on the relay's next pass. If what made it fail is still there, it will fail its way back to this list.
            </>
          ) : undefined
        }
        confirmLabel="Run again"
        busyLabel="Queueing…"
        onConfirm={async () => {
          if (!confirming) return
          await retry({ variables: { id: confirming.id } })
        }}
      />
    </DetailPageSection>
  )
}

// The id of the request that wrote the event, which is what its log lines carry. Null for one a job or a worker wrote
function Reference({ value }: { value?: string | null }) {
  const [copied, setCopied] = useState(false)
  if (!value) return <span className="text-muted-foreground">-</span>
  async function copy(text: string) {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      // The clipboard is refused outside a secure context - the reference is on screen to select by hand
    }
  }
  return (
    <span className="flex items-center gap-1">
      <code className="font-mono text-xs">{value}</code>
      <Button type="button" variant="ghost" size="xs" onClick={() => void copy(value)} aria-label="Copy reference">
        {copied ? <CheckIcon /> : <CopyIcon />}
        {copied ? 'Copied' : 'Copy'}
      </Button>
    </span>
  )
}
