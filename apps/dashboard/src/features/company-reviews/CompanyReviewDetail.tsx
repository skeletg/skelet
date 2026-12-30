import { useEffect, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { useMutation, useQuery } from '@apollo/client/react'
import { CheckIcon, XIcon } from 'lucide-react'

import {
  DetailPageBody,
  DetailPageHeader,
  DetailPageLayout,
  DetailPageSection,
} from '@/components/layout/detail-page'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { LoadingState } from '@/components/ui/loading-state'
import { Textarea } from '@/components/ui/textarea'
import { useConfigScope } from '@/lib/config-scope'
import { useUnsavedChangesGuard } from '@/lib/unsaved-changes'
import { usePermissions } from '@/shared/auth/usePermissions'
import { EntityChannelForbidden, EntityWrongChannel } from '@/shared/errors/ChannelScopeError'
import { LoadError } from '@/shared/errors/LoadError'
import { isForbiddenError } from '@/shared/errors/isForbiddenError'
import {
  ApproveCompanyReviewDocument,
  CompanyReviewDocument,
  CompanyReviewsDocument,
  RejectCompanyReviewDocument,
  ReplyToCompanyReviewDocument,
} from './CompanyReviews.gql'
import { CompanyReviewStatusBadge, Stars } from './CompanyReviewsList'
import { errorText } from '@/shared/errors/errorText'

const BACK = '/reviews/company'

// One company review: what the buyer said, overall and about each aspect the channel asked about, who decided on it
// and the company's public answer. Approve and reject are actions in the header, each with an optional note. The
// answer is posted from its own box - only an approved review is shown on the storefront, so only one can be answered
// - and a half-written answer counts as unsaved work.
export function CompanyReviewDetail() {
  const { id = '' } = useParams()
  const { has } = usePermissions()
  const { scope, selectedChannel, channels } = useConfigScope()
  const canModerate = has('reviews.moderate')

  const { data, loading, error, refetch } = useQuery(CompanyReviewDocument, {
    variables: { id },
    skip: !id,
    notifyOnNetworkStatusChange: true,
  })
  const review = data?.companyReview

  // Each mutation answers with the whole review, so this page updates from the response. The list is refetched by its
  // document, with whatever filter and page the mounted copy holds - a decision moves a row between its tiles
  const [approve, { loading: approving }] = useMutation(ApproveCompanyReviewDocument, { refetchQueries: [CompanyReviewsDocument] })
  const [reject, { loading: rejecting }] = useMutation(RejectCompanyReviewDocument, { refetchQueries: [CompanyReviewsDocument] })
  const [sendReply, { loading: replying }] = useMutation(ReplyToCompanyReviewDocument)

  const [action, setAction] = useState<'approve' | 'reject' | null>(null)
  const [note, setNote] = useState('')
  const [actionError, setActionError] = useState<string | null>(null)
  const [reply, setReply] = useState('')
  const [replyError, setReplyError] = useState<string | null>(null)
  const savedReply = review?.reply ?? ''
  // The box is seeded from the saved answer after load, so dirt is measured against that and not a mount snapshot
  useUnsavedChangesGuard(!!review && reply.trim() !== savedReply, 'Company review reply')

  useEffect(() => {
    // eslint-disable-next-line react-hooks/set-state-in-effect -- intentional: the draft follows the saved answer when a review loads or its answer changes
    setReply(review?.reply ?? '')
  }, [review?.id, review?.reply])

  async function onConfirm() {
    if (!action || !review) return
    setActionError(null)
    try {
      const variables = { id: review.id, note: note.trim() || null }
      if (action === 'approve') await approve({ variables })
      else await reject({ variables })
      setAction(null)
      setNote('')
    } catch (err) {
      setActionError(errorText(err, 'Failed.'))
    }
  }

  async function postReply(text: string) {
    if (!review) return
    setReplyError(null)
    try {
      await sendReply({ variables: { id: review.id, reply: text } })
    } catch (err) {
      setReplyError(errorText(err, 'Failed.'))
    }
  }

  if (loading && !review) return <LoadingState />
  if (error && !review) {
    // A channel-scoped role is refused a review of a channel outside its grants
    if (isForbiddenError(error)) {
      return <EntityChannelForbidden entityLabel="company review" permission="reviews.view" backTo={BACK} backLabel="Back to company reviews" />
    }
    return <LoadError title="Couldn't load the company review" error={error} onRetry={() => void refetch()} retrying={loading} />
  }
  if (!review) {
    return (
      <Alert>
        <AlertTitle>Company review not found</AlertTitle>
      </Alert>
    )
  }
  // A review belongs to one channel, and the header is on another
  if (scope.mode === 'CHANNEL' && selectedChannel && review.channelId !== selectedChannel.id) {
    return (
      <EntityWrongChannel
        entityLabel="company review"
        entityChannelId={review.channelId}
        permission="reviews.view"
        backTo={BACK}
        backLabel="Back to company reviews"
      />
    )
  }

  const inFlight = approving || rejecting
  const channelName = channels.find((c) => c.id === review.channelId)?.name
  const approved = review.status === 'APPROVED'

  return (
    <DetailPageLayout>
      <DetailPageHeader
        backTo={BACK}
        backLabel="Back to company reviews"
        title={review.authorName ? `Company review by ${review.authorName}` : 'Company review'}
        badges={
          <>
            <CompanyReviewStatusBadge status={review.status} />
            {review.verifiedBuyer ? <Badge variant="secondary">Verified buyer</Badge> : <Badge variant="outline">Not a verified buyer</Badge>}
            <Badge variant="outline">{review.subject === 'ORDER' ? 'About an order' : 'About the company'}</Badge>
          </>
        }
        meta={
          <>
            <span>Submitted {new Date(review.submittedAt).toLocaleString()}</span>
            {review.revision > 1 ? (
              <>
                <span>·</span>
                <span>Changed by its author {review.revision - 1 === 1 ? 'once' : `${review.revision - 1} times`}</span>
              </>
            ) : null}
            {review.orderId && review.orderNumber ? (
              <>
                <span>·</span>
                <Link to={`/orders/${review.orderId}`} className="font-mono text-foreground hover:underline">
                  Order {review.orderNumber}
                </Link>
              </>
            ) : null}
            {review.customerId ? (
              <>
                <span>·</span>
                <Link to={`/customers/${review.customerId}`} className="text-foreground hover:underline">
                  Customer
                </Link>
              </>
            ) : (
              <>
                <span>·</span>
                <span>Guest</span>
              </>
            )}
            {channelName ? (
              <>
                <span>·</span>
                <span>{channelName}</span>
              </>
            ) : null}
            <span>·</span>
            <span>
              Written in <code className="font-mono text-foreground">{review.locale}</code>
            </span>
          </>
        }
        actions={
          canModerate ? (
            <>
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                onClick={() => {
                  setAction('reject')
                  setNote(review.moderationNote)
                }}
                disabled={inFlight || review.status === 'REJECTED'}
              >
                <XIcon className="size-4" />
                Reject
              </Button>
              <Button
                type="button"
                size="sm"
                onClick={() => {
                  setAction('approve')
                  setNote(review.moderationNote)
                }}
                disabled={inFlight || approved}
              >
                <CheckIcon className="size-4" />
                Approve
              </Button>
            </>
          ) : null
        }
      />

      <DetailPageBody>
        <DetailPageSection title="Rating">
          <div className="divide-y rounded-md border text-sm">
            <div className="flex items-center justify-between gap-3 px-3 py-2">
              <span className="font-medium">Overall</span>
              <span className="inline-flex items-center gap-2">
                <Stars rating={review.rating} />
                <span className="tabular-nums text-muted-foreground">{review.rating} / 5</span>
              </span>
            </div>
            {review.aspectRatings.map((r) => (
              <div key={r.aspect.id} className="flex items-center justify-between gap-3 px-3 py-2" data-testid="aspect-rating">
                <span className="inline-flex items-center gap-2">
                  {r.aspect.label || <em className="text-muted-foreground">Unnamed aspect</em>}
                  {r.aspect.retiredAt ? <Badge variant="outline">Retired</Badge> : null}
                </span>
                <span className="inline-flex items-center gap-2">
                  <Stars rating={r.rating} />
                  <span className="tabular-nums text-muted-foreground">{r.rating} / 5</span>
                </span>
              </div>
            ))}
          </div>
        </DetailPageSection>

        <DetailPageSection title="Comment">
          {/* lang lets the browser and a screen reader treat the buyer's words as the language they are in */}
          <p className="whitespace-pre-wrap text-sm" lang={review.locale || undefined}>
            {review.comment || <em className="text-muted-foreground">No comment</em>}
          </p>
        </DetailPageSection>

        {review.moderatedAt ? (
          <DetailPageSection
            title="Decision"
            description={`${approved ? 'Approved' : review.status === 'REJECTED' ? 'Rejected' : 'Decided'} ${new Date(review.moderatedAt).toLocaleString()} by ${actor(review.moderatedBy, review.moderatedByIntegration)}`}
          >
            {review.moderationNote ? (
              <p className="whitespace-pre-wrap text-sm">{review.moderationNote}</p>
            ) : (
              <p className="text-sm text-muted-foreground">No note was left.</p>
            )}
          </DetailPageSection>
        ) : null}

        {canModerate ? (
          <DetailPageSection
            title="Public reply"
            description={
              review.reply && review.repliedAt
                ? `Posted ${new Date(review.repliedAt).toLocaleString()} by ${actor(review.repliedBy, review.repliedByIntegration)} - shown under the review on the storefront.`
                : approved
                  ? 'Shown under the review on the storefront.'
                  : 'A review is answered once it is approved - only then is it on the storefront.'
            }
          >
            <div className="grid gap-2">
              <Textarea
                value={reply}
                onChange={(e) => setReply(e.target.value)}
                placeholder="Write a reply…"
                aria-label="Public reply"
                rows={4}
                disabled={!approved}
              />
              {replyError ? (
                <Alert variant="destructive">
                  <AlertTitle>Couldn't save the reply</AlertTitle>
                  <AlertDescription>{replyError}</AlertDescription>
                </Alert>
              ) : null}
              <div className="flex flex-wrap gap-2">
                <Button
                  type="button"
                  size="sm"
                  disabled={!approved || replying || reply.trim() === '' || reply.trim() === savedReply}
                  onClick={() => void postReply(reply.trim())}
                >
                  {replying ? 'Saving…' : review.reply ? 'Update reply' : 'Post reply'}
                </Button>
                {review.reply ? (
                  <Button type="button" size="sm" variant="outline" disabled={replying} onClick={() => void postReply('')}>
                    Remove reply
                  </Button>
                ) : null}
              </div>
            </div>
          </DetailPageSection>
        ) : review.reply ? (
          <DetailPageSection title="Public reply">
            <p className="whitespace-pre-wrap text-sm">{review.reply}</p>
          </DetailPageSection>
        ) : null}
      </DetailPageBody>

      <Dialog open={action !== null} onOpenChange={(o) => !o && setAction(null)}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{action === 'approve' ? 'Approve this review?' : 'Reject this review?'}</DialogTitle>
            <DialogDescription>
              {action === 'approve'
                ? 'It is shown on the storefront and counted in the company rating.'
                : 'It stays off the storefront and out of the company rating. Its author still sees it.'}
            </DialogDescription>
          </DialogHeader>
          <Textarea
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="Optional note (visible to other moderators)"
            aria-label="Moderation note"
            rows={3}
          />
          {actionError ? (
            <Alert variant="destructive">
              <AlertTitle>Couldn't {action === 'approve' ? 'approve' : 'reject'} the review</AlertTitle>
              <AlertDescription>{actionError}</AlertDescription>
            </Alert>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setAction(null)} disabled={inFlight}>
              Cancel
            </Button>
            <Button type="button" variant={action === 'reject' ? 'destructive' : 'default'} onClick={() => void onConfirm()} disabled={inFlight}>
              {inFlight ? 'Saving…' : action === 'approve' ? 'Approve' : 'Reject'}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </DetailPageLayout>
  )
}

// Who acted, as far as this page can say: the id is what the review records, and names are behind another permission
function actor(adminId: string | null | undefined, integrationId: string | null | undefined): string {
  if (integrationId) return `integration ${integrationId.slice(0, 8)}…`
  if (adminId) return `admin ${adminId.slice(0, 8)}…`
  return 'someone no longer on record'
}
