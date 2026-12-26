- **Product pages load again.** The storefront's product query had grown to 301 fields against the storefront API's
  cap of 300, so every product page failed with `COMPLEXITY_LIMIT_EXCEEDED`. It no longer asks for `mimeType` on a
  product's gallery, variant and variant gallery images, which nothing read; `ProductMedia.mimeType` is now optional and
  present on a card's main image and thumbnail only.
