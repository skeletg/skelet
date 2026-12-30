# Environment variables

**You should not need to read this to get started.** `skelet setup` asks what you
want and writes these files for you, secrets included - see
[docs/workflow.md](workflow.md#first-run). Come here when you want to
change something afterwards, or to understand a variable the wizard did not ask
about.

Each file is a `.example` you copy and fill in; the copies are gitignored.

The examples stay deliberately thin - variable names, a default, and at
most a one-line hint. Everything that needs a paragraph lives here.

## The files

On a server, each app keeps everything it reads in one file of its own - settings
and secrets together - the way it would if it were its own repo: a backend in the
`.env` beside its `compose.yaml`, a frontend in the `.env.production` beside its
`package.json`:

| File | Copy to | Read by |
|---|---|---|
| `apps/backend/core/.env.example` | `apps/backend/core/.env` | core: `app`, `worker`, `media`, and its bundled Postgres and Valkeys |
| `apps/backend/signals/.env.example` | `apps/backend/signals/.env` | Signals: `signals`, `ingest`, and its bundled Postgres, ClickHouse, Valkey and NATS |
| `apps/dashboard/.env.production.example` | `apps/dashboard/.env.production` | the dashboard's build - core's address, the storefront's origin and the upload hosts, all baked into the static files |
| `templates/<name>/.env.production.example` | `.env.production` beside it | a storefront's build and its server - a fork in `apps/channels/` carries its own copy |
| `../.env.example` | `../.env` | the one-box files, `docker-compose.prod.yml` and `docker-compose.small.yml` - the edge only |
| `go.env.example` | `go.env` | core in dev (`app`, `worker`, `media`, `migrate`) |
| `signals.env.example` | `signals.env` | the Signals processes in dev (`signals`, `ingest`) - `skelet up` writes it and copies `CUSTOMER_JWT_PUBLIC_KEY` / `EMAIL_LINK_SECRET` / `SIGNALS_SERVICE_SECRET` over from `go.env` |
| `db.env.example` | `db.env` | the dev Postgres container |
| `prod-caddy.env.example` | `prod-caddy.env` | the opt-in Caddy edge (`--profile edge`), in both prod and small |

The small profile is core's `compose.yaml` with its `.env` set small: no worker
or media replicas, `JOBS_EXTERNAL=false` and `VALKEY_URL` empty, so one app
container does every job against Postgres alone. `skelet setup core --small`
writes those for you.

A few values have to match across apps, wherever each one runs:

| Value | Core and |
|---|---|
| `SIGNALS_SERVICE_SECRET`, `EMAIL_LINK_SECRET`, `CUSTOMER_JWT_PUBLIC_KEY` | Signals |
| `TRUSTED_PROXY_KEY` | Signals and each storefront |
| `REVIEW_VOTER_TOKEN_SECRET`, `STOREFRONT_REVALIDATE_SECRET` | each storefront |
| `ADMIN_API_SLUG` | the dashboard, inside its `VITE_GRAPHQL_URL` |

Core is where they come from. `skelet setup` with core on the machine makes them
and copies them into the other apps there; on a machine without core it takes
them from core - `--shared` with a copy of core's `.env`, what the app already
holds, or pasted at the prompt - and never makes them up.

### How a backend's .env works

Compose reads the `.env` beside a `compose.yaml` twice: to fill in `${VAR}` in
the file, and, through `env_file:`, as the containers' environment. The first
is what lets a password appear once and land in two places - on the datastore
container and inside the URL that reaches it - so the two can't drift.

When the one-box files include both backends, the root `.env` is read first and
wins over the backends' own, which is why it must not hold any of their keys.
`skelet setup` moves any it finds there into the backend's file.

Each URL stays overridable in full. Set `DATABASE_URL` in core's `.env`
and it wins over the derived one, so a managed or external datastore is a
one-line change and the matching `*_PASSWORD` just goes unused.

The two profile-gated passwords work as switches: set `NATS_PASSWORD` and
`SIGNALS_QUEUE_URL` derives itself, leave it unset and the queue stays
off. Same for `CLICKHOUSE_PASSWORD`. They can't use compose's
"required" marker, because compose interpolates every service whether or
not its profile is active - a missing value would break `up` for everyone
not running that profile. The check lives in the container's start command
instead, so it fires only when the profile is actually on.

A storefront's own file is a security boundary as much as a convenience: the most
internet-exposed app holds no DB password, S3 key or SMTP credential, and no
session key either - only the values it shares with core
(`REVIEW_VOTER_TOKEN_SECRET`, `STOREFRONT_REVALIDATE_SECRET`, `TRUSTED_PROXY_KEY`),
which `skelet setup` takes from core's `.env`.

One gotcha on a machine that runs both stacks: the root `.env` is shared
between `docker-compose.yml` and `docker-compose.prod.yml`, so dev values
there apply to prod commands too.

The root `.env` also says what the clone is for, which `skelet setup` writes and every
`skelet` command reads - there's no separate settings file:

| Variable | Holds |
| --- | --- |
| `SKELET_TARGET` | `dev` or `server` - which this clone is |
| `SKELET_APPS` | on dev the frontends it runs; on a server every app that runs on the machine, `core` and `signals` included |
| `COMPOSE_PROFILES` | what compose starts. On dev: the apps in Docker, the dev tools and the sidecars `skelet up` adds, so a bare `docker compose up` starts the same stack. On a server: `bundled`, `valkey` and the storefront it serves - and each backend's own `.env` has its own, for when it runs alone |

### Dev host ports

The dev stack publishes its datastores on `127.0.0.1` only, and nothing on
the host dials them - `skelet psql` goes through `docker compose exec`. So
each one can move when something else already holds its port, most often a
local Postgres on 5432:

| Var | Default | Service |
|---|---|---|
| `DB_HOST_PORT` | 5432 | commerce Postgres |
| `SIGNALS_DB_HOST_PORT` | 5433 | Signals Postgres |
| `VALKEY_HOST_PORT` | 6379 | Valkey |
| `CLICKHOUSE_HOST_PORT` / `CLICKHOUSE_HTTP_HOST_PORT` | 9000 / 8123 | ClickHouse native / HTTP |
| `OPENSEARCH_HOST_PORT` | 9200 | OpenSearch |
| `NATS_HOST_PORT` | 4222 | NATS |
| `SIGNALS_HOST_PORT` | 8090 | Signals health |
| `GARAGE_ADMIN_HOST_PORT` | 9903 | Garage admin API |

`skelet up` (and so `skelet setup`) probes every port it's about to
publish before it starts anything. On a terminal it asks, port by port,
whether you've stopped the other thing - it checks again, and asks again if
you haven't - or offers to move a datastore to a free port and writes the
var above into the root `.env`. Without a terminal it lists the clashes and
exits. The app-facing ports (8080, 5173, 3000, 9900, 9902) stay
fixed, because they're part of the origins and CSP the apps are built
around, so for those the only answer is to free them.

`skelet up` also builds on every run (`docker compose up --build`). When
nothing changed that's a cache hit, and it's what keeps an image from an
older checkout from running on after a pull changed its Dockerfile or
`go.mod` - the project name is pinned, so another clone's image counts.

Core's `.env` is shared by every core role, which is why role-specific
settings belong in the compose service and not in there - the app has to
stay a server. That's `SKELET_ROLE` (`worker`, default `server`) and
`WORKER_PORT` (8081, its `/healthz`). How many workers and image-transform
containers run is `WORKER_REPLICAS` and `MEDIA_REPLICAS` - pair a worker
with `JOBS_EXTERNAL=true`, and zero of them with `false`, or nothing runs the
background jobs.

Prod boot fails while a REQUIRED var is blank. That's deliberate - a
silent default in production is worse than a refusal to start.

## Required to boot

| Var | Notes |
|---|---|
| `ADMIN_JWT_SECRET` | `openssl rand -hex 32`, in core's `.env`. Signs admin sessions, and only core holds it. See [Session and link keys](#session-and-link-keys). |
| `CUSTOMER_JWT_PRIVATE_KEY` / `CUSTOMER_JWT_PUBLIC_KEY` | An Ed25519 pair, base64, in core's `.env` (the public half in Signals' too) - `skelet setup` generates it, or `skelet cli keys customer` prints one. Core signs customer sessions with the private key; the Signals processes get the public key and can check a session but never mint one. |
| `EMAIL_LINK_SECRET` | `openssl rand -hex 32`, in core's and Signals' `.env`. Signs the unsubscribe, open and click links, shared by core and the Signals processes. |
| `REVIEW_VOTER_TOKEN_SECRET` | `openssl rand -hex 32`, in core's `.env` and the root one. Signs anonymous review votes, shared by core and the storefront. |
| `SIGNALS_SERVICE_SECRET` | `openssl rand -hex 32`, in core's and Signals' `.env`. Core signs every call on the Signals wire contract with it and the suite verifies with the same value - core and the Signals processes alone. |
| `CONFIG_ENCRYPTION_KEY` | `openssl rand -base64 32`, in core's `.env`. Keep it stable - rotating it orphans every stored secret. |
| `CORS_ALLOWED_ORIGINS` | Storefront + dashboard origins, comma-separated. Empty in dev means localhost defaults. |
| `DB_PASSWORD` | Commerce Postgres. `DATABASE_URL` derives from it, or set that directly for an external database. |
| `SIGNALS_DB_PASSWORD` | Signals Postgres, same deal via `SIGNALS_DB_URL`. Only the Signals processes read it - see below. |

