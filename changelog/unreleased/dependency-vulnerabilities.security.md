- **Go 1.27.5.** Fixes vulnerabilities in `net/http`, `net/http/httputil`, `mime/multipart` and
  `encoding/json`, which core's HTTP paths, uploads and imports reach.
- **`golang.org/x/net` 0.64.0, `go-jose` 4.1.6 and OpenTelemetry 1.47.0.** Each fixes a finding
  `govulncheck` reported as reachable from core; the Signals module takes the same `x/net`.
- **pnpm 12.30.1.** 12.6.0 could write outside its store while installing a crafted dependency
  (GHSA-jg5c-8mvg-5wph). Every `packageManager` pin moves together.
- **Vite 8.4.6, React Router 7.18.8, `cross-spawn` 7.1.2, `ws` 8.23.4, `parse5` 8.1.1 and
  `es-toolkit` 1.54.0** in the dashboard, and the same Vite, `cross-spawn`, `ws` and `parse5` in
  the storefront workspace - a lockfile refresh inside the ranges already asked for.
- **`domutils` 4.1.2 under `css-select`,** by an override in the storefront workspace: `svgo`
  still asks for a `css-select` that wants `domutils` 3, which has no patched release.
