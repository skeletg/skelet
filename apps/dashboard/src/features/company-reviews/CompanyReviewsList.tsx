import { useMemo } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@apollo/client/react'
import { BadgeCheckIcon, StarIcon } from 'lucide-react'

import { DataTable, type DataTableFilter } from '@/components/data-table'
import { type ColumnDef, type ColumnFiltersState } from '@/components/data-table/tanstack'
import { useListUrlState } from '@/components/data-table/useListUrlState'
import { DetailPageBody, DetailPageSection } from '@/components/layout/detail-page'
import { Tile } from '@/components/layout/panels'
import { Badge } from '@/components/ui/badge'
import type { CompanyReviewFilter, CompanyReviewStatus } from '@/graphql/schema.types'
import { useConfigScope } from '@/lib/config-scope'
import { cn } from '@/lib/utils'
import { LoadError } from '@/shared/errors/LoadError'
import { CompanyReviewsDocument, type CompanyReviewListFieldsFragment } from './CompanyReviews.gql'

// The most rows the API hands out in one page - a size from a pasted link is held to it, or the pages after the first
// would start past rows the server never sent
const MAX_PAGE_SIZE = 100

const STATUSES: { label: string; value: CompanyReviewStatus }[] = [
  { label: 'Pending', value: 'PENDING' },
  { label: 'Approved', value: 'APPROVED' },
  { label: 'Rejected', value: 'REJECTED' },
]

// The filters the server answers one value of, so a second pick replaces the first
const SINGLE = ['status', 'rating', 'locale']

function picked(filters: ColumnFiltersState, id: string): string | undefined {
  const value = filters.find((f) => f.id === id)?.value
  return Array.isArray(value) && typeof value[0] === 'string' ? value[0] : undefined
}