Production refuses any of these empty, short, a dev default, or equal to
another one. `JWT_SECRET` is retired: every process refuses to boot while it is
still set, since it used to sign both session types and a leftover value would
read as if it still meant something.

Media storage config (`S3_BUCKET_NAME`, `AWS_REGION`) is also checked at
boot. The bucket doesn't have to be reachable for the app to start, but
media breaks the moment anyone uploads or views an image.

## Session and link keys

Each key signs one thing and lives only where that thing is checked, so a
compromised tier can forge only what it already holds:

| Key | Signs | Core | Signals (`signals`) | Beacon tier (`ingest`) | Storefront |
|---|---|---|---|---|---|
| `ADMIN_JWT_SECRET` | admin sessions | signs, verifies | - | - | - |
| `CUSTOMER_JWT_PRIVATE_KEY` | customer sessions | signs | - | - | - |
| `CUSTOMER_JWT_PUBLIC_KEY` | - | checks it pairs | verifies | verifies | - |
| `EMAIL_LINK_SECRET` | email links | verifies unsubscribe | signs, verifies | - | - |
| `REVIEW_VOTER_TOKEN_SECRET` | review votes | verifies | - | - | signs |
| `SIGNALS_SERVICE_SECRET` | contract calls | signs | verifies | - | - |

Admin and customer tokens also carry different audiences and algorithms
(HS256 and EdDSA), so neither can stand in for the other even if a deploy got
the keys wrong.

Rotating a key doesn't have to sign anyone out. Every token names the key it
was signed with, and each key has a `_PREVIOUS` variable - a comma-separated
list that keeps verifying while its tokens run out:

1. Put the current value in the `_PREVIOUS` variable and a fresh one in the key
   itself. For the customer pair that means the old *public* key goes into
   `CUSTOMER_JWT_PUBLIC_KEY_PREVIOUS`, which core and both Signals tiers read.
2. Restart. New sessions and links use the new key, old ones still verify.
3. Once the old tokens have expired, clear `_PREVIOUS`. Sessions last 15
   minutes and refresh, so a day is plenty; email links live in inboxes, so give
   `EMAIL_LINK_SECRET_PREVIOUS` as long as an unsubscribe link should work.

`SIGNALS_SERVICE_SECRET` rotates the same way, with
`SIGNALS_SERVICE_SECRET_PREVIOUS` on both core and the Signals processes, so the
two can restart one at a time instead of in lockstep. Its tokens last two
minutes, so the previous value can go once both sides run the new one.

### The Signals connection

Core calls the suite over gRPC, and every call carries a short-lived bearer
token and customer data, so the link has to stay private. It's plaintext by
default, which is fine on one compose network on one host. When core and Signals
run on different machines, either encrypt the network underneath - a WireGuard
or Tailscale overlay between the hosts, or a service mesh on Kubernetes - or put
TLS on the contract itself:

| Variable | File | What it does |
| --- | --- | --- |
| `SIGNALS_GRPC_TLS_CERT`, `SIGNALS_GRPC_TLS_KEY` | Signals' `.env` | The suite's certificate and key, both PEM. Set both and the contract serves TLS only. A renewed pair is picked up on the next connection with no restart, and one that doesn't load leaves the previous pair serving |
| `SIGNALS_GRPC_TLS` | core's `.env` | `true` makes core dial with TLS and check the suite's certificate |
| `SIGNALS_GRPC_TLS_CA` | core's `.env` | A PEM bundle core trusts instead of the system roots, for a private CA. Needs `SIGNALS_GRPC_TLS=true` |

The certificate has to name the host in `SIGNALS_GRPC_ADDR` (`signals` in
compose, or the name your replicas share), and the files have to be in the
containers: mount the certificate and key read-only into `signals`, and the CA
into `app`, `worker` and `media`. Switch both ends together - a plaintext core
can't reach a TLS suite, or the other way round. Core still signs every call, so
there's no client certificate to manage.

`SIGNALS_GRPC_ADDR` can name several replicas behind one DNS name: core
resolves it and spreads calls across every address it answers with.

## Datastores

### Commerce Postgres

`DATABASE_URL` is the source of truth for everything except Signals.

The bundled `db` service sits on the trusted compose network, so
`sslmode=disable` plus `ALLOW_INSECURE_DB=1` is accepted. Point at a
managed or remote Postgres and you should drop `ALLOW_INSECURE_DB` and
use `sslmode=require` (or `verify-full`) - the backend refuses to boot on
`sslmode=disable` without the escape hatch.

`DATABASE_REPLICA_URL` gives analytics reads their own small pool. Point
it at a read replica to keep reporting off the primary.

Pool sizes: `DB_MAX_CONNS` (25) and `ANALYTICS_DB_MAX_CONNS` (8).

### Signals Postgres

`SIGNALS_DB_URL` holds the event spine, Lens, identities and Pulse - campaigns,
flows and the email builder. It is the Signals processes' database: `signals`
and `ingest` open it, and `app` and `worker` never do - they reach everything in
it over the wire contract.

It does not need a separate server. A second database on the commerce
Postgres instance works exactly the same, which is the usual answer for
small deployments - a `CREATE DATABASE`, not another container.

`SIGNALS_GRPC_ADDR` is where `cmd/signals` serves the wire contract core calls
(`signals:8092` in compose). It is core's only address for Signals, and leaving
it unset means core makes no calls at all - the admin chat then drops its
Signals tools rather than offering ones that answer "unreachable". With it set,
`SIGNALS_SERVICE_SECRET` has to be too, or core refuses to boot rather than
sign calls the suite would reject.

