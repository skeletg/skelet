import { useCallback } from 'react'
import { useMutation } from '@apollo/client/react'
import type { MediaVisibility } from '@/graphql/schema.types'
import { ADMIN_MEDIA_SVG_ENDPOINT } from '@/lib/api-endpoint'
import { readImageDimensions } from '@/lib/image'
import { putToSignedUrlWithProgress } from '@/lib/upload'
import { fetchWithSession } from '@/lib/authed-download'
import { httpError } from '@/shared/errors/httpError'
import { ConfirmMediaAssetUploadDocument, RequestMediaAssetUploadDocument, type MediaAssetFieldsFragment } from './MediaLibrary.gql'

export type UploadedImage = { assetId: string; url: string }

// One file into the library under path, in the half visibility names - an SVG goes through the server, which sanitizes it, the rest to storage
export function useMediaUpload(path: string, visibility?: MediaVisibility) {
  const [requestUpload] = useMutation(RequestMediaAssetUploadDocument)
  const [confirmUpload] = useMutation(ConfirmMediaAssetUploadDocument)
  return useCallback(
    async (file: File, onProgress: (fraction: number) => void = () => {}): Promise<MediaAssetFieldsFragment | { id: string; url: string }> => {
      if (file.type === 'image/svg+xml') {
        const body = new FormData()
        body.append('file', file)
        body.append('path', path)
        if (visibility === 'PRIVATE') body.append('visibility', 'private')
        const res = await fetchWithSession(ADMIN_MEDIA_SVG_ENDPOINT, { method: 'POST', body })
        if (!res.ok) throw await httpError(res, `Upload failed (HTTP ${res.status}).`)
        const payload = (await res.json().catch(() => null)) as { id?: string; url?: string } | null // a body that is not JSON has no id, which the check below reports
        // a private file comes back with no address, and that isn't a failure
        const url = payload?.url ?? ''
        if (!payload?.id || (!url && visibility !== 'PRIVATE')) throw new Error(`Upload failed (HTTP ${res.status}).`)
        onProgress(1)
        return { id: payload.id, url }
      }
      // Best-effort: an image the browser can't decode still uploads, just without stamped dimensions
      const dims = file.type.startsWith('image/') ? await readImageDimensions(file).catch(() => ({ width: 0, height: 0 })) : null
      const req = await requestUpload({
        variables: { input: { path, filename: file.name, mimeType: file.type || 'application/octet-stream', sizeBytes: file.size, altText: '', ...(visibility === 'PRIVATE' ? { visibility } : {}) } },
      })
      const payload = req.data?.requestMediaAssetUpload
      if (!payload) throw new Error('Upload request did not return a signed URL.')
      await putToSignedUrlWithProgress(payload.uploadUrl, file, onProgress)
      const conf = await confirmUpload({
        variables: { assetId: payload.asset.id, width: dims?.width || undefined, height: dims?.height || undefined },
      })
      const asset = conf.data?.confirmMediaAssetUpload
      if (!asset) throw new Error('Upload confirmation failed.')
      return asset
    },
    [path, visibility, requestUpload, confirmUpload],
  )
}

export function useImageUpload(path: string) {
  const upload = useMediaUpload(path)
  return useCallback(
    async (file: File): Promise<UploadedImage> => {
      if (!file.type.startsWith('image/')) throw new Error('Only image files can be uploaded.')
      const asset = await upload(file)
      return { assetId: asset.id, url: asset.url }
    },
    [upload],
  )
}