// The company-review moderation queue, under its own tab of the Reviews area: what buyers said about the company on
// the header's channel, or on every channel the admin can read when none is picked - the server decides which from
// the scope header, so a row never opens a review of a channel the admin is not looking at.
// Status, rating and language are filtered and paged on the server, and the tiles are counted under the same rating
// and language, so a tile says how many rows its status lists.
export function CompanyReviewsList() {
  const { channels, selectedChannel, isChannel } = useConfigScope()
  const { columnFilters, setColumnFilters, pagination, setPagination, globalFilter, setGlobalFilter } = useListUrlState()
  const page = useMemo(
    () => ({ pageIndex: pagination.pageIndex, pageSize: Math.min(Math.max(pagination.pageSize, 1), MAX_PAGE_SIZE) }),
    [pagination],
  )

  // A review is in a language the channels in view sell in
  const languages = useMemo(() => {
    const inView = isChannel && selectedChannel ? [selectedChannel] : channels
    return [...new Set(inView.flatMap((c) => c.locales.map((l) => l.code)))].sort()
  }, [channels, selectedChannel, isChannel])
  const channelName = useMemo(() => new Map(channels.map((c) => [c.id, c.name])), [channels])

  const status = picked(columnFilters, 'status') as CompanyReviewStatus | undefined
  const rating = Number(picked(columnFilters, 'rating')) || undefined
  const locale = picked(columnFilters, 'locale')
  const filter = useMemo(() => {
    const f: CompanyReviewFilter = {}
    if (status) f.status = status
    if (rating) f.rating = rating
    if (locale) f.locale = locale
    return Object.keys(f).length ? f : null
  }, [status, rating, locale])

  const { data, previousData, loading, error, refetch } = useQuery(CompanyReviewsDocument, {
    variables: { filter, limit: page.pageSize, offset: page.pageIndex * page.pageSize },
    fetchPolicy: 'cache-and-network',
  })
  // The page before stays up while the next one loads, so the table doesn't empty between pages
  const shown = data ?? previousData
  const rows = useMemo(() => shown?.companyReviews.items ?? [], [shown])
  const counts = shown?.companyReviews.counts
  const total = shown?.companyReviews.totalCount ?? 0

  const columns = useMemo<ColumnDef<CompanyReviewListFieldsFragment>[]>(
    () => [
      {
        id: 'rating',
        header: 'Rating',
        enableSorting: false,
        cell: ({ row }) => (
          <Link to={`/reviews/company/${row.original.id}`} className="inline-flex items-center hover:opacity-80">
            <Stars rating={row.original.rating} />
          </Link>
        ),
      },
      {
        id: 'author',
        header: 'Author',
        enableSorting: false,
        cell: ({ row }) => (
          <span className="inline-flex items-center gap-1.5 text-sm">
            {row.original.authorName || <em className="text-muted-foreground">No name</em>}
            {row.original.verifiedBuyer ? (
              <BadgeCheckIcon className="size-3.5 text-success" aria-label="Verified buyer" />
            ) : null}
          </span>
        ),
      },
      {
        id: 'comment',
        header: 'Comment',
        enableSorting: false,
        cell: ({ row }) => (
          <Link to={`/reviews/company/${row.original.id}`} className="block max-w-md truncate text-sm hover:underline">
            {row.original.comment || <em className="text-muted-foreground">No comment</em>}
          </Link>
        ),
      },
      {
        id: 'order',
        header: 'Order',
        enableSorting: false,
        cell: ({ row }) =>
          row.original.orderId && row.original.orderNumber ? (
            <Link to={`/orders/${row.original.orderId}`} className="font-mono text-xs hover:underline">
              {row.original.orderNumber}
            </Link>
          ) : (
            <span className="text-xs text-muted-foreground">-</span>
          ),
      },
      {
        id: 'channel',
        header: 'Channel',
        enableSorting: false,
        cell: ({ row }) => (
          <span className="text-xs text-muted-foreground">{channelName.get(row.original.channelId) ?? '-'}</span>
        ),
      },
      {
        // The id is the filter's: the language picked goes to the server as the review's locale
        id: 'locale',
        header: 'Language',
        enableSorting: false,
        cell: ({ row }) => <span className="font-mono text-[11px] text-muted-foreground">{row.original.locale}</span>,
      },
      {
        id: 'status',
        header: 'Status',
        enableSorting: false,
        cell: ({ row }) => <CompanyReviewStatusBadge status={row.original.status} />,
      },
      {
        id: 'submittedAt',
        header: 'Submitted',
        enableSorting: false,
        cell: ({ row }) => (
          <span className="text-xs text-muted-foreground">{new Date(row.original.submittedAt).toLocaleString()}</span>
        ),
      },
    ],
    [channelName],
  )

  const filters = useMemo<DataTableFilter[]>(
    () => [
      { column: 'status', title: 'Status', options: STATUSES },
      { column: 'rating', title: 'Rating', options: [5, 4, 3, 2, 1].map((n) => ({ label: `${n} ${n === 1 ? 'star' : 'stars'}`, value: String(n) })) },
      // One language in view is no choice to offer
      ...(languages.length > 1
        ? [{ column: 'locale', title: 'Language', options: languages.map((code) => ({ label: code, value: code })) }]
        : []),
    ],
    [languages],
  )

  const fmt = (n: number | undefined) => (n === undefined ? '-' : n.toLocaleString())
  const where = isChannel && selectedChannel ? `on ${selectedChannel.name}` : 'across every channel you can see'
  const narrowed = [rating ? `rated ${rating}` : '', locale ? `written in ${locale}` : ''].filter(Boolean).join(', ')

  return (
    <DetailPageBody>
      <DetailPageSection
        title="At a glance"
        description={`What buyers said about the company ${where}${narrowed ? ` - ${narrowed}` : ''}.`}
      >
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Tile label="Pending" value={fmt(counts?.pending)} />
          <Tile label="Approved" value={fmt(counts?.approved)} />
          <Tile label="Rejected" value={fmt(counts?.rejected)} />
          <Tile label="Total" value={fmt(counts?.total)} />
        </div>
      </DetailPageSection>

      <DetailPageSection
        title="Company reviews"
        trailing={
          <Link to="/reviews/company/aspects" className="text-sm text-muted-foreground underline-offset-4 hover:text-foreground hover:underline">
            Aspects buyers rate
          </Link>
        }
      >
        {error && !shown ? (
          <LoadError title="Couldn't load company reviews" message={error.message} onRetry={() => void refetch()} retrying={loading} />
        ) : (
          <DataTable
            target="company-reviews"
            columns={columns}
            data={rows}
            loading={loading && rows.length === 0}
            error={error ? { message: error.message } : null}
            getRowId={(row) => row.id}
            emptyState="No company reviews."
            filters={filters}
            manual={{
              rowCount: total,
              pagination: page,
              onPaginationChange: setPagination,
              globalFilter,
              onGlobalFilterChange: setGlobalFilter,
              columnFilters,
              onColumnFiltersChange: (next) =>
                setColumnFilters(
                  next.map((f) =>
                    SINGLE.includes(f.id) && Array.isArray(f.value) && f.value.length > 1
                      ? { ...f, value: [f.value[f.value.length - 1]] }
                      : f,
                  ),
                ),
            }}
          />
        )}
      </DetailPageSection>
    </DetailPageBody>
  )
}

export function Stars({ rating, className }: { rating: number; className?: string }) {
  return (
    <span className={cn('inline-flex items-center gap-0.5', className)} role="img" aria-label={`${rating} out of 5`}>
      {[1, 2, 3, 4, 5].map((n) => (
        <StarIcon key={n} className={cn('size-3.5', n <= rating ? 'fill-warning text-warning' : 'text-muted-foreground/40')} />
      ))}
    </span>
  )
}

export function CompanyReviewStatusBadge({ status }: { status: CompanyReviewStatus }) {
  switch (status) {
    case 'APPROVED':
      return <Badge className="bg-success text-success-foreground hover:bg-success/90">Approved</Badge>
    case 'REJECTED':
      return <Badge variant="destructive">Rejected</Badge>
    default:
      return <Badge className="bg-warning text-warning-foreground hover:bg-warning/90">Pending</Badge>
  }
}