Every call core makes carries a deadline - ten seconds unless the caller set a
shorter one, thirty minutes for the maintenance calls (a dump, a restore, a
roster reconcile) - so a hung suite cannot hang the request that asked, a
password reset most of all. When OpenTelemetry is on (`OTEL_*`), the trace
started at core's HTTP edge continues into the suite's handler.

`SIGNALS_REPLICA_URL` is the suite's read pool, bulkheaded off the ingest
writes. Unset means the Signals primary. It is NOT `DATABASE_REPLICA_URL`
- that's the commerce replica and doesn't hold spine tables.

`CORE_FRONT_API_URL` is where the suite reads core's public storefront API -
`http://app:8080/api/front/graphql` on one box, set in `signals.env` (dev) or
Signals' `.env` (prod). The email builder's products
block prices and links products the way the storefront does, and this is the
one call the suite makes into core. Unset, the block renders nothing and every
other email renders as before.

### Connection pooler

Prod compose runs pgbouncer in front of each Postgres (edoburu/pgbouncer,
which listens on 5432 unless LISTEN_PORT says otherwise - the compose pins
6432), one instance per database so the bulkhead survives the pooler. It exists because server
connections are otherwise `replicas x app pool`: stock Postgres allows
100, and app + worker + ingest + media already reserve ~93 before a
second replica exists.

Behind it, the app-side pools become client slots that queue in
pgbouncer's memory, and `DEFAULT_POOL_SIZE` (20) is what actually reaches
Postgres. Size that one to the database's cores, not to traffic - past
roughly a dozen concurrent statements a 2-CPU Postgres context-switches
more than it works.

`POOL_MODE=transaction` is what makes any of that true, and it has three
consequences worth knowing:

- **Migrations go through it, one transaction per file.** Each file runs
  and is recorded in a single transaction, and the runner resets the session
  before it commits, so a migration's `SET`s never reach another client's
  connection.
- **Server-side prepared statements are off.** The pooled DSNs carry
  `default_query_exec_mode=exec`, because a `PREPARE` lands on whichever
  server connection is free and the next `EXECUTE` may not find it.
  pgbouncer 1.21+ can track them itself via `max_prepared_statements`;
  set that and the parameter can go.

Setting `DATABASE_URL` or `SIGNALS_DB_URL` outright still wins over all of
it, which is how you point at a managed datastore - the pooler then has
nothing to do and you can drop its two services.

Pool sizes: `SIGNALS_DB_MAX_CONNS` (8) and `SIGNALS_READ_DB_MAX_CONNS` (8)
in the signals process; the ingest tier has its own,
`INGEST_SIGNALS_MAX_CONNS` (16), because beacons write inside the request
handler and it holds a connection per concurrent write.

Budget them against the server, not appetite. Stock Postgres allows 100
connections; app and worker hold 16 each, the signals worker another 16,
so one ingest replica at 16 leaves room for a second. Beyond that, raise
`max_connections` and the database's CPU first, or put the ingest queue
in front - it lands a whole batch as one statement, which is the actual
fix for beacon volume. More connections against a 2-core Postgres move
the wait rather than remove it.

### Valkey

`VALKEY_URL` is OPTIONAL. Leave it empty to run Postgres-only, which is a
reasonable choice for single-node and small deployments. Everything keeps
working, with these tradeoffs:

| Area | Without Valkey |
|---|---|
| caches | no-op, so every read hits Postgres (slower, still correct) |
| rate limits | enforced per process, so the real budget is rate x replicas (when enabled at all - see below) |
| login lockout | per process, same caveat - still enforced, not bypassed |
| auth tokens | refresh / verification / reset move to Postgres (`auth_tokens` + `auth_refresh_tokens`, swept hourly by the `auth-token-prune` job) |
| notifications | reach the replica that created them, not all replicas |
| draft previews | UNAVAILABLE - the only feature that hard-requires Valkey |

A malformed URL is still a boot error. That's a typo, not a choice.

Multi-replica deployments should keep Valkey: per-process rate limits and
single-replica notification fan-out both get weaker as you scale out.

In prod, set `VALKEY_PASSWORD` in core's `.env` and `VALKEY_URL` derives
from it. To run Postgres-only, set `VALKEY_URL=` explicitly - that wins
over the derived value.

`VALKEY_CACHE_URL` is OPTIONAL and points the catalog/CMS read caches and the
storefront response cache at a different instance from the auth primary. Leave
it empty and they share `VALKEY_URL`. The response cache is keyed per channel
and locale, so its footprint grows with the channel count: the bundled
`valkey-cache` takes `VALKEY_CACHE_MAXMEMORY` (default `512mb`) under a
`VALKEY_CACHE_MEMORY_LIMIT` container cap (default `640m`), and a many-channel
install should raise both.

`VALKEY_LIMITS_URL` is OPTIONAL and holds the rate-limit counters and login
lockouts. The prod stack points it at a small bundled `valkey-limits`
(`volatile-ttl`), so a flood on the evictable cache can't evict the counters
and quietly lift every limit. Leave it empty and the counters share the cache
instance; set it to `VALKEY_URL` and they share the primary. The Signals process reads its caches
off the same variable, and reads the killed-session list core publishes off
`VALKEY_URL`, so a logout refuses a still-valid service token on the contract
too. Without a `VALKEY_URL` that check is skipped, as it is on core's own surface.

### ClickHouse (the spine)

The event spine, `analytics_events` and `analytics_identities`, lives in
ClickHouse, and the Lens heatmap grid derives from those raw events. The
Signals processes refuse to boot without `SIGNALS_CH_URL`. Sessions, replay
snapshots, rollups and everything Pulse owns stay in the Signals Postgres.

In dev the server and its schema come up inside the `signals` compose profile,
so `skelet up` starts them whenever `SIGNALS_ENABLED` is on, and `skelet doctor`
fails if the suite is on and either the container or `signals.analytics_events`
is missing.

The spine and its migrations share one URL, `SIGNALS_CH_URL` - dbmate reads the
same `clickhouse://user:password@host:port/db` the app does.

Every query runs under `max_execution_time` 60 seconds and `max_memory_usage` 4 GiB
unless the URL sets them, for example `?max_execution_time=120`, so one runaway
report can't starve the others. The archive export is exempt from the time limit.

Set `CLICKHOUSE_PASSWORD` in Signals' `.env`; the server credentials and
the ClickHouse URL derive from it. Backing the spine up is
`BACKUP DATABASE` on a schedule of your own, see [backups.md](backups.md).

The server is generic infrastructure, so each consumer gets its own
database. The compose file creates `signals` at first boot because the
spine is the first consumer. A second consumer (a log collector, say) gets
a `CREATE DATABASE` of its own.

Don't add `CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT` - the env-created user
already has the DDL rights the Signals driver needs, and that flag grants
user administration on top. Bringing your own RBAC-managed user? Beyond
SELECT/INSERT on its database the spine needs CREATE DICTIONARY, SYSTEM
RELOAD DICTIONARY, ALTER DELETE (GDPR erasure), ALTER (retention partition
drops), dictGet (every read resolves identity through the dictionary),
CREATE TEMPORARY TABLE (segment members ride an external table), and
SELECT on `system.parts` (the retention sweep sizes partitions before
dropping them). A minimally-granted user passes boot and then fails at
runtime, so grant the whole list.

### NATS / JetStream (optional ingest queue)

Run with `--profile queue` and set `SIGNALS_QUEUE_URL`. Spine appends then
land on disk before the request returns, and the signals worker (REQUIRED
with this on) drains them into the engine. Unset means the direct spine
path.

Set `NATS_PASSWORD` in Signals' `.env`; the server credentials and
`SIGNALS_QUEUE_URL` both derive from it.

## Search

