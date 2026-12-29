- **The private bucket takes uploads from shoppers' browsers.** It needs the CORS rule for `PUT` from the
  storefront's origin that form uploads already needed, and `UPLOAD_ORIGINS` has to name its host where that
  isn't the media bucket's. Review photos and option files already stored stay where they are.
- **Give the Signals services `PRIVATE_S3_BUCKET`** (or `PRIVATE_STORAGE_DIR`), the same value core has, to
  move new Lens recordings off the media bucket. Recordings already stored stay readable where they are.
  Unset `LENS_S3_BUCKET` if it names the media bucket: production no longer starts with that.
- **`INGEST_RATE_LIMIT_PER_MIN` no longer covers `/t/collect` and `/t/rec`.** Their budget is the
  `signals/lens/ingest_rate_per_min` setting, 300 a minute per address, on from the first boot. It counts per
  address, so Signals has to see the visitor's: `TRUSTED_PROXIES`, or `TRUSTED_PROXY_KEY` for the storefronts.
- **Six new settings:** the three `general/security/upload_budget_*` budgets, and
  `signals/lens/ingest_rate_per_min`, `signals/lens/replay_daily_mb` and `signals/lens/snapshot_max_pages`. A
  shared office or carrier address can reach 30 uploads an hour; raise the budget for that channel, or set 0.
- **New variable `MEDIA_MAX_SOURCE_BYTES`,** and four new jobs: `review-media-placement`,
  `review-uploads-prune`, `webform-uploads-prune` and `staged-uploads-prune`. Restart the worker with the app,
  or a worker on the older build reports no handler for them.
- **Storefront API:** `submitProductReview` takes at most ten `mediaAssetIds` (`REVIEW_TOO_MANY_FILES`), each
  from `requestReviewMediaUpload` for that product; an id that is anything else is an error where it was
  ignored. PDFs are no longer review media. A picture saved under another format's extension is refused
  (`MEDIA_TYPE_MISMATCH`), on the admin API too, where it used to be stored under the wrong type.
- **Admin API:** `ReviewMedia.url` is empty for a rejected review's media. `assetId` and `private` are new, and
  `/api/admin/reviews/media/<asset id>` serves the file to whoever may view the review.
- **Imports through an integration token:** a stock row for a product listed outside the token's channels
  fails, and so does a job whose token was revoked before it ran.
- **A plugin's importer runs with the uploader in its context,** where it ran with nobody. A guard it calls now
  answers for that admin or token instead of reading as unrestricted.
- **The Next storefront's review form** shows the ten-file limit, takes the files that fit and names the rest,
  and says a refused upload in the shopper's language. `@skelet/storefront-core/uploads/codes` maps the upload
  codes to message keys; a forked storefront needs the six new `forms.errors` messages and the three new
  `product.reviewForm` ones.
- **The dashboard's review page shows a rejected review's photos and videos,** marked as not on the storefront.
