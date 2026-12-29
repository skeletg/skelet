import { useState } from 'react'
import { PlayIcon } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { reviewMediaFileUrl } from '@/lib/api-endpoint'
import { RESIZABLE, WHOLE_PICTURE_MAX, usePrivateImage } from '@/features/media/private-image'
import type { ReviewMediaFieldsFragment } from './Reviews.gql'

const TILE_WIDTH = 640
// A video is played from memory, so one this large is not fetched
const VIDEO_MAX = 64 << 20

const megabytes = (bytes: number) => `${(bytes / (1 << 20)).toFixed(1)} MB`

const frame = 'aspect-square w-full'
const note = `${frame} flex flex-col items-center justify-center gap-2 bg-muted px-3 text-center text-xs text-muted-foreground`

// One photo or video of a review. What is on the storefront is drawn from its address there. The media of a rejected
// review has none: it is out of the media store, and comes through the API to whoever may view the review
export function ReviewMediaTile({ media }: { media: ReviewMediaFieldsFragment }) {
  const video = media.mimeType.startsWith('video/')
  return (
    <li className="overflow-hidden rounded-md border">
      {!media.private ? (
        video ? (
          <video controls src={media.url} className={`${frame} bg-black object-contain`} />
        ) : (
          <img src={media.url} alt="" className={`${frame} object-cover`} />
        )
      ) : video ? (
        <PrivateVideo media={media} />
      ) : (
        <PrivatePhoto media={media} />
      )}
      <div className="flex flex-wrap items-center justify-between gap-1 px-2 py-1">
        <p className="text-[10px] text-muted-foreground">{media.mimeType}</p>
        {media.private ? <Badge variant="warning">Not on the storefront</Badge> : null}
      </div>
    </li>
  )
}

function PrivatePhoto({ media }: { media: ReviewMediaFieldsFragment }) {
  // A smaller copy where the server makes one; the file itself only while it is small and a format every browser draws
  const resized = RESIZABLE.includes(media.mimeType)
  const drawable = resized || (media.mimeType === 'image/gif' && media.sizeBytes <= WHOLE_PICTURE_MAX)
  const picture = usePrivateImage(drawable ? media.assetId : null, resized ? TILE_WIDTH : undefined, reviewMediaFileUrl)
  if (!drawable) return <p className={note}>No preview for this format</p>
  if (picture.failed) return <p className={note}>This photo could not be loaded</p>
  if (!picture.url) return <div className={`${frame} animate-pulse bg-muted`} aria-busy="true" aria-label="Loading photo" />
  return <img src={picture.url} alt="" className={`${frame} object-cover`} />
}

function PrivateVideo({ media }: { media: ReviewMediaFieldsFragment }) {
  const [asked, setAsked] = useState(false)
  const clip = usePrivateImage(asked ? media.assetId : null, undefined, reviewMediaFileUrl)
  if (media.sizeBytes > VIDEO_MAX) return <p className={note}>This video is too large to play here ({megabytes(media.sizeBytes)})</p>
  if (clip.failed) return <p className={note}>This video could not be loaded</p>
  if (clip.url) return <video controls autoPlay src={clip.url} className={`${frame} bg-black object-contain`} />
  return (
    <div className={note}>
      <Button type="button" variant="outline" size="sm" disabled={asked} onClick={() => setAsked(true)}>
        <PlayIcon />
        {asked ? 'Loading…' : 'Load video'}
      </Button>
      <span>{megabytes(media.sizeBytes)}</span>
    </div>
  )
}