`OPENSEARCH_URL` is optional and prod compose ships no OpenSearch service.

Leaving it empty does more than disable the search box. Browse is the only
product-listing path, so every category, collection and PLP falls back to
the Postgres tier: ts_rank relevance instead of a tuned score, no
stemming, no merch boosts, and facets only on selectable attributes
(scalar ones like brand simply don't appear).

That tier is a real floor, not a stub - a downed cluster gives you a
slower store rather than an empty one. But it's meaningfully slower on
large catalogues, especially filtered browse. Point this at a cluster when
the catalogue grows.

Managed clusters need `OPENSEARCH_USERNAME` / `OPENSEARCH_PASSWORD`. A
private CA needs `OPENSEARCH_CA_CERT_FILE`.

## Object storage

Required for media to work. `STORAGE_DRIVER` picks where files live: `s3`
(the default when it's empty) for S3 or anything that speaks it, or
`filesystem` for a directory on the box.

Browsers upload straight to the store rather than through the API, and the
dashboard, storefront and edge CSPs only allow connections to their own
origin. So in production set `UPLOAD_ORIGINS` to the host uploads go to - the
S3 presign host (on AWS, `https://<bucket>.s3.<region>.amazonaws.com`), or
`STORAGE_UPLOAD_URL` on the filesystem driver. Space-separate several. The
dashboard and the storefront bake it in at build, from their `.env.production`,
and Caddy reads it from the root `.env` when it starts. Without it uploads fail
with a CSP error in the browser console. Dev needs nothing - its local hosts
are already allowed.

Name the private store's host there too when it isn't the media store's, as
on AWS, where each bucket has its own. What a shopper uploads - a photo on a
review, a file for a product option, a form attachment - is signed for the
[private store](#private-store), not the media store.

Whoever uploads, the file is checked when it is confirmed: its first bytes
have to be the type it was uploaded as, and a picture's width and height are
read from the file, not taken from the browser. One that is something else is
refused with `MEDIA_TYPE_MISMATCH` and never served. A browser takes a file's
type from its name, so the usual cause is a picture saved under another
format's extension - a PNG named `photo.jpg`.

A card gateway's fields load from the gateway's own hosts, which the Next
storefront's CSP blocks until `PAYMENT_ORIGINS` names them - separated by spaces
or commas, baked in at build like `UPLOAD_ORIGINS` from the storefront's
`.env.production`, and from the root `.env` in dev. Each one has to be a bare https origin, and anything else fails the
build rather than loosening the policy. Use the hosts the gateway plugin lists in
its manifest's `SecurityOrigins` (Stripe: `https://js.stripe.com
https://api.stripe.com`). The backend, dashboard and Caddy CSPs pick those up
from the compiled-in plugin on `skelet gen`, so only the storefront needs this.

The Next storefront's checkout offers a gateway only when it can take the payment
itself: the plugin's card fields are installed there, or `PAYMENT_HOSTED_GATEWAYS`
names its provider slug - separated by spaces or commas, read by the storefront's
server when the page renders. Name the gateways that send the shopper to their own
hosted payment page and so have no fields to install. A gateway that is neither is
left off the list rather than offered with no way to pay.

### S3

Two shapes:

- **Real S3 / managed** - endpoints empty, `S3_USE_PATH_STYLE=false`.
- **Garage / MinIO** - both endpoints set, `S3_PUBLIC_URL_BASE` pointing
  at the web-endpoint vhost, `S3_USE_PATH_STYLE=true`.

`S3_PRESIGN_ENDPOINT_URL` is the browser-facing presign endpoint and falls
back to `S3_ENDPOINT_URL`. `STORAGE_MAX_UPLOAD_BYTES` defaults to 10 MB, on
either driver.

### Filesystem

Every key is a file under `STORAGE_DIR`, and core serves them itself at
`/files/<key>`. A browser upload is a PUT to that same path with a signed
`?t=` token, just like a presigned S3 URL. That
makes it the simplest thing for a single server, and the wrong thing for
more than one, since every process that touches files has to see the same
directory.

- `STORAGE_DIR` - the directory. Created on boot if it's missing.
- `STORAGE_UPLOAD_URL` - core's public origin, e.g. `https://api.shop.com`.
  Browsers upload to it, and media URLs default to `<it>/files/<key>`.
  Without it browsers can't upload, and image links only work on the API's
  own host.
- `STORAGE_PUBLIC_URL` - OPTIONAL. The base media URLs are built from, when
  something other than core serves the directory: nginx, Caddy or a CDN in
  front of it, e.g. `https://cdn.shop.com` for `https://cdn.shop.com/<key>`.
  Uploads still go to core. Whatever serves it should send the same headers
  core does (below).
- `STORAGE_SIGNING_KEY` - signs the upload URLs the way S3 signs a presigned
  PUT: one key, one content type, one exact size, fifteen minutes. It lives
  in core's `.env`, `skelet setup` generates it, and production refuses
  to boot without a strong one. Dev falls back to a fixed key.

Every process that touches files reads the directory, so in the prod shape
mount the same volume at `/data/media` on `app`, `worker` and `media`, plus
`signals` and `ingest` for Lens recordings (the images create it owned by the
app user):

```yaml
# docker-compose.override.yml
services:
  app:    { volumes: ["media-files:/data/media"] }
  worker: { volumes: ["media-files:/data/media"] }
  media:  { volumes: ["media-files:/data/media"] }
  signals: { volumes: ["media-files:/data/media"] }
  ingest:  { volumes: ["media-files:/data/media"] }
volumes:
  media-files:
```

Files are served with `nosniff` and a sandboxing CSP, and anything that isn't
an image, video, audio or PDF downloads rather than rendering - they share the
API's origin, so nothing uploaded may run there.

Signals reads the same variables. Its Lens recordings go to the private
directory when `PRIVATE_STORAGE_DIR` is set for it, which means mounting that
directory on `signals` and `ingest` as well. `LENS_STORAGE_DIR` gives them a
directory of their own instead - the filesystem twin of `LENS_S3_BUCKET`.
With neither they go in core's media directory, behind the public `/files/`
route. The database backup archive stays S3-only.

In dev, `skelet up` points all of it at the Garage sidecar, so leave it
blank in `go.env`.

Self-hosting object storage on the same box is fine for small single-server
deployments, but its volume is NOT in `pg_dump` - back it up separately or
a disk loss takes every product image with it.

`MEDIA_LIBRARY_ROOT_PREFIX` is OPTIONAL and scopes the media tier's library
lookups to one key prefix, for a bucket shared with something else. Empty
means the whole bucket, minus the prefixes the platform writes itself
(`catalog/`, `webforms/`, `data/`, `derived/`) - the library won't list,
upload into, rename or delete those, and won't delete its own root.

How files are named under those prefixes isn't an env var. It's four templates
in Settings, System, Media files: the name a library file gets inside its
folder (`{id}-{name}{ext}` unless you change it), and the paths product
pictures, category covers and collection covers take under `catalog/`. A
template has to hold `{id}` or `{short_id}`, because resized copies are cached
under the original's key and a key that came back would show the old picture.
Changing one moves nothing: what is already stored keeps its key, and a
library file takes the new name when it's next moved or renamed. The
placeholders are listed in [settings.md](settings.md).

`{short_id}` is eight random characters: plenty to keep two files apart, not
enough to stop someone guessing the address of a file nothing links to. If you
count on unlisted files staying unfound, keep `{id}` in the template.

### Private store

The media store is usually public: anyone with a file's address can fetch it.
That's right for product pictures and wrong for an export of your customers,
or a CV someone sent through a form, which until now sat in the same bucket
behind nothing but a random address.

Set `PRIVATE_S3_BUCKET` (or `PRIVATE_STORAGE_DIR` on the filesystem driver)
and these go to a second store instead: exports, import uploads, whatever
shoppers upload through forms, a shopper's review photos and option files
until they are accepted, the media of a review a moderator rejected, and Lens
recordings once Signals is given the same variable ([below](#database-backups)).
It uses the same endpoint and credentials as the media store, and it has no
public address at all. Nothing in it is ever linked to, and the only way to
read a file is a route that checks the admin's permission first: the job
download for exports, `/api/admin/webforms/submissions/<id>/files/<field>`
for a form upload, which the dashboard's submissions page uses, and
`/api/admin/reviews/media/<asset id>` for a rejected review's photo or video,
which the review's page uses.

**What a shopper uploads waits there.** A photo or video for a review, and
the file for a product option that takes one (artwork for a print), is signed
for the private store, so it has no address while it waits. When the review is
submitted, or the item goes into the cart, the backend takes the file only if
it was uploaded for that product, the store received it, and its bytes are
the type it was uploaded as. Then it is copied to the media
store and gets its address. Anything else is refused with a code the
storefront words itself - `MEDIA_UPLOAD_INVALID`, `MEDIA_UPLOAD_NOT_RECEIVED`,
`MEDIA_TYPE_MISMATCH` - and never reaches the media store. What was accepted
is the copy in the media store, which the signed link can't reach: it stays
good for its fifteen minutes, and can no longer change what the shop shows.

A review takes ten files, pictures and video only (JPEG, PNG, WebP, GIF,
HEIC and HEIF; MP4, WebM and QuickTime). An option's file has to be a type
the option lists, under a name whose extension belongs to that type. A form
upload has to be a type its field accepts.

**Rejecting a review takes its media back out.** The files move to the
private store as the moderator's decision is saved, and their old addresses
stop answering; approving the review again moves them back. The review's page
in the dashboard still shows them, to whoever holds `reviews.view` on that
review's channel, marked as not on the storefront. A file that could not be
moved at that moment is moved by the `review-media-placement` job, every
fifteen minutes.

**What nobody used is removed.** A review upload no review holds, and a form
upload never submitted with its form, are deleted after a day
(`review-uploads-prune` and `webform-uploads-prune`, every two hours). An
option file no cart or order line holds goes after seven days
(`option-uploads-prune`). `staged-uploads-prune` removes, every six hours,
files a day old in the private store's review and option folders that no
upload record names - what an interrupted upload leaves behind.

It also gives the media library a second half. With a private store set, the
library page gets a Public / Private switch, and the private half is a
library of its own: its own folders, uploads that go straight to the private
store, and files with no address. The dashboard shows them by asking
`/api/admin/media/file/<id>` with the admin's session (`?w=` for a resized
copy, which is cached in the private store too), so a private picture never
has a link to copy, can't be picked for a product or a page, and isn't in the
storefront's reach at all. Downloading one asks
`/api/admin/download-ticket` for a link to that one file, good for a minute and
on the admin's own session, and the browser saves it straight to disk - the file
never passes through the page's memory, however big it is. Exports and form
uploads download the same way. A file's details panel moves it between the
halves. Making one private carries it to the private store, deletes the
public original and every resized copy of it, and breaks whatever was showing
it, which is the point. If the public original can't be removed, the file is
left public and the admin is told to try again, since a file still at its
address isn't private.

The private half has permissions of its own, on top of the library's:
`media.private.view` to open it, `media.private.manage` to change it or move a
file across, and `media.share` to share one. An admin with only `media.view`
or `media.manage` doesn't see the switch at all. They count only when granted
globally, and [permissions.md](permissions.md) has the role to build. Two
things stay shut whatever the grants: a private picture is never sent to the
AI provider for alt text, and the library can't reach the other files in the
private store, so form uploads and exports stay behind their own permissions.

The one way out for a private file is sharing it with a customer, from the
same panel, with an optional download limit and last day. The customer finds
it under Downloads in their account, next to anything they bought, and the
file is streamed to them through the same token link a digital purchase
uses. Sharing takes `media.share` and `customers.view` on the customer's
channel, and nothing is sent to the customer, so tell them it's there. Sharing
the same file with the same customer again keeps their link and starts it over
under the new limits. A share ends when the customer's account is deleted or
erased.

- **S3:** make a second bucket that the same access key can read and write,
  and give it no public-read policy, no website hosting and no CDN in front.
  On Garage that just means not running `bucket website --allow` on it. A
  browser sends a file straight to it with a signed link - a shopper's form
  upload, review photo or option file, an admin's upload into the private
  half - so it needs a CORS rule
  that allows `PUT` from your storefront's and your dashboard's origins, and
  nothing else: a signed link can write one file and can't read any. One
  Garage trap: a bucket made over the S3 API is named for that access key
  alone, and Garage then can't find it for a browser's preflight, which
  arrives unsigned. Uploads fail with a CORS error that looks like a missing
  rule. Make the bucket with `garage bucket create`, or give it a global
  alias, the way the dev stack's `garage-init` does.
- **Filesystem:** a second directory, mounted on `app` and `worker`. It can't
  be the media directory, inside it or around it, since `/files/` serves that
  one. Form uploads arrive at `/private-files/` on core, a route that takes a
  signed `PUT` and answers nothing else, so `STORAGE_UPLOAD_URL` has to be set
  for shoppers to upload at all, same as for media.

The app doesn't take your word for it. At boot it writes a small marker into
the private store and asks for it back without credentials: at the store's own
endpoint, at the media store's public address, and at that address with the
private bucket's name swapped in. If any of them hands the marker over,
production refuses to start and development logs a warning. An address the
app can't reach from where it runs proves nothing either way, so it's logged
as unchecked. A CDN that only your visitors can see is the usual case, and
worth one manual `curl` after setup.

Production refuses to start without it, since these files would otherwise sit
in the media store behind nothing but a random address. Development carries on
without one and keeps them in the media store, with no private half in the
library. Turning it on only affects files written from then on: an
export made before stays where it was until its retention runs out, and a
form upload made before can no longer be downloaded from the dashboard, since
it's looked for in the private store. In dev,
`skelet up` creates a bucket called `private` in the local Garage, and
`env/go.env.example` already points at it. An older checkout needs that one
line copied into its `env/go.env`.

Moving between stores, `skelet media-migrate` reads the storage vars above as
the source and takes the destination from its own flags - `--dest-dir` for a
directory, `--dest-bucket` and friends for S3 - falling back
to `DEST_AWS_ACCESS_KEY_ID` / `DEST_AWS_SECRET_ACCESS_KEY` when the flags are
omitted. Neither is needed in normal operation.

## Database backups

Environment-only by design: a backup destination editable at runtime would
let anyone with settings access redirect a full-database dump to a bucket
they control, past every permission scope. So there is no admin config for
this - only `BACKUP_*` env vars, readable solely by whoever controls the
deployment.

They go in Signals' `.env`, so the archive credential never reaches core, and
the `ingest` tier gets the file with them blanked.

- `BACKUP_S3_BUCKET` - the analytics retention archive's destination, not a
  database backup. skelet takes no backups; see [backups.md](backups.md) for
  how to set those up at the infrastructure level. Use a DEDICATED bucket and
  credential, not the media ones.
- `BACKUP_S3_ENDPOINT_URL`, `BACKUP_S3_REGION`, `BACKUP_S3_PATH_STYLE`,
  `BACKUP_S3_ACCESS_KEY_ID`, `BACKUP_S3_SECRET_ACCESS_KEY`, `BACKUP_S3_PREFIX`
  (default `db/`) - same shape rules as the media store above.

What lands there: with the
`signals/analytics/retention_action` setting on `archive`, the daily retention
jobs export aged spine events and send-log months as identity-stripped
`.jsonl.gz` files under `<prefix>archive/` before deleting the rows. With no
`BACKUP_S3_BUCKET` the sweep fails closed - it deletes nothing rather than
archiving nowhere.

Lens session recordings and heatmap page snapshots go to the private store
when the `signals` and `ingest` services are given `PRIVATE_S3_BUCKET` (or
`PRIVATE_STORAGE_DIR`) - the same value core has, since all three read the
same variables. Without it they go to the media bucket, which is usually
served publicly: their object keys are random, so nobody can guess one, and
production logs a warning for as long as it stays that way. `LENS_S3_BUCKET`
(`LENS_STORAGE_DIR`) names a store of their own on the same endpoint and
credentials, and wins over both. Naming the media bucket there, or a
directory that is the media directory, inside it or around it, stops a
production boot and is warned about in development: it reads as a private
store and isn't one.

Changing where they go moves nothing already stored. Recordings written
before are still read from the media store, and deleted from it when their
retention runs out.

How much a channel can store is its own setting, since recordings arrive from
visitors' browsers with nothing to sign them. `signals/lens/replay_daily_mb`
(5120) is the megabytes of recording one channel stores in a day, counted from
midnight UTC; past it new recordings are dropped until the next day, and
everything else is still collected. `signals/lens/snapshot_max_pages` (5000)
is how many pages a channel keeps a heatmap backdrop for; at the limit a page
that has one keeps being updated and a new page gets none. 0 lifts either. A
channel found full of pages isn't counted again for 30 seconds, so room that
retention makes can take that long to be used.

## Email and SMS

`SMTP_HOST` / `SMTP_PORT` / `SMTP_USERNAME` / `SMTP_PASSWORD`. In dev an unset
`SMTP_HOST` prints emails to stdout; with the optional `mailpit` dev tool picked,
`skelet up` points these at it. Two processes send through them: `app` its own transactional
mail, and `signals` every campaign and flow mail - both read the same file, so
one relay serves the install.

`EMAIL_WEBHOOK_TOKEN` is the bearer token for the ESP bounce webhook at
`POST /webhooks/email/events`. Unset means that route 404s.

Twilio (`TWILIO_ACCOUNT_SID`, `TWILIO_AUTH_TOKEN`, `TWILIO_FROM`) backs the
Pulse `send_sms` node, read by the `signals` process. From is E.164.

## AI assistant keys

The provider and key normally live in settings (`ai/llm/provider`,
`ai/llm/api_key` - see [settings.md](settings.md)), because an operator can
change them without a deploy. The env vars are the fallback for when you would
rather keep the key out of the database, and they are read in this order:

1. the `ai/llm/api_key` setting
2. `AI_API_KEY` - provider-agnostic, wins over both below
3. `OPENAI_API_KEY` or `ANTHROPIC_API_KEY`, whichever matches the configured
   provider (`anthropic` is the default)

All three are OPTIONAL. With no key from any source the assistant stays off.

A key from the environment only ever goes to the provider's own address. Point `ai/llm/base_url` somewhere else and
the key has to be entered in the settings for that address. The same goes for a key saved in the settings: one
saved before the address last moved isn't sent to the new one.

## Storefront links

`STOREFRONT_URL` is where customer email links land, `DASHBOARD_URL` where
admin password-reset links land. Include the scheme.

Cache purges (CMS publish, product and catalog edits, the cache screen) are
signed with `STOREFRONT_REVALIDATE_SECRET`, which matches the storefront's
own file. With `STOREFRONT_REVALIDATE_URL` set, that one storefront serves
every channel and gets a single request naming all the active ones - the
usual setup, with the in-network URL. Leave it empty and each active channel
is purged at its own public URL plus `/api/revalidate`, for channels served
by separate deployments; a channel with no public URL, or one on localhost,
is then not purged at all. `skelet setup` sets it for a server with one
storefront and empties it for a server with several.

A storefront's server listens on `PORT` from its own file, 3000 when it's
empty. Setup fills it in with the storefront's dev port, so storefronts
sharing a machine never collide.

On the storefront side, one deployment serves as many channels as you point
at it. `STOREFRONT_CHANNEL_HOSTS` maps hosts to channel uuids
(`shop.example.com=<uuid>,de.shop.example.com=<uuid>`, admin > channels
shows the ids), and `STOREFRONT_CHANNEL_ID` is the channel for any host the
map doesn't name. Set only the id and every host serves that one channel. A
page request on a host neither covers is a 404, and so are the sitemaps and
robots.txt. Absolute URLs (canonicals, sitemap, JSON-LD) use the channel's
public URL, with `STOREFRONT_BASE_URL` as the fallback for a channel without
one. Neither is needed at build time: the build is the same for every
channel. `REVIEW_VOTER_TOKEN_SECRET` signs review-voter tokens and voting
500s without it - it matches core's.

`BACKEND_INTERNAL_URL` is where the storefront reaches the backend, and it's
read at runtime, so a built storefront can be pointed elsewhere without a
rebuild. Besides GraphQL it carries the backend links the browser loads from the
shop's own origin: `/media/t/*` thumbnails, `/download/*`, `/unsubscribe/*`,
the `/subscribe/confirm/*` signup confirmations, the `/e/*` email pixels and clicks, and the `/t/*` beacons. Left unset it
falls back to `http://localhost:8080`, which only fits `pnpm run dev` on the
host.

`STOREFRONT_COOKIE_DOMAIN` is the domain the ad click-id cookies
(`_fbc`, `sk_gclid` and the rest) are set on. Left empty, a
`www.` host sets them on the bare domain and any other host on itself. Set it,
for example to `shop.example`, when checkout runs on a different subdomain
from the pages shoppers land on, so a click still counts there.

A purge reaches one storefront process, since the page cache lives in it. Run
a single replica unless you've configured a shared cache handler; see
[deploying.md](deploying.md#putting-an-edge-in-front).

## Tiers you can split out

All of these are the same binary or an additive service. Everything works
in one process; splitting buys isolation.

| Tier | Switch | What it does |
|---|---|---|
| `worker` | `JOBS_EXTERNAL=true` | App stops claiming scheduler jobs, webhook deliveries and outbox rows, leaving them to the worker. |
| `signals` | `SIGNALS_ENABLED=true`, prod shape only | Serves the suite's own admin API on `:8090` and its wire contract on `:8092`, and performs the retention, forwarding and trait-compute work core's scheduler asks for. |
| `ingest` | route `/t/*` and `/e/*` | Serves the public surfaces - the beacons and the mail tracking routes - on `127.0.0.1:8091`. |
| `media` | route `/media/t/*` | Image resize + focal crop, so decode CPU doesn't land next to checkout. |

`JOBS_EXTERNAL` is read by the app AND the worker, so one setting
configures both - the worker ignores the flag and always runs its layer.
It's all DB-claim based, so leaving the flag false while a worker runs is
safe (both claim, work is partitioned), it just doesn't isolate anything.
Setting it true with NO worker running stops that background work entirely.

The Signals tier needs no such switch: core's scheduler owns the cadence
of every Signals job and the suite performs the work over the contract, so
one owner schedules and there is nothing to double-run.

`INGEST_FALLBACK_URL` points the ingest tier back at the app for the two
routes it can't serve alone - form submissions and back-in-stock signups,
which need the app's subscriber graph. Leave it unset and those two paths 404,
which the browser SDKs fail soft on; everything else on `/t/*` is unaffected.

`SIGNALS_INGEST_URL` is where `app` proxies `/t/*`, the beacon surface being the
suite's to serve - `http://signals:8090` by default. Unset, beacons answer as
they do with the suite switched off: a silent 204 on the POSTs and a 404 on the
SDK reads. The commerce beacons (`/t/forms*`, `/t/back-in-stock`) are `app`'s own
and are unaffected either way.

`SIGNALS_URL` is where `app` proxies `/e/*` - the open pixel and the click
redirect in every marketing mail, recorded against the send log they name.
`http://signals:8090` by default. The `ingest` tier serves the same routes, so
once `/t` points at a scaled-out ingest, `/e` can follow it: the two variables
are separate only so they need not move together. Unset, opens go unrecorded
and links in already-sent mail 404.

Two parity notes when `/t` routes to the ingest tier:

- `GEOIP_DB_PATH` is shared through `prod.env`, but the `.mmdb` file has
  to be mounted into the ingest container too, or country attribution
  silently stops for beacon traffic.
- `TRUSTED_PROXIES` must cover the ingest containers (the default
  `172.16.0.0/12` does). Otherwise the app sees them as the client on the
  proxied forms and back-in-stock paths, and its per-IP rate limits
  collapse into one bucket.

`/media/t/*` is served by `app` regardless, so routing it is a scaling choice.
`app` answers the same thing at `/api/media/t/*`, which is how the dashboard gets
its thumbnails made: it proxies `/api` and nothing else. Once a thumbnail exists
the admin API hands out storage's own address for it, so that route only sees a
picture the first time someone looks at it.

Media tier knobs: `MEDIA_PORT` (8083), `MEDIA_MAX_SOURCE_PIXELS` (~40 MP -
uploads go straight to object storage via presigned PUT so nothing else
bounds their dimensions, and decode allocates roughly w*h*4 bytes no
matter how small the output; over the cap is a 422, not a retry),
`MEDIA_MAX_SOURCE_BYTES` (32 MiB - an original larger than that is refused on
its size alone, before a byte of it is read, since the store holds videos and
PDFs under the same keys the route takes; also a 422, and a refusal is
remembered for a minute so asking again costs the store nothing),
`MEDIA_RENDER_SLOTS` (cmd/server defaults to half the CPUs since it has
requests to protect, the media tier to all of them; callers queue ~3s for
a slot then get a 503 with Retry-After, so a burst throttles before it
refuses), and `MEDIA_DB_MAX_CONNS` (focal points come from the media
library, so the tier wants `DATABASE_URL`; it runs without one, cover
crops just centre instead).

Worth knowing: warm derivatives are answered with a 302 to
`S3_PUBLIC_URL_BASE` so image bytes never pass through Go. With that
unset every hit gets proxied instead, and the tier buys you much less.

## Networking

`TRUSTED_PROXIES` is the list of proxy IPs and CIDRs whose
`X-Forwarded-For` is trusted. Empty means no proxy. Without it, per-IP
rate limits share one bucket. It's for your own infrastructure - the load
balancer or edge in front of a backend, whose address you know.

`TRUSTED_PROXY_KEY` is for Skelet's own apps, which may run anywhere. The
storefront, and the Signals processes when they relay a request to core, name
the shopper's address in `X-Skelet-Client-IP` and prove it with this key, so
core believes it whatever address the call comes from - a storefront on a
platform with no fixed egress keeps shoppers in their own rate-limit buckets.
Set the same value on core, the Signals processes and every storefront, at least
32 characters. `TRUSTED_PROXY_KEY_PREVIOUS` is also accepted during a rotation.
Anyone holding the key can name any address, which buys them a way around the
per-IP limits and nothing else - so keep it off the browser, like every other
server-side setting. Unset, everything falls back to `TRUSTED_PROXIES`.

A storefront names the address that the proxy or platform in front of it
recorded, so it has to sit behind one that sets `X-Forwarded-For` - every
platform and reverse proxy does.

`ALLOW_PRIVATE_WEBHOOK_TARGETS=true` bypasses the SSRF guard for
webhook/destination targets on private IPs. One policy for cmd/server and
the signals worker; unset means off outside development. Only for
receivers you host on the compose network.

`SEO_CRAWL_BYPASS_TOKEN` is OPTIONAL and is sent by the link-map crawler on
every request so a storefront behind basic auth, a staging password or a
maintenance gate still answers it. Empty means the crawler gets whatever an
anonymous visitor gets.

`SEO_CRAWL_ALLOWED_ORIGINS` is OPTIONAL, a comma-separated list of extra
origins the link-map crawl may start at, like `http://nextjs-vetrina:3000` when the
storefront is reached on its compose address. Without it a crawl only starts
at the channel's public URL or `STOREFRONT_URL` - the crawl reads whatever
answers and carries the bypass token, so it can't be pointed anywhere else.

`PORT` overrides the port a process listens on. Each service has its own
default (8080 for the app), so you only need this when running one outside
compose.

## Observability and logs

`SENTRY_DSN` and the OTel vars are optional - blank means logs to stdout.
With the optional `grafana` dev tool picked, `skelet up` points them at
`http://grafana:4318`. `APP_VERSION` is the
release tag for Sentry and OTel; CI should inject the git sha.

Application logs go to stdout as JSON (text when `APP_ENV != production`),
and the compose files cap them at 10 MB x 3 files per service so they
can't fill the disk. That cap is also the retention: rotated-out lines are
GONE. If you need searchable history, point a collector (Vector, Fluent Bit,
Grafana Alloy) at the container log files or swap the logging driver.

OTLP carries traces and metrics only. It does NOT ship logs.

`LOG_LEVEL` takes `debug | info | warn | error`.

`OTEL_SERVICE_NAME` overrides the identity a process reports to OTel. Sibling
processes - `cmd/signals`, `cmd/ingest`, `cmd/media` - set it so their traces
don't all land under the app's name. Unset falls back to the built-in default.

`PPROF_ENABLED=true` mounts `/debug/pprof` on the service's own mux. Off by
default because these ports are published in dev, and worth switching on only
for as long as you are profiling.

## Request deadlines

A GraphQL query or mutation that runs too long is stopped: the statement or
the outbound call it was waiting on is cancelled, a mutation's transaction is
rolled back, and the caller is answered `TIMEOUT` (class `UNAVAILABLE`).
One stuck query then costs one request, not a connection held for as long as
the database cares to take.

```
FRONT_REQUEST_TIMEOUT_MS=20000
ADMIN_REQUEST_TIMEOUT_MS=60000
```

Both are milliseconds and those are the defaults: 20 seconds on the
storefront API, 60 on the admin API. `0` turns a surface's deadline off. A
value that isn't a whole number of milliseconds is ignored with a line in the
boot log, and the default stands in.

Some fields wait on something slower than their surface allows and have a
longer deadline of their own; an operation that selects one runs under it:

| Surface | Fields | Deadline |
|---|---|---|
| Storefront | `placeOrder`, `finalizeOrderPayment`, `savePaymentMethod`, `deleteMyPaymentMethod`, and the checkout steps: `setCartDestination`, `setCartShippingMethod`, `setCartSplitDelivery`, `setCartDelivery`, `setCartDeliveryPoint`, `setCartDetails`, `setCartPaymentMethod`, `applyGiftCard`, `removeGiftCard`, `setCartStoreCredit` | 60 s |
| Admin | `generateCMSPageSeo`, `generateMediaAltText`, `translateCMSPage`, `suggestEmailSubjects`, `generateProductReviewSummary`, `aiInsights`, `signalsChat`, `runChatAction` | 150 s |

The storefront ones reach a payment gateway, or quote carriers and ask remote
validators one after another; the admin ones wait on the AI provider. A
surface's deadline set above a field's own applies to that field too - the
longer of the two wins. Setting it to `0` turns these off with the rest.

Everything else on the storefront runs under the surface's deadline, a read
that asks a remote provider included. A provider answers within 5 seconds
unless its own timeout was raised, so if you give one more than the surface
allows, raise `FRONT_REQUEST_TIMEOUT_MS` with it.

A storefront waits for the backend under limits of its own, which these
variables do not move: 10 seconds for a read, 30 for a write, 65 for the
checkout fields above. Raise the storefront API's deadline past 30 seconds
and a storefront still gives up on a plain write at 30 - see
[resilience.md](resilience.md#who-asks-again).

Subscriptions have no deadline, and the endpoints that stream - imports,
exports, uploads, downloads, media, feeds, the assistant stream, MCP - keep
the limits they already had. The bundled Caddy sets no limit of its own; a
proxy of yours in front has to wait at least as long as the longest deadline
here.

## Rate limiting and login lockout

Both ship **off**. A fresh install shouldn't hand out 429s while you click
around, and a dev box has no proxy in front of it for per-IP keying to mean
much anyway.

```
RATE_LIMIT_ENABLED=true
```

That one flag turns on every per-IP limiter (admin GraphQL, storefront
GraphQL, plugin HTTP routes, media transforms, download/unsubscribe/email
tokens, the `/t/*` beacons) and the failed-login lockout. In production the
boot log warns while it's off, since a public deployment with no per-IP
budget is one scraper away from trouble. It's a warning and not a refusal
because your proxy or CDN may already be doing the metering.

Once it's on, each surface has its own per-minute budget:

| Var | Default | Surface |
|---|---|---|
| `GENERAL_RATE_LIMIT_PER_MIN` | 30 | admin + storefront resolver-level checks |
| `AUTH_RATE_LIMIT_PER_MIN` | 10 | login / register / password reset |
| `FRONT_RATE_LIMIT_PER_MIN` | 600 | the whole storefront GraphQL endpoint |
| `CHECKOUT_RATE_LIMIT_PER_MIN` | 120 | checkout step saves and checkout reads, each its own budget |
| `MEDIA_TRANSFORM_RATE_LIMIT_PER_MIN` | 120 | `/media/t/*` and `/api/media/t/*`, one budget |
| `TOKEN_RATE_LIMIT_PER_MIN` | 60 | download, unsubscribe, signup confirmation, email open/click |
| `INGEST_RATE_LIMIT_PER_MIN` | 300 | the `/t/config`, `/t/experiments` and `/t/crawl` beacons, per endpoint. `/t/collect` and `/t/rec` have a budget of their own, below |
| `MCP_RATE_LIMIT_PER_MIN` | 120 | MCP tool calls, per integration token or admin ([mcp.md](mcp.md)) |
| `SIGNUP_CONFIRM_RATE_LIMIT_PER_HOUR` | 3 | signup-form confirmation emails, per address (an hourly budget, unlike the rest) |
| `PAYMENT_METHOD_SAVE_RATE_LIMIT_PER_HOUR` | 5 | saved-card attempts per customer, failures included (an hourly budget) - each is a gateway vault call, the card-testing surface |

Setting one of these does NOT turn the layer on - `RATE_LIMIT_ENABLED`
gates all of them, so a knob left over in an old env file can't quietly
start refusing traffic.

`MCP_FRONT_MAX_IN_FLIGHT` (32) caps the storefront MCP calls one client address runs at once. Unlike the
budgets above it's always on, `RATE_LIMIT_ENABLED` or not.

So are the budgets on what makes the store keep something for a visitor nobody has signed in, each a setting
rather than a variable ([settings.md](settings.md)):

- **Uploads.** Asking to upload a review photo or video, a file for a product option, or a file for a web form
  is counted per visitor address and channel, 30 an hour each
  (`general/security/upload_budget_review_media`, `..._option_file`, `..._web_form`). Past it the request is
  refused with `RATE_LIMITED`. A shared office or carrier address can reach 30; raise it for that channel,
  or set 0 for no budget.
- **Lens ingest.** `/t/collect` and `/t/rec` each take 300 requests a minute from one address
  (`signals/lens/ingest_rate_per_min`, one value for the install). Past it the rest are dropped with the same
  empty answer, so a shopper never sees it. `INGEST_RATE_LIMIT_PER_MIN` no longer applies to these two.
  A batch is read only as far as its 2,000th event, whatever its size.

A change to any of them takes up to 15 seconds to apply. All four count per address, so the process that
counts has to see the visitor's and not a proxy's: `TRUSTED_PROXIES` on core and on Signals, and
`TRUSTED_PROXY_KEY` for the storefronts ([Networking](#networking)).

Everything on the storefront that reaches an AI provider is limited per store in the settings instead, on
whatever `RATE_LIMIT_ENABLED` says, since each call is paid for: `sales/agents/assistant_per_minute`,
`search/products/meaning_per_minute` and `sales/agents/mcp_per_minute` ([settings.md](settings.md),
[storefront-mcp.md](storefront-mcp.md)).

The lockout is separate, in case you want brute-force protection without
per-IP budgets: `LOGIN_LOCKOUT_ENABLED` (defaults to whatever
`RATE_LIMIT_ENABLED` is) and `LOGIN_LOCKOUT_THRESHOLD` (10 failures, then a
15 minute lock).

Two limits are per-feature and stay off by default on their own terms,
independent of all of the above:

- **Catalog query throttle** - Settings > All settings > General > Security, a per-IP soft
  budget for storefront catalog reads. Past the budget requests are
  *slowed*, past 3x refused. Meant to be flipped on mid-attack with no
  deploy, which is why `RATE_LIMIT_ENABLED` doesn't gate it. 0 = off.
- **Per-plugin hook budget** - `plugin/<slug>/rate_limit_per_min` in
  Settings, 0 = unlimited. A plugin's checks on checkout answers and its data imports and
  exports don't count against it, so one shopper's flood can't refuse everyone else's order.

## Feature switches

All default to true.

| Var | Off means |
|---|---|
| `SIGNALS_ENABLED` | no Signals suite (Pulse campaigns/flows/the email builder, Lens, Synapse, Prism, spine ingestion, forwarding). Transactional email keeps sending from core's own templates. This is core's switch: it decides whether core dials the suite at all. The Signals processes have none of their own, so a deployed suite is on and cannot quietly drop writes while core keeps sending them. |
| `AI_ENABLED` | no LLM integrations, including the AI section of Settings > All settings |
| `MCP_ENABLED` | no MCP endpoint for AI agents ([mcp.md](mcp.md)). It doesn't use the store's own AI provider, so `AI_ENABLED` doesn't switch it off |
| `MCP_FRONT_ENABLED` | no storefront MCP endpoint for shoppers' agents ([storefront-mcp.md](storefront-mcp.md)) |

`GEOIP_DB_PATH` points at a MaxMind GeoLite2 `.mmdb` for geo on web
events. A bad path is logged, not fatal - geo just doesn't appear.

`REQUEST_MAX_BODY_BYTES` defaults to 8 MB.

## Image tags

`CORE_IMAGE` goes in core's `.env` and `SIGNALS_IMAGE` in Signals'.
`skelet release core signals` builds and pushes them and prints the line each
file takes. The frontends aren't images: each builds into what its host serves.

---

Adding or renaming a variable? Update this file too, and keep the
`.example` line to a name, a default and at most one line of hint.
