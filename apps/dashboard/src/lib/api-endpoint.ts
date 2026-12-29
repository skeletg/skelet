import { runtimeConfig } from './runtime-config'

// The admin GraphQL endpoint, decided ONCE - four modules each had this literal, and compose warns
// that ADMIN_API_SLUG and VITE_GRAPHQL_URL have to move together
//
// Relative on purpose: the vite proxy (API_PROXY) resolves it, so the same value works on the host
// and in the container
export const ADMIN_GRAPHQL_ENDPOINT = runtimeConfig.graphqlUrl

export const API_ORIGIN = ADMIN_GRAPHQL_ENDPOINT.replace(/\/api\/admin\/.*$/, '')

// The admin's plain HTTP routes sit at a fixed /api/admin on the API's origin, NOT under the GraphQL endpoint's slug - nothing serves /api/admin/<slug>/media/...
export const ADMIN_HTTP_BASE = API_ORIGIN + '/api/admin'

// SVG uploads POST here instead of taking the presigned route - the server has to see the bytes to
// sanitize them (see internal/wiring/media_svg_http.go)
export const ADMIN_MEDIA_SVG_ENDPOINT = ADMIN_HTTP_BASE + '/media/svg'

export const ADMIN_MEDIA_FILE_ENDPOINT = ADMIN_HTTP_BASE + '/media/file'

// Where a short-lived link to one of the file routes is had, so the browser can save the file itself
export const ADMIN_DOWNLOAD_TICKET_ENDPOINT = ADMIN_HTTP_BASE + '/download-ticket'

export const mediaFileUrl = (assetId: string, width?: number) => `${ADMIN_MEDIA_FILE_ENDPOINT}/${assetId}${width ? `?w=${width}` : ''}`

// A review's photo or video, for whoever may view that review - the only way to the media of a rejected one
export const reviewMediaFileUrl = (assetId: string, width?: number) => `${ADMIN_HTTP_BASE}/reviews/media/${assetId}${width ? `?w=${width}` : ''}`

export const webformFileUrl = (submissionId: string, fieldKey: string) => `${ADMIN_HTTP_BASE}/webforms/submissions/${submissionId}/files/${encodeURIComponent(fieldKey)}`
