- **What a shopper uploads is private until the backend has read it.** A review's photos and videos, and the
  file for a product option that takes one, were signed straight into the public media store and stayed there
  whether or not anything ever used them. They are now signed for the private store, and published only when
  the review is submitted or the item goes into a cart - if the file was uploaded for that product, the store
  received it, and its bytes are the type it was uploaded as. A review could name any public file's id, or one
  that was never uploaded; both are now `MEDIA_UPLOAD_INVALID` and `MEDIA_UPLOAD_NOT_RECEIVED`.
- **A file has to be the type it says it is.** Nothing read an upload's bytes: the type the browser declared was
  stored as given, for an admin's upload and a shopper's alike. The first bytes are now checked and a picture's
  size is read from the file; a mismatch is refused with `MEDIA_TYPE_MISMATCH`.
- **A review takes ten files, pictures and video only.** `mediaAssetIds` had no limit, and a PDF was accepted as
  review media.
- **Rejecting a review takes its photos and videos out of the public store.** They stayed at their public
  addresses for good. They move to the private store as the decision is saved and back when the review is
  approved, and the storefront no longer returns them to the review's author.
- **A web form upload has to be a type its field accepts,** and one that is never submitted with its form is
  removed after a day. The signed link took whatever type the browser named.
- **Uploads nobody used are removed:** a review upload no review holds, and anything an interrupted upload left
  in the private store's upload folders.
- **A stock import changes a product only where its uploader may.** An admin with `inventory.manage` on one
  channel could rewrite stock for products listed only on another, through the stock levels import. Each row
  now needs the grant on every channel that lists its product, the rule the dashboard's own mutations use.
- **An import runs on the grants its uploader holds when it runs,** not the ones they held when it was queued.
  A grant taken away, a disabled admin or a revoked token fails the job before a row is applied.
- **An import's uploaded file is downloaded under the import's own rule.** A product import's file could be
  read by anyone with `catalog.view` on the channel the upload named, and was served back under the uploader's
  filename, whatever its extension.
- **A download link carries no email and no superuser flag.** Both were in the link, so both reached access logs
  and browser history. Permission is checked when the link is used, on the admin as they are then.
- **An import or export file never outlives its record.** A cancelled or reaped job's file stayed in the store
  with nothing pointing at it.
- **`/t/collect` reads a batch only as far as its 2,000th event.** One anonymous request with a body of empty
  events cost gigabytes of memory.
- **Lens ingest is bounded.** `/t/collect` and `/t/rec` have a per-address budget that applies whether or not
  rate limiting is on, a channel stores at most `signals/lens/replay_daily_mb` of recording a day and heatmap
  backdrops for `signals/lens/snapshot_max_pages` pages, and two flushes of one recording chunk leave one
  stored object.
- **Lens recordings go to the private store** when the Signals services have `PRIVATE_S3_BUCKET` or
  `PRIVATE_STORAGE_DIR`. A `LENS_S3_BUCKET` that is the media bucket read as a private store and silenced the
  warning; it now stops a production boot.
- **Asking to upload has a budget that is always on:** 30 an hour per visitor address and channel for review
  media, option files and web form files each, whatever `RATE_LIMIT_ENABLED` says.
- **An import file is held to 500 columns, 1 MiB a field and five million filled cells.** A few megabytes of
  commas under a wide header came to hundreds of millions of entries in memory.
- **The import and SVG upload routes remove their temp files.** A large file part was spilled to the temp
  directory and never removed.
- **The storefront's backend proxy refuses a body over 8 MiB** without reading it in; it held any body whole.
- **The resizer refuses an original over `MEDIA_MAX_SOURCE_BYTES` (32 MiB) without reading it.** A thumbnail
  request for a video read the video.
- **An uploaded SVG keeps colour and transform functions and `url(#…)`, and nothing else that calls out.**
  `image-set()`, `image()` and `cross-fade()` survived on `mask`, `fill` and `clip-path`, each of which fetches
  off the document.
