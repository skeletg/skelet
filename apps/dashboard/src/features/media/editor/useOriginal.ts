import { useEffect, useState } from 'react'
import { mediaFileUrl } from '@/lib/api-endpoint'
import { fetchWithSession } from '@/lib/authed-download'
import { httpError } from '@/shared/errors/httpError'
import { errorText } from '@/shared/errors/errorText'

type Original = { url: string | null; error: string | null }

// The original's bytes, fetched through the API, as a local address a canvas may read back
export function useOriginal(assetId: string): Original {
  const [state, setState] = useState<Original & { id: string }>({ id: assetId, url: null, error: null })
  useEffect(() => {
    const stop = new AbortController()
    let url: string | null = null
    fetchWithSession(mediaFileUrl(assetId), { signal: stop.signal })
      .then(async (res) => {
        if (res.status === 415) throw new Error("This kind of file can't be edited.")
        if (!res.ok) throw await httpError(res, `The picture couldn't be opened (HTTP ${res.status}).`)
        return res.blob()
      })
      .then((blob) => {
        url = URL.createObjectURL(blob)
        setState({ id: assetId, url, error: null })
      })
      .catch((e: unknown) => {
        if (!stop.signal.aborted) setState({ id: assetId, url: null, error: errorText(e, "The picture couldn't be opened.") })
      })
    return () => {
      stop.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [assetId])
  return state.id === assetId ? state : { url: null, error: null }
}
