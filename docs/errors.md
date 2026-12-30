# Errors

Every refusal and every fault the backend answers with carries a **code** and a **class**.
The class is what a client branches on - retry, sign in, show the sentence. The code says
which refusal it was, for the few places that have to tell two apart. Every answer also
carries the **request id** its log line was written under, so "what happened" is one search
away from "what the shopper saw".

This page is the contract for anyone returning, logging or reading an error. The table at
the end is every code, generated from the source.

## Classes

| Class | Means | The client |
|---|---|---|
| `VALIDATION` | what was sent is missing, malformed or out of range | shows the sentence, by the field when one is named |
| `NOT_FOUND` | the thing named does not exist, or not for this caller | shows the sentence or a not-found page |
| `CONFLICT` | the record's state forbids it: taken, already done, in use | shows the sentence |
| `FORBIDDEN` | signed in, and not allowed | shows the sentence |
| `UNAUTHENTICATED` | not signed in, or the session ended | signs in again |
| `TOO_MANY_REQUESTS` | a rate limit | waits and retries |
| `UNAVAILABLE` | a subsystem is not wired, a dependency is down, or the request ran out of time | retries when `extensions.retryable` says so; reads no detail |
| `INTERNAL` | the server failed | quotes the request id; reads no detail |

The first six are **refusals**: the message is a sentence written for the caller and reaches
them as written. The last two are **faults**: the storefront API, the plain HTTP endpoints
and the Signals contract replace the message with `internal error`, and the cause stays in
the log. The admin GraphQL API answers a fault's message as it is, with `op` and `origin`
beside it; the dashboard shows it only on demand.

An error nobody classified is `INTERNAL`. That is the safe default, and it is why a plain
`errors.New("name is required")` is a bug: the caller reads "internal error" for something
they could have fixed.

## Returning an error

### From a service

`lib/apperr` has a constructor per class. Each one records the line that called it, which
is the `origin` in the log.

```go
return apperr.Invalid("name is required")
return apperr.InvalidField("email", "enter a valid email")   // adds extensions.field
return apperr.Invalidf("quantity must be at least %d", min)
return apperr.NotFound("order")                              // "order not found"
return apperr.Conflict("the order is already shipped")
return apperr.Unavailable("search is not configured")
return apperr.Internal("loyalty points can't be negative")   // an invariant that broke
```

A refusal a client must tell from its neighbours gets a name of its own, `DOMAIN_REASON`:

```go
return apperr.New("CHECKOUT_FIELD_REQUIRED", apperr.ClassValidation, msg)
```

An error the package compares against (`errors.Is(err, ErrCurrencyInUse)`) is a sentinel,
and is registered once in the package's `register.go`:

```go
apperr.RegisterSentinel(ErrCurrencyInUse, "CURRENCY_IN_USE", apperr.ClassConflict)
```

Four rules go with them:

- **The message of a refusal is fixed wording and the caller's own input, nothing else.**
  A cause - a driver error, a provider's answer - goes in `.Because(err)`, which keeps it
  for the log and out of the message. The one way an error's text enters a message is
  `apperr.Quote(err)`, for a parse error of what the caller sent
- **A value the client needs goes in an extension, not in the sentence:**
  `apperr.Detail(ErrCurrencyInUse, "references", n)`, or `.With(key, value)` on an error
  you built. The client reads the number; nothing parses the text
- **An error answers as its outermost classified part.** Wrapping a sentinel with a detail
  - `fmt.Errorf("%w: %s: %w", ErrInvalidOption, def.Label, err)` - keeps the sentinel's code, whatever
  the detail is classified as. The first classified error met on the way in decides
- **Wrap with `%w`.** `fmt.Errorf("load cart: %w", err)` keeps the class of what it wraps.
  Without `%w` the chain is cut and the error becomes `INTERNAL`

### An outage, a timeout, a caller who left

Three failures are nobody's refusal and no bug either, and a service names none of them:

| What happened | Code | Class | Built by |
|---|---|---|---|
| a dependency could not be reached | `<DEPENDENCY>_UNAVAILABLE` | `UNAVAILABLE`, with `retryable: true` | the dependency's own seam, with `apperr.Outage(dep, call, cause)` |
| the request ran into its deadline | `TIMEOUT` | `UNAVAILABLE` | the boundary |
| the caller went away | `REQUEST_CANCELLED` | `UNAVAILABLE` | the boundary |

A seam is the one place a dependency's calls pass through - the database driver's
classifier, the Valkey hook, the search client's transport, the SMTP sender, the ClickHouse
connection. It tags the failure there, so a service has nothing to do but return what it
was handed, wrapped with `%w`. The boundary then asks `apperr.Resolve(ctx, err)`, which
decides in this order: a refusal stays a refusal; a context that has ended is `TIMEOUT` or
`REQUEST_CANCELLED`, whatever the error says; an outage anywhere in the chain is the outage,
even under a service's `INTERNAL`; anything else is what it was.

Two rules for code that calls out:

- **Pass the request's `ctx` down.** It carries the deadline, and the call it cuts is
  reported once, as `TIMEOUT`, for the whole operation
- **A context that has ended is never an outage.** A new seam asks `apperr.Ended(ctx)`
  before it calls `Outage`: the socket's own timeout can arrive a moment before the
  context's, and a request that ran out of time must not be told to try again

`retryable` means asking again in a moment can help. `TIMEOUT` does not carry it - the
request already cost its whole time - and neither does a breaker that is open. Who acts on
it, and what keeps working through each outage: [resilience.md](resilience.md).

### From a resolver

A resolver returns what the service returned. For what it checks itself - an id that does
not parse, a channel that was not sent - each surface has helpers in its own
`errors_helpers.go` (`errInvalidID`, `errNotFound`, `errNotConfigured` on the admin side;
`invalidID`, `storeRequired` on the storefront's). The presenter adds the code, the class
and the request id to the answer and writes the one log line; a resolver does not log an
error it returns.

### From a plugin

A plugin does not import `lib/apperr`. It returns an `sdk.UserError` and core gives it the
matching class; any other error from a plugin is a fault.

```go
return sdk.Invalid("amountCents must be positive")
return sdk.Unavailable("the carrier did not answer")
return sdk.UserErrorWithCode(sdk.ErrorConflict, "ACME_ALREADY_CAPTURED", "already captured")
```

The message reaches the client, so the same rule holds: no upstream response, no config
value, no key. A plugin's own codes are prefixed with its name and are not in the table
below - core cannot list them.

### From a gRPC handler

The Signals contract answers statuses. A handler in `signalsgrpc` passes what its domain
returned through `grpcErr(ctx, err)`, which maps the class:

| Class | Status |
|---|---|
| `VALIDATION` | `InvalidArgument` |
| `NOT_FOUND` | `NotFound` |
| `CONFLICT` | `Aborted` |
| `FORBIDDEN` | `PermissionDenied` |
| `UNAUTHENTICATED` | `Unauthenticated` |
| `TOO_MANY_REQUESTS` | `ResourceExhausted` |
| `UNAVAILABLE`, `INTERNAL`, unclassified | `Internal`, message `internal error`, cause logged |

A handler with a finer answer for one sentinel (`AlreadyExists` for a taken slug,
`FailedPrecondition` for a state that forbids the change) maps that one first and hands
the rest to `grpcErr`. `Unavailable` is not in the table on purpose: on this wire it means
the suite could not be reached, and core retries on it. Core's `signalsErr` reads each
status back into the same class, with a `SIGNALS_` code. `status_coverage_test.go` fails on
a handler that returns an error that is not a status.

### From an HTTP handler

Every plain endpoint - uploads, imports, exports, downloads, the beacons - answers a
failure with one body, through `lib/httpx`:

```go
httpx.WriteError(w, r, http.StatusBadRequest, err)   // an error value; one log line
httpx.Refuse(w, r, http.StatusRequestEntityTooLarge, "MEDIA_FILE_TOO_LARGE", apperr.ClassValidation, "that SVG is over the 2 MB limit")
httpx.NotFound(w, r)
httpx.MethodNotAllowed(w, r)
httpx.TooManyRequests(w, r)                          // no log line: the limiter is doing its job
```

```json
{"error":{"code":"MEDIA_FILE_TOO_LARGE","class":"VALIDATION","message":"that SVG is over the 2 MB limit","request_id":"01JH30C5V2W9K7D4"}}
```

`field` is added when the error names one. The status is the handler's to choose; the
code, the class and the scrubbing of a fault are the same as on GraphQL. The exceptions
keep their own bodies: the health probes, and the MCP endpoint, whose protocol has its own.

## What a caller receives

A GraphQL error's `extensions`:

| Key | Surface | When |
|---|---|---|
| `code`, `class`, `request_id` | both | always |
| `field` | both | the refusal is about one input - the GraphQL input's name |
| `references` | both | a delete refused because the record is in use - how many use it |
| `retryable` | both | `true` on an outage: the same request, sent again in a moment, may go through. Absent otherwise |
| `op`, `origin` | admin | the operation and the source line that built the error |
| `denied_permission`, `denied_channel_id`, `denied_locale` | both | a `FORBIDDEN` from a permission gate, in development only |

A code may add its own (`totalCents` on `CHECKOUT_TOTAL_CHANGED`). The request id is also
the `X-Request-Id` answer header on every HTTP response. A caller may send its own
`X-Request-Id` (4 to 64 of `A-Z a-z 0-9 . _ -`) and it is kept, which is how a storefront's
log line and the backend's carry the same id.

## Logging

Log through `log/slog` with the context: `slog.ErrorContext(ctx, "msg", "order_id", id, "err", err)`.
The standard `log` package is refused by lint under `internal/`, `lib/`, `graph/` and
`plugins/`, and so is a slog call that has a context in reach and does not pass it.

The context carries a **scope**, and every line logged with it gets the scope's fields
without the call site naming them:

| Field | Set by |
|---|---|
| `request_id` | the HTTP middleware, the gRPC interceptor (from `x-request-id`), the outbox relay and the webhook worker from the row they are working |
| `trace_id` | an active trace |
| `caller_kind`, `caller_id` | wherever a credential is accepted - `admin`, `customer`, `integration`. Ids only, never an email. A boundary's error line says `anonymous` when nobody is signed in |
| `channel_id` | the channel middleware |
| `gql_op`, `gql_type` | the GraphQL server |
| `run_id`, `run` | `applog.NewRun(ctx, "kind")` - work no request started: a scheduled job, a queue worker's pass |
| `plugin`, `hook` | the plugin host, around a plugin's call |

Add to it with `applog.With(ctx, "import_id", id)`; everything logged below that point
carries the field.

**Levels mean something.** Error is a fault and reaches the error reporter; Warn is a
refusal, or something the code carried on without. A shopper's typo is never an Error.

**A returned error is logged once, at the boundary** - the GraphQL presenter,
`httpx.WriteError`, the gRPC status interceptor, the job runner. Code in between wraps and
returns; it does not log and return. The boundary's line has the code, the class, `op`,
`origin`, the whole chain of causes (`apperr.Describe`) and, when a query failed underneath,
`db_query` and `db_origin`: the query's name and the repository line that ran it.

## Discarding an error

`_ = f()` fails lint (`errcheck` with `check-blank`). An error is returned, or it is one of:

- **Logged, and the code carries on.** `applog.Survived(ctx, err, "cart lines keep their stored names", "cart_id", id)`
  says what the reader got instead, at Warn, with the record it concerns. It logs nothing
  for nil, so it sits straight under the call
- **A stored JSON column that may not decode.** `dbconn.DecodeJSON(ctx, "scheduled_jobs.payload", row.ID, row.Payload, &cfg)`
  leaves `dst` at its default and warns once a minute for that row
- **Safe to ignore, and saying why:** `//nolint:errcheck // a meter refuses only a malformed name, and this one is a literal`.
  The reason is required, and so is the linter's name

On the dashboard a rejection swallowed with no reason on the line - `.catch(() => {})` -
fails `error-reading-coverage.test.ts`.

## The gates

- `lib/apperr/classification_test.go` reads the source and fails on an `errors.New`, or a
  `fmt.Errorf` without `%w`, in a function body under `graph/`, `internal/` or `lib/` -
  outside the few boot-only packages it lists, each with its reason. The Signals module
  runs the same scan
- `sentinel_coverage_test.go` fails on a package-level error variable that is not registered
- The scan also fails on a code used with two classes, and on a code that is computed with
  nothing saying what it can be

Two line comments answer the scan, and each takes its reason:

```go
return errors.New("SIGNALS_CH_URL is not set") //apperr:unclassified read at boot: stops the process, no caller reads it
return apperr.New(r.Code, apperr.ClassValidation, r.Message) //apperr:codes CHECKOUT_EMAIL_REQUIRED CHECKOUT_PHONE_REQUIRED
return apperr.New(ue.Code, class, ue.Message) //apperr:codes * a plugin names its own
```

`//apperr:unclassified` is for an error no caller is answered with. `//apperr:codes` lists
what a computed code can be, or `*` with why nobody can list it. A directive on a line that
no longer needs it fails too.

## Reading an error

**The dashboard** reads a failure in one place, `src/shared/errors/readError.ts`, and shows
it with `errorText` (one line) or `ErrorNotice` (a block with the reference and a copy
button). Nothing else reads `.message` or matches on an error's text - see
[conventions.md](conventions.md#dashboard-hygiene).

**A storefront** looks a refusal up by its code in `packages/storefront-core/errors/codes.ts`
and says it from the template's messages; a fault reads one general sentence with the
request id as the reference to quote - see [conventions.md](conventions.md#storefront-hygiene).
The codes a storefront is expected to word are the **Shopper** column below.

**An integrator** branches on `extensions.class`, on `extensions.code` where two refusals
of a class differ, and logs `extensions.request_id`. The message is for people and can be
reworded; the class and the code are what to depend on. A read answered with
`extensions.retryable` is worth sending again after a pause; a mutation answered `TIMEOUT`
may or may not have been applied, so read the record before sending it again.

## Every code

The table is generated from the source, so it cannot fall behind it.

- **Class** is what the client is sent
- **Message** is the sentence the error is built with, `%s` and the like standing where a
  value goes; "computed" means it is put together where the error is returned. A storefront
  never sees the message of an `INTERNAL` or `UNAVAILABLE` error
- **Can answer** names the API whose resolvers can reach the package that declares the code.
  It is read from imports, so it says what is possible, not what happens: most of the
  backend is in reach of both APIs
- **Shopper** marks the codes a storefront is expected to word in every language it ships.
  The list is kept in `apps/backend/core/graph/front/shopper_codes.go`, and
  `packages/storefront-core/errors/codes.gen.ts` is generated from it. Adding a code to the
  list fails the template's tests until every language has a sentence for it

<!-- BEGIN GENERATED ERROR CODES -->
<!-- Generated by cmd/docsref via skelet gen. Edits here are overwritten. -->

906 codes, 182 of them on the shopper list.

| Code | Class | Message | Can answer | Shopper | Declared in |
|---|---|---|---|---|---|
| `ACCOUNT_DISABLED` | UNAUTHENTICATED | account is disabled | admin, storefront | yes | `core/internal/admin`, `core/internal/customer` |
| `ACCOUNT_LOCKED` | TOO_MANY_REQUESTS | too many failed login attempts; please try again later | admin, storefront | yes | `core/lib/auth` |
| `ADDRESS_INVALID` | VALIDATION | address is missing or incomplete<br>first name, last name, street, city, postal code and country are required | admin, storefront | yes | `core/graph/front`, `core/internal/order` |
| `ADDRESS_NOT_FOUND` | NOT_FOUND | address not found<br>address not found in the customer's address book | admin, storefront | yes | `core/internal/customer`, `core/internal/order` |
| `ADDRESS_VALIDATION_UNAVAILABLE` | UNAVAILABLE | address validation is unavailable | admin, storefront | yes | `core/internal/address` |
| `ADMIN_ACTION_INVALID_ARGS` | VALIDATION | invalid action arguments | admin, storefront |  | `core/internal/adminaction` |
| `ADMIN_ACTION_UNKNOWN` | NOT_FOUND | unknown admin action | admin, storefront |  | `core/internal/adminaction` |
| `ADMIN_EMAIL_TAKEN` | CONFLICT | an admin with this email already exists | admin, storefront |  | `core/internal/admin` |
| `ADMIN_NOT_FOUND` | NOT_FOUND | admin not found | admin, storefront |  | `core/internal/admin` |
| `ADMIN_ONLY` | FORBIDDEN | this needs a signed-in admin - integration tokens can't use it | admin, storefront |  | `core/lib/auth` |
| `ADMIN_SELF_EDIT` | VALIDATION | a role you hold needs another admin to change<br>deleting your own account needs another admin<br>your own roles and active flag need another admin to change | admin |  | `core/graph/admin` |
| `ADMIN_SESSION_KEY_MISSING` | INTERNAL | ADMIN_JWT_SECRET is not set | admin, storefront |  | `core/lib/auth` |
| `AGGREGATE_KEY_MISSING` | UNAVAILABLE | no key for aggregate events - set SIGNALS_SERVICE_SECRET | Signals |  | `signals/internal/analytics` |
| `AI_ACTIVITY_INVALID` | VALIDATION | aiactivity: invalid activity | Signals |  | `signals/internal/aiactivity` |
| `AI_DISABLED` | UNAVAILABLE | ai: disabled on this server (AI_ENABLED=false)<br>ai: embeddings are off | admin, storefront |  | `core/internal/ai` |
| `AI_EMBEDDING_REFUSED` | VALIDATION | ai: the embedding provider refused the request | admin, storefront |  | `core/internal/ai` |
| `AI_EMBEDDING_SIZE` | VALIDATION | ai: the embedding model answers in a different size | admin, storefront |  | `core/internal/ai` |
| `AI_NOT_CONFIGURED` | UNAVAILABLE | ai: not configured (enable AI and set a provider + API key in Settings → AI) | admin, storefront |  | `core/internal/ai` |
| `AI_PROVIDER_ERROR` | UNAVAILABLE | ai: embeddings %d from %s: %s<br>the AI service had a problem - please try again in a moment | admin, storefront |  | `core/graph/admin`, `core/internal/ai` |
| `AI_REFUSED` | VALIDATION | ai: the model declined this request | admin, storefront |  | `core/internal/ai` |
| `AI_REPLY_TRUNCATED` | UNAVAILABLE | ai: the reply hit its length limit before it finished | admin, storefront |  | `core/internal/ai` |
| `ALREADY_REVIEWED` | CONFLICT | review: customer already reviewed this product | admin, storefront | yes | `core/internal/review` |
| `ANALYTICS_UNAVAILABLE` | UNAVAILABLE | the analytics store could not be reached | admin, storefront |  | `core/lib/apperr` |
| `ARCHIVE_NOT_CONFIGURED` | UNAVAILABLE | retention_action is archive but no archive destination is configured - set the BACKUP_S3_* environment variables or switch back to prune | Signals |  | `signals/internal/archivefile` |
| `ASSISTANT_BUSY` | CONFLICT | the assistant is still answering your last message | admin, storefront | yes | `core/internal/shoptools` |
| `ASSISTANT_MESSAGE_INVALID` | VALIDATION | a message to the assistant is empty or too long | admin, storefront | yes | `core/internal/shoptools` |
| `ASSISTANT_RATE_LIMITED` | TOO_MANY_REQUESTS | you're sending messages too quickly - wait a moment and try again | admin, storefront | yes | `core/internal/shoptools` |
| `ASSISTANT_UNAVAILABLE` | UNAVAILABLE | the shopping assistant isn't available right now | admin, storefront | yes | `core/internal/shoptools` |
| `ATTRIBUTE_ASSIGNMENT_NOT_FOUND` | NOT_FOUND | attribute is not assigned to product type | admin, storefront |  | `core/internal/catalog` |
| `ATTRIBUTE_GROUP_NAME_TAKEN` | CONFLICT | an attribute group with this name already exists on the product type | admin, storefront |  | `core/internal/catalog` |
| `ATTRIBUTE_GROUP_NOT_FOUND` | NOT_FOUND | attribute group not found | admin, storefront |  | `core/internal/catalog` |
| `ATTRIBUTE_GROUP_WRONG_TYPE` | VALIDATION | attribute group belongs to a different product type | admin, storefront |  | `core/internal/catalog` |
| `ATTRIBUTE_NOT_ASSIGNED_TO_TYPE` | VALIDATION | attribute is not assigned to this product type | admin, storefront |  | `core/internal/catalog` |
| `ATTRIBUTE_NOT_FOUND` | NOT_FOUND | attribute not found | admin, storefront |  | `core/internal/catalog` |
| `ATTRIBUTE_NOT_REFERENCE` | VALIDATION | attribute is not a reference type | admin, storefront |  | `core/internal/catalog` |
| `ATTRIBUTE_NOT_TRANSLATABLE` | VALIDATION | only plain_text scalar attribute values are translatable | admin, storefront |  | `core/internal/catalog` |
| `ATTRIBUTE_USED_AS_CONFIGURABLE_OPTION` | CONFLICT | attribute is used as a configurable option on one or more products | admin, storefront |  | `core/internal/catalog` |
| `ATTRIBUTE_VALUE_IS_DEFAULT` | CONFLICT | attribute value is referenced as the attribute's default - clear the default first | admin, storefront |  | `core/internal/catalog` |
| `ATTRIBUTE_VALUE_MISMATCH` | VALIDATION | attribute value does not belong to this attribute | admin, storefront |  | `core/internal/catalog` |
| `ATTRIBUTE_VALUE_NOT_FOUND` | NOT_FOUND | attribute value not found | admin, storefront |  | `core/internal/catalog` |
| `BACK_IN_STOCK_INVALID_EMAIL` | VALIDATION | not a valid email address | admin, storefront |  | `core/internal/backinstock` |
| `BACK_IN_STOCK_NOT_SOLD_HERE` | NOT_FOUND | product is not sold on this store | admin, storefront |  | `core/internal/backinstock` |
| `BACK_IN_STOCK_TOO_MANY_REQUESTS` | TOO_MANY_REQUESTS | too many back-in-stock requests for this address | admin, storefront |  | `core/internal/backinstock` |
| `BEACON_NOT_A_BATCH` | VALIDATION | not a collect batch | Signals |  | `signals/internal/beaconhttp` |
| `BLOG_AUTHOR_CONTENT_NOT_FOUND` | NOT_FOUND | blog author content not found for this locale | admin, storefront |  | `core/internal/blog` |
| `BLOG_AUTHOR_NOT_FOUND` | NOT_FOUND | blog author not found | admin, storefront |  | `core/internal/blog` |
| `BLOG_CATEGORY_CONTENT_NOT_FOUND` | NOT_FOUND | blog category content not found for this locale | admin, storefront |  | `core/internal/blog` |
| `BLOG_CATEGORY_HAS_CHILDREN` | CONFLICT | blog category has subcategories | admin, storefront |  | `core/internal/blog` |
| `BLOG_CATEGORY_HAS_POSTS` | CONFLICT | blog category has posts assigned | admin, storefront |  | `core/internal/blog` |
| `BLOG_CATEGORY_NOT_FOUND` | NOT_FOUND | blog category not found | admin, storefront |  | `core/internal/blog` |
| `BLOG_INVALID_SLUG` | VALIDATION | invalid slug | admin, storefront |  | `core/internal/blog` |
| `BLOG_INVALID_STATUS` | VALIDATION | invalid post status | admin, storefront |  | `core/internal/blog` |
| `BLOG_POST_CONTENT_NOT_FOUND` | NOT_FOUND | blog post content not found for this locale | admin, storefront |  | `core/internal/blog` |
| `BLOG_POST_NOT_FOUND` | NOT_FOUND | blog post not found | admin, storefront |  | `core/internal/blog` |
| `BLOG_PUBLISHED_AT_REQUIRED` | VALIDATION | published_at is required for scheduled and published posts | admin, storefront |  | `core/internal/blog` |
| `BLOG_SCHEDULED_IN_PAST` | VALIDATION | scheduled publish time must be in the future | admin, storefront |  | `core/internal/blog` |
| `BLOG_SLUG_TAKEN` | CONFLICT | slug already in use | admin, storefront |  | `core/internal/blog` |
| `BLOG_TAG_CONTENT_NOT_FOUND` | NOT_FOUND | blog tag content not found for this locale | admin, storefront |  | `core/internal/blog` |
| `BLOG_TAG_NOT_FOUND` | NOT_FOUND | blog tag not found | admin, storefront |  | `core/internal/blog` |
| `BOARD_FORBIDDEN` | FORBIDDEN | you can't do that on this board | Signals |  | `signals/internal/board` |
| `BOARD_INVALID` | VALIDATION | invalid board | Signals |  | `signals/internal/board` |
| `BOARD_NOT_FOUND` | NOT_FOUND | board not found | Signals |  | `signals/internal/board` |
| `BOARD_OWNER_INVALID` | VALIDATION | a board can only be handed to an active admin who can open boards on this shop | admin |  | `core/graph/admin` |
| `BOARD_STALE` | CONFLICT | the board was saved by someone else since you opened it - reload it and make your change again | Signals |  | `signals/internal/board` |
| `BUNDLE_CHANGED` | VALIDATION | bundle changed since it was added to the cart | admin, storefront | yes | `core/internal/cart` |
| `BUNDLE_CONFIGURABLE_DEFAULT` | VALIDATION | a configurable bundle selection can't be a default - the customer picks its variant | admin, storefront |  | `core/internal/catalog` |
| `BUNDLE_DEFAULTS_EXCEED_MAX` | VALIDATION | bundle option has more default selections than max_selections allows | admin, storefront |  | `core/internal/catalog` |
| `BUNDLE_EDIT_EMPTY` | VALIDATION | a bundle edit has to name one change | admin |  | `core/graph/admin` |
| `BUNDLE_MULTI_DEFAULT_ON_SINGLE` | VALIDATION | single-select bundle options accept at most one default selection | admin, storefront |  | `core/internal/catalog` |
| `BUNDLE_OPTION_NOT_FOUND` | NOT_FOUND | bundle option not found | admin, storefront |  | `core/internal/catalog` |
| `BUNDLE_OPTION_UNKNOWN` | VALIDATION | bundle option does not belong to this bundle | admin, storefront | yes | `core/internal/cart` |
| `BUNDLE_PARENT_NOT_BUNDLE` | VALIDATION | bundle options can only be defined on products of kind BUNDLE | admin, storefront |  | `core/internal/catalog` |
| `BUNDLE_SELECTION_CARDINALITY` | VALIDATION | bundle option does not allow this many selections | admin, storefront | yes | `core/internal/cart`, `core/internal/catalog` |
| `BUNDLE_SELECTION_DISCOUNT` | VALIDATION | a bundle selection's discount must be 0-100 percent | admin, storefront |  | `core/internal/catalog` |
| `BUNDLE_SELECTION_DUPLICATE` | CONFLICT | this product is already a selection on the option | admin, storefront |  | `core/internal/catalog` |
| `BUNDLE_SELECTION_INVALID` | VALIDATION | bundle selection does not belong to this bundle | admin, storefront | yes | `core/internal/cart`, `core/internal/catalog` |
| `BUNDLE_SELECTION_IS_PARENT` | VALIDATION | a bundle cannot include itself as a selection | admin, storefront |  | `core/internal/catalog` |
| `BUNDLE_SELECTION_MISSING` | VALIDATION | bundle requires a selection for a required option | admin, storefront | yes | `core/internal/cart`, `core/internal/catalog` |
| `BUNDLE_SELECTION_NOT_FOUND` | NOT_FOUND | bundle selection not found | admin, storefront |  | `core/internal/catalog` |
| `BUNDLE_SELECTION_NOT_SIMPLE` | VALIDATION | bundle selections must reference SIMPLE or CONFIGURABLE products | admin, storefront |  | `core/internal/catalog` |
| `BUNDLE_VARIANT_MISSING` | VALIDATION | bundle selection needs one of its variants picked | admin, storefront | yes | `core/internal/cart` |
| `BUSINESS_ID_FIELD_INVALID` | VALIDATION | invalid company ID field | admin, storefront |  | `core/internal/country` |
| `CACHE_UNAVAILABLE` | UNAVAILABLE | the cache could not be reached | admin, storefront |  | `core/lib/apperr` |
| `CAMPAIGN_INVALID` | VALIDATION | invalid campaign | Signals |  | `signals/internal/campaign` |
| `CAMPAIGN_NOT_FOUND` | NOT_FOUND | campaign not found | Signals |  | `signals/internal/campaign` |
| `CAMPAIGN_TEST_SEND_FAILED` | UNAVAILABLE | test send failed | Signals |  | `signals/internal/campaign` |
| `CAMPAIGN_WRONG_STATE` | CONFLICT | campaign can't do that in its current state | Signals |  | `signals/internal/campaign` |
| `CANNOT_ADD_SELF_AS_CHILD` | VALIDATION | a product cannot be its own child | admin, storefront |  | `core/internal/catalog` |
| `CANNOT_DELETE_DEFAULT_LOCALE` | CONFLICT | cannot delete default-locale content while translations exist | admin, storefront |  | `core/internal/catalog` |
| `CART_ADD_ON_REQUIRED` | VALIDATION | this item is part of another in the cart and can't be removed on its own - remove that one instead | admin, storefront | yes | `core/internal/cart` |
| `CART_ALREADY_CONVERTED` | CONFLICT | cart already converted | admin, storefront | yes | `core/internal/cart` |
| `CART_CUSTOM_LINE_NAME_REQUIRED` | VALIDATION | a custom line needs a name | admin, storefront |  | `core/internal/cart` |
| `CART_DUPLICATE_ONTO_SOURCE` | VALIDATION | a cart can't be duplicated onto itself | admin, storefront |  | `core/internal/cart` |
| `CART_EMAIL_INVALID` | VALIDATION | a valid email is required | admin, storefront | yes | `core/internal/cart` |
| `CART_EMPTY` | VALIDATION | cart is empty | admin, storefront | yes | `core/internal/order` |
| `CART_FORBIDDEN` | FORBIDDEN | cart belongs to another customer<br>cart not found or not accessible | admin, storefront | yes | `core/internal/cart`, `core/internal/order` |
| `CART_HANDOFF_EMPTY` | VALIDATION | there's nothing in this cart to check out | admin, storefront |  | `core/internal/cart` |
| `CART_HANDOFF_EXPIRED` | CONFLICT | this checkout link has expired | admin, storefront | yes | `core/internal/cart` |
| `CART_HANDOFF_INVALID` | NOT_FOUND | this checkout link is not valid | admin, storefront | yes | `core/internal/cart` |
| `CART_INSUFFICIENT_STOCK` | CONFLICT | only %g left in stock | admin, storefront | yes | `core/internal/inventory` |
| `CART_LINE_CONFIGURED` | CONFLICT | this item is in your cart with a configuration - adjust its quantity from the cart | admin, storefront | yes | `core/internal/cart` |
| `CART_LINE_FOLLOWS_PARENT` | VALIDATION | this item goes with another in the cart - change that one instead | admin, storefront | yes | `core/internal/cart` |
| `CART_LINE_NOT_FOUND` | NOT_FOUND | cart line not found | admin, storefront | yes | `core/internal/cart` |
| `CART_LINE_NOT_SAVEABLE` | VALIDATION | bundle and configured items can't be saved for later yet | admin, storefront | yes | `core/internal/cart` |
| `CART_LINE_PRICE_QUANTITY` | VALIDATION | this price is for fewer of the item | admin, storefront |  | `core/internal/cart` |
| `CART_LINE_PRICE_REASON_REQUIRED` | VALIDATION | say why the price is being set | admin, storefront |  | `core/internal/cart` |
| `CART_LINE_PRICE_TOO_LOW` | VALIDATION | that is below the lowest price that can be set on this line | admin, storefront |  | `core/internal/cart` |
| `CART_NOTE_TOO_LONG` | VALIDATION | the note is too long | admin, storefront | yes | `core/internal/cart` |
| `CART_NOT_ACTIVE` | CONFLICT | cart is no longer active | admin, storefront | yes | `core/internal/cart` |
| `CART_NOT_FOUND` | NOT_FOUND | cart not found | admin, storefront |  | `core/internal/cart` |
| `CART_NOT_OFFER` | VALIDATION | this cart is not an offer | admin, storefront |  | `core/internal/cart` |
| `CART_OFFER_ACCOUNT_NEEDS_CUSTOMER` | VALIDATION | only an offer for a customer can show in their account | admin, storefront |  | `core/internal/cart` |
| `CART_OFFER_ADDRESS_INCOMPLETE` | VALIDATION | the ... | admin |  | `core/graph/admin` |
| `CART_OFFER_DELIVERY_UNAVAILABLE` | UNAVAILABLE | deliveries can't be chosen here | admin |  | `core/graph/admin` |
| `CART_OFFER_EXPIRED` | CONFLICT | this offer has expired | admin, storefront | yes | `core/internal/cart` |
| `CART_OFFER_EXPIRY_INVALID` | VALIDATION | the offer must expire in the future | admin, storefront |  | `core/internal/cart` |
| `CART_OFFER_LINE_PRICE_INVALID` | VALIDATION | the price can't be set | admin, storefront |  | `core/internal/cart` |
| `CART_OFFER_LINK_INVALID` | VALIDATION | this offer link is not valid | admin, storefront | yes | `core/internal/cart` |
| `CART_OFFER_LOCKED` | VALIDATION | this part of the offer can't be changed | admin, storefront | yes | `core/internal/cart` |
| `CART_OFFER_LOCK_EMPTY` | VALIDATION | fill in the ... | admin |  | `core/graph/admin` |
| `CART_OFFER_LOCK_NOT_APPLICABLE` | VALIDATION | shipping and delivery can't be locked on a cart that doesn't ship | admin, storefront |  | `core/internal/cart` |
| `CART_OFFER_LOCK_UNKNOWN` | VALIDATION | unknown offer lock | admin, storefront |  | `core/internal/cart` |
| `CART_OFFER_MAIL_UNAVAILABLE` | UNAVAILABLE | offer emails aren't configured | admin |  | `core/graph/admin` |
| `CART_OFFER_MESSAGE_TOO_LONG` | VALIDATION | the offer message is too long | admin, storefront |  | `core/internal/cart` |
| `CART_OFFER_NO_LINK` | VALIDATION | the channel has no public URL to link the offer to - set one on the channel first | admin |  | `core/graph/admin` |
| `CART_OFFER_NO_RECIPIENT` | VALIDATION | the offer has no email to send to | admin |  | `core/graph/admin` |
| `CART_OFFER_OTHER_ACCOUNT` | FORBIDDEN | this offer was sent to a different account - sign in with the account it was sent to | admin, storefront | yes | `core/internal/cart` |
| `CART_OFFER_PAYMENT_NOT_ALLOWED` | VALIDATION | this payment method isn't available for this offer | admin, storefront | yes | `core/internal/cart` |
| `CART_OFFER_RECIPIENT_REQUIRED` | VALIDATION | an offer needs a customer or an email | admin, storefront |  | `core/internal/cart` |
| `CART_OFFER_REVOKED` | CONFLICT | this offer is no longer available | admin, storefront | yes | `core/internal/cart` |
| `CART_REQUIRED` | VALIDATION | a cart id is required for guest checkout<br>a cart is required | admin, storefront |  | `core/graph/front`, `core/internal/order` |
| `CART_STORE_MISMATCH` | NOT_FOUND | cart store mismatch | admin, storefront |  | `core/internal/cart` |
| `CART_WRONG_STORE` | VALIDATION | cart belongs to a different store | admin, storefront |  | `core/internal/order` |
| `CATEGORY_CONTENT_NOT_FOUND` | NOT_FOUND | category content not found for this locale | admin, storefront |  | `core/internal/catalog` |
| `CATEGORY_COVER_NOT_PENDING` | CONFLICT | category cover is not pending | admin, storefront |  | `core/internal/catalog` |
| `CATEGORY_CYCLE` | VALIDATION | a category cannot be moved under itself or one of its descendants | admin, storefront |  | `core/internal/catalog` |
| `CATEGORY_HAS_CHILDREN` | CONFLICT | category has subcategories | admin, storefront |  | `core/internal/catalog` |
| `CATEGORY_HAS_PRODUCTS` | CONFLICT | category has products assigned | admin, storefront |  | `core/internal/catalog` |
| `CATEGORY_NOT_FOUND` | NOT_FOUND | category not found | admin, storefront |  | `core/internal/catalog` |
| `CATEGORY_NO_COVER` | CONFLICT | category has no cover image | admin, storefront |  | `core/internal/catalog` |
| `CATEGORY_PRODUCT_NOT_FOUND` | NOT_FOUND | product is not in this category | admin, storefront |  | `core/internal/catalog` |
| `CATEGORY_SLUG_TAKEN` | CONFLICT | category slug already in use | admin, storefront |  | `core/internal/catalog` |
| `CATEGORY_STORE_LISTING_NOT_FOUND` | NOT_FOUND | category store listing not found | admin, storefront |  | `core/internal/catalog` |
| `CATEGORY_TOO_DEEP` | VALIDATION | category tree would exceed the maximum depth | admin, storefront |  | `core/internal/catalog` |
| `CHANNEL_DEFAULT_DEACTIVATE` | CONFLICT | the default channel cannot be deactivated; make another channel the default first | admin, storefront |  | `core/internal/channel` |
| `CHANNEL_DEFAULT_INACTIVE` | CONFLICT | an inactive channel cannot be the default; activate it first | admin, storefront |  | `core/internal/channel` |
| `CHANNEL_INVALID_CURRENCY` | VALIDATION | currency_code must be a 3-letter ISO 4217 code | admin, storefront |  | `core/internal/channel` |
| `CHANNEL_INVALID_PUBLIC_URL` | VALIDATION | public URL must be empty or an absolute http(s) URL with a host and no credentials, query or fragment | admin, storefront |  | `core/internal/channel` |
| `CHANNEL_INVALID_SLUG` | VALIDATION | slug must be 1-64 lowercase letters, digits, hyphens or underscores | admin, storefront |  | `core/internal/channel` |
| `CHANNEL_IN_USE` | CONFLICT | channel still has orders, listings, carts or gift cards; reassign or remove them first | admin, storefront |  | `core/internal/channel` |
| `CHANNEL_METADATA_TOO_LARGE` | VALIDATION | channel metadata allows at most 50 keys and 1024 characters per value | admin, storefront |  | `core/internal/channel` |
| `CHANNEL_NAME_REQUIRED` | VALIDATION | channel name is required | admin, storefront |  | `core/internal/channel` |
| `CHANNEL_NOT_FOUND` | NOT_FOUND | channel not found | admin, storefront |  | `core/internal/channel` |
| `CHANNEL_SLUG_TAKEN` | CONFLICT | channel slug already in use | admin, storefront |  | `core/internal/channel` |
| `CHANNEL_STOREFRONT_HOST_TAKEN` | CONFLICT | another channel already serves this storefront host | admin, storefront |  | `core/internal/channel` |
| `CHAT_CONVERSATION_NOT_FOUND` | NOT_FOUND | ai: conversation not found | admin, storefront |  | `core/internal/ai` |
| `CHAT_HISTORY_UNAVAILABLE` | UNAVAILABLE | conversation history not available | admin |  | `core/graph/admin` |
| `CHAT_INVALID_ROLE` | VALIDATION | ai: chat message role must be user or assistant | admin, storefront |  | `core/internal/ai` |
| `CHAT_MESSAGE_TOO_LONG` | VALIDATION | ai: chat message is too long | admin, storefront |  | `core/internal/ai` |
| `CHECKOUT_ADDRESS_CHOICE` | VALIDATION | give either a saved address or a new one | storefront |  | `core/graph/front` |
| `CHECKOUT_BILLING_ADDRESS_REQUIRED` | VALIDATION | enter a billing address | admin, storefront | yes | `core/graph/front`, `core/internal/delivery` |
| `CHECKOUT_BUSINESS_ID_INVALID` | VALIDATION | check the ... | storefront | yes | `core/graph/front` |
| `CHECKOUT_BUSINESS_ID_REQUIRED` | VALIDATION | enter the ...<br>enter the company's identification numbers | storefront | yes | `core/graph/front` |
| `CHECKOUT_COMPANY_REQUIRED` | VALIDATION | enter the company name | storefront | yes | `core/graph/front` |
| `CHECKOUT_CONFLICT` | CONFLICT | the checkout changed while this step was saving - reload and try again | admin, storefront | yes | `core/internal/cart` |
| `CHECKOUT_DELIVERY_GROUP_UNKNOWN` | VALIDATION | those items are no longer grouped that way - choose the delivery again | storefront | yes | `core/graph/front` |
| `CHECKOUT_DELIVERY_OPTION_REQUIRED` | VALIDATION | choose how to deliver these items first | storefront | yes | `core/graph/front` |
| `CHECKOUT_DELIVERY_POINT_REQUIRED` | VALIDATION | computed | admin, storefront | yes | `core/internal/delivery` |
| `CHECKOUT_DELIVERY_POINT_UNSUPPORTED` | VALIDATION | this delivery doesn't take a pickup point | storefront |  | `core/graph/front` |
| `CHECKOUT_DELIVERY_UNAVAILABLE` | VALIDATION | computed | admin, storefront | yes | `core/internal/delivery` |
| `CHECKOUT_DESTINATION_REQUIRED` | VALIDATION | enter where the order is going first | storefront | yes | `core/graph/front` |
| `CHECKOUT_EMAIL_REQUIRED` | VALIDATION | enter an email address | admin, storefront | yes | `core/graph/front`, `core/internal/delivery` |
| `CHECKOUT_FIELD_INVALID` | VALIDATION | the %s %s | admin, storefront | yes | `core/internal/plugin` |
| `CHECKOUT_FIELD_REQUIRED` | VALIDATION | computed | admin, storefront | yes | `core/internal/plugin` |
| `CHECKOUT_FIELD_TOO_LONG` | VALIDATION | the %s is too long - at most %d characters | admin, storefront | yes | `core/graph/front`, `core/internal/plugin` |
| `CHECKOUT_PAYMENT_REQUIRED` | VALIDATION | computed | admin, storefront | yes | `core/internal/delivery` |
| `CHECKOUT_PHONE_REQUIRED` | VALIDATION | enter a phone number | admin, storefront | yes | `core/graph/front`, `core/internal/delivery` |
| `CHECKOUT_PICKUP_CONTACT_REQUIRED` | VALIDATION | enter who will collect the order | admin, storefront | yes | `core/graph/front`, `core/internal/delivery` |
| `CHECKOUT_POSTAL_CODE_REQUIRED` | VALIDATION | enter a postcode | storefront | yes | `core/graph/front` |
| `CHECKOUT_REJECTED` | VALIDATION | checkout rejected: ... | admin, storefront |  | `core/internal/order` |
| `CHECKOUT_SETTINGS_INVALID` | VALIDATION | the checkout settings couldn't be read | admin |  | `core/graph/admin` |
| `CHECKOUT_SHIPPING_ADDRESS_REQUIRED` | VALIDATION | enter a shipping address | admin, storefront | yes | `core/graph/front`, `core/internal/delivery` |
| `CHECKOUT_SHIPPING_METHOD_REQUIRED` | VALIDATION | computed | admin, storefront | yes | `core/internal/delivery` |
| `CHECKOUT_TEXT_EMPTY` | VALIDATION | a translation needs some wording | admin, storefront |  | `core/internal/checkouttext` |
| `CHECKOUT_TEXT_LOCALE_DUPLICATE` | VALIDATION | a locale can be translated once | admin, storefront |  | `core/internal/checkouttext` |
| `CHECKOUT_TEXT_LOCALE_REQUIRED` | VALIDATION | a translation needs a locale | admin, storefront |  | `core/internal/checkouttext` |
| `CHECKOUT_TEXT_PAYMENT_METHOD_NOT_SET_UP` | VALIDATION | enable the payment method on this channel before translating it | admin, storefront |  | `core/internal/checkouttext` |
| `CHECKOUT_TEXT_SUBJECT_UNKNOWN` | VALIDATION | unknown checkout text subject | admin, storefront |  | `core/internal/checkouttext` |
| `CHECKOUT_TOTAL_CHANGED` | CONFLICT | the order total changed since it was shown - check it and place the order again | admin, storefront | yes | `core/internal/order` |
| `CHILD_MISSING_CONFIGURABLE_OPTIONS` | VALIDATION | child product is missing values for one or more configurable option attributes | admin, storefront |  | `core/internal/catalog` |
| `CHILD_NOT_SIMPLE` | VALIDATION | only 'simple' products can be linked as children of a configurable | admin, storefront |  | `core/internal/catalog` |
| `CHILD_PRODUCT_TYPE_MISMATCH` | VALIDATION | child product must have the same product type as the parent | admin, storefront |  | `core/internal/catalog` |
| `CMS_ADMIN_REQUIRED` | UNAUTHENTICATED | an authenticated admin is required | admin, storefront |  | `core/internal/cms` |
| `CMS_APPROVAL_REQUIRED` | CONFLICT | page must be approved before it can be published | admin, storefront |  | `core/internal/cms` |
| `CMS_ATTRIBUTE_GROUP_NOT_FOUND` | NOT_FOUND | cms attribute group not found | admin, storefront |  | `core/internal/cms` |
| `CMS_ATTRIBUTE_IN_USE` | CONFLICT | attribute is assigned to one or more page types | admin, storefront |  | `core/internal/cms` |
| `CMS_ATTRIBUTE_NOT_FOUND` | NOT_FOUND | cms attribute not found | admin, storefront |  | `core/internal/cms` |
| `CMS_ATTRIBUTE_VALUE_IN_USE` | CONFLICT | attribute value is selected on one or more pages | admin, storefront |  | `core/internal/cms` |
| `CMS_ATTRIBUTE_VALUE_NOT_FOUND` | NOT_FOUND | cms attribute value not found | admin, storefront |  | `core/internal/cms` |
| `CMS_BLOCK_TYPE_NOT_FOUND` | NOT_FOUND | cms block type not found | admin, storefront |  | `core/internal/cms` |
| `CMS_CHANNEL_NOT_FOUND` | NOT_FOUND | channel not found | admin, storefront |  | `core/internal/cms` |
| `CMS_COMMENT_NOT_FOUND` | NOT_FOUND | cms page comment not found | admin, storefront |  | `core/internal/cms` |
| `CMS_INVALID_BLOCK_DOCUMENT` | VALIDATION | invalid block document | admin, storefront |  | `core/internal/blockkit` |
| `CMS_INVALID_FIELD_VALUE` | VALIDATION | invalid field value | admin, storefront |  | `core/internal/cms` |
| `CMS_INVALID_INPUT_TYPE` | VALIDATION | invalid input type | admin, storefront |  | `core/internal/cms` |
| `CMS_INVALID_RELATIONSHIP` | VALIDATION | invalid relationship target | admin, storefront |  | `core/internal/cms` |
| `CMS_INVALID_SLUG` | VALIDATION | invalid slug | admin, storefront |  | `core/internal/cms` |
| `CMS_PAGE_CONTENT_NOT_FOUND` | NOT_FOUND | cms page content not found for this locale | admin, storefront |  | `core/internal/cms` |
| `CMS_PAGE_CYCLE` | VALIDATION | a page cannot be nested under itself or its own descendant | admin, storefront |  | `core/internal/cms` |
| `CMS_PAGE_HAS_CHILDREN` | CONFLICT | page has child pages | admin, storefront |  | `core/internal/cms` |
| `CMS_PAGE_NOT_FOUND` | NOT_FOUND | cms page not found | admin, storefront |  | `core/internal/cms` |
| `CMS_PAGE_NOT_IN_REVIEW` | CONFLICT | page is not in review | admin, storefront |  | `core/internal/cms` |
| `CMS_PAGE_TOO_DEEP` | VALIDATION | page nesting is too deep | admin, storefront |  | `core/internal/cms` |
| `CMS_PAGE_TYPE_HAS_PAGES` | CONFLICT | page type has pages | admin, storefront |  | `core/internal/cms` |
| `CMS_PAGE_TYPE_IS_SYSTEM` | CONFLICT | system page types cannot be deleted | admin, storefront |  | `core/internal/cms` |
| `CMS_PAGE_TYPE_NOT_FOUND` | NOT_FOUND | cms page type not found | admin, storefront |  | `core/internal/cms` |
| `CMS_REQUIRED_FIELD_MISSING` | VALIDATION | required field is missing | admin, storefront |  | `core/internal/cms` |
| `CMS_RESERVED_BLOCK_KEY` | VALIDATION | block type key is reserved by a built-in block | admin, storefront |  | `core/internal/cms` |
| `CMS_REVISION_NOT_FOUND` | NOT_FOUND | cms page revision not found | admin, storefront |  | `core/internal/cms` |
| `CMS_SELF_APPROVAL` | FORBIDDEN | a page cannot be approved by the admin who submitted it | admin, storefront |  | `core/internal/cms` |
| `CMS_SINGLETON_EXISTS` | CONFLICT | a page of this singleton type already exists | admin, storefront |  | `core/internal/cms` |
| `CMS_SLUG_TAKEN` | CONFLICT | slug already in use | admin, storefront |  | `core/internal/cms` |
| `CMS_SNIPPET_NOT_FOUND` | NOT_FOUND | cms snippet not found | admin, storefront |  | `core/internal/cms` |
| `CMS_TAG_NOT_FOUND` | NOT_FOUND | cms tag not found | admin, storefront |  | `core/internal/cms` |
| `CMS_URL_PATH_CONFLICT` | CONFLICT | url path already in use | admin, storefront |  | `core/internal/cms` |
| `CMS_VALUES_NOT_APPLICABLE` | VALIDATION | attribute does not accept select values | admin, storefront |  | `core/internal/cms` |
| `COLLECTION_CONTENT_NOT_FOUND` | NOT_FOUND | collection content not found for this locale | admin, storefront |  | `core/internal/catalog` |
| `COLLECTION_COVER_NOT_PENDING` | CONFLICT | collection cover is not pending | admin, storefront |  | `core/internal/catalog` |
| `COLLECTION_NOT_FOUND` | NOT_FOUND | collection not found | admin, storefront |  | `core/internal/catalog` |
| `COLLECTION_NO_COVER` | CONFLICT | collection has no cover image | admin, storefront |  | `core/internal/catalog` |
| `COLLECTION_PRODUCT_ALREADY_ADDED` | CONFLICT | product is already in this collection | admin, storefront |  | `core/internal/catalog` |
| `COLLECTION_PRODUCT_NOT_FOUND` | NOT_FOUND | product is not in this collection | admin, storefront |  | `core/internal/catalog` |
| `COMPANY_REVIEWS_DISABLED` | FORBIDDEN | company reviews are not collected here | admin, storefront | yes | `core/internal/companyreview` |
| `COMPANY_REVIEW_ASPECT_IN_USE` | CONFLICT | this aspect has ratings and can't be deleted - retire it instead | admin, storefront |  | `core/internal/companyreview` |
| `COMPANY_REVIEW_ASPECT_LABEL_REQUIRED` | VALIDATION | an aspect needs a label in the channel's default language | admin, storefront |  | `core/internal/companyreview` |
| `COMPANY_REVIEW_ASPECT_REQUIRED` | VALIDATION | a required aspect has no rating | admin, storefront | yes | `core/internal/companyreview` |
| `COMPANY_REVIEW_FIELD_TOO_LONG` | VALIDATION | this text is too long | admin, storefront | yes | `core/internal/companyreview` |
| `COMPANY_REVIEW_NOT_APPROVED` | CONFLICT | only a published review can be answered | admin, storefront |  | `core/internal/companyreview` |
| `COMPANY_REVIEW_NOT_FOUND` | NOT_FOUND | company review not found | admin, storefront |  | `core/internal/companyreview` |
| `COMPANY_REVIEW_ORDER_NOT_ELIGIBLE` | FORBIDDEN | this order can't be reviewed | admin, storefront | yes | `core/internal/companyreview` |
| `COMPANY_REVIEW_PURCHASE_REQUIRED` | FORBIDDEN | a review can be written once an order has been fulfilled | admin, storefront | yes | `core/internal/companyreview` |
| `COMPANY_REVIEW_RATING_REQUIRED` | VALIDATION | a rating is from 1 to 5 | admin, storefront | yes | `core/internal/companyreview` |
| `COMPANY_REVIEW_SIGN_IN_REQUIRED` | UNAUTHENTICATED | sign in, or open your order, to write a review | admin, storefront | yes | `core/internal/companyreview` |
| `COMPANY_REVIEW_TOO_MANY_ASPECTS` | VALIDATION | a channel can ask about at most 10 aspects at once | admin, storefront |  | `core/internal/companyreview` |
| `COMPANY_REVIEW_UNKNOWN_ASPECT` | VALIDATION | this aspect is not one this channel asks about | admin, storefront | yes | `core/internal/companyreview` |
| `CONFIGURABLE_NEEDS_OPTION` | VALIDATION | attribute-mode configurable requires at least one configurable option before children can be added | admin, storefront |  | `core/internal/catalog` |
| `CONFIGURABLE_OPTIONS_LOCKED` | CONFLICT | cannot change configurable options while children are linked; remove all children first | admin, storefront |  | `core/internal/catalog` |
| `CONFIGURABLE_OPTION_NOT_ASSIGNED` | VALIDATION | configurable option attribute is not assigned to this product type | admin, storefront |  | `core/internal/catalog` |
| `CONFIGURABLE_OPTION_NOT_SELECTABLE` | VALIDATION | configurable option attributes must be selectable (dropdown, multiselect, or swatch) | admin, storefront |  | `core/internal/catalog` |
| `CONFIG_CIPHER_UNAVAILABLE` | UNAVAILABLE | config: encrypted secret but no encryption key configured | admin, storefront |  | `core/lib/config` |
| `CONFIG_INVALID_SCOPE` | VALIDATION | invalid config scope | admin, storefront |  | `core/lib/config` |
| `CONFIG_STORE_UNAVAILABLE` | UNAVAILABLE | config: the store holding this setting is unreachable | admin, storefront |  | `core/lib/config` |
| `CONFIG_SUPERUSER_ONLY` | FORBIDDEN | only a superuser can change this setting | admin |  | `core/graph/admin` |
| `CONFIG_UNKNOWN_PATH` | NOT_FOUND | unknown config path | admin, storefront |  | `core/lib/config` |
| `CONFIG_VALUE_INVALID` | VALIDATION | invalid config value | admin, storefront |  | `core/lib/config` |
| `CONFIG_VALUE_TOO_LONG` | VALIDATION | %s takes at most %d characters | admin, storefront |  | `core/lib/config` |
| `CONFLICT` | CONFLICT | one of 23 sentences, by where it is returned | admin, storefront |  | 12 packages |
| `CONSENT_REQUIRED` | VALIDATION | consent is required and cannot be opted out of | admin, storefront | yes | `core/internal/consent` |
| `CONSENT_UNKNOWN_KIND` | VALIDATION | unknown consent kind | admin, storefront |  | `core/internal/consent` |
| `CONSENT_UNKNOWN_SOURCE` | VALIDATION | unknown consent source | admin, storefront |  | `core/internal/consent` |
| `COUNTRY_CODE_TAKEN` | CONFLICT | country code already exists | admin, storefront |  | `core/internal/country` |
| `COUNTRY_INVALID_CODE` | VALIDATION | invalid ISO 3166-1 alpha-2 country code | admin, storefront |  | `core/internal/country` |
| `COUNTRY_INVOICE_NOTE_TOO_LONG` | VALIDATION | the invoice note takes at most %d characters | admin, storefront |  | `core/internal/country` |
| `COUNTRY_IN_USE` | CONFLICT | country has references; cannot delete | admin, storefront |  | `core/internal/country` |
| `COUNTRY_METADATA_TOO_LARGE` | VALIDATION | country metadata is too large | admin, storefront |  | `core/internal/country` |
| `COUNTRY_NAME_REQUIRED` | VALIDATION | country name is required | admin, storefront |  | `core/internal/country` |
| `COUNTRY_NOT_ALLOWED` | VALIDATION | country not available for this store | admin, storefront | yes | `core/internal/country` |
| `COUNTRY_NOT_FOUND` | NOT_FOUND | country not found | admin, storefront |  | `core/internal/country` |
| `COUNTRY_PHONE_CODE_READ_ONLY` | VALIDATION | calling code is derived from the country and cannot be edited | admin, storefront |  | `core/internal/country` |
| `CREDIT_MEMO_DRAFT_ORDER` | CONFLICT | a draft order has taken no money, so there is nothing to credit | admin, storefront |  | `core/internal/order` |
| `CREDIT_MEMO_EMPTY` | VALIDATION | a credit memo must refund a positive amount | admin, storefront |  | `core/internal/order` |
| `CREDIT_MEMO_EXCEEDS_ORDERED` | CONFLICT | credit quantity exceeds what remains uncredited on a line | admin, storefront |  | `core/internal/order` |
| `CREDIT_MEMO_FEES_EXCEEDED` | VALIDATION | fees refund exceeds what the order was charged in fees | admin, storefront |  | `core/internal/order` |
| `CREDIT_MEMO_INVALID_QTY` | VALIDATION | credit quantity must be positive | admin, storefront |  | `core/internal/order` |
| `CREDIT_MEMO_INVALID_TARGET` | VALIDATION | refund target must be 'original' or 'gift_card' | admin, storefront |  | `core/internal/order` |
| `CREDIT_MEMO_NEGATIVE_ADJUSTMENT` | VALIDATION | shipping refund, fees refund, adjustment refund and adjustment fee must all be zero or positive | admin, storefront |  | `core/internal/order` |
| `CREDIT_MEMO_NOTHING_TO_REFUND` | CONFLICT | computed | admin, storefront |  | `core/internal/order` |
| `CREDIT_MEMO_SHIPPING_EXCEEDED` | VALIDATION | shipping refund exceeds what was charged for shipping | admin, storefront |  | `core/internal/order` |
| `CREDIT_MEMO_UNKNOWN_LINE` | VALIDATION | credit memo line does not belong to this order | admin, storefront |  | `core/internal/order` |
| `CURRENCY_CODE_TAKEN` | CONFLICT | currency code already exists | admin, storefront |  | `core/internal/currency` |
| `CURRENCY_DECIMALS_LOCKED` | CONFLICT | currency decimals can't change once amounts are stored in it | admin, storefront |  | `core/internal/currency` |
| `CURRENCY_INVALID_CODE` | VALIDATION | invalid ISO 4217 currency code | admin, storefront |  | `core/internal/currency` |
| `CURRENCY_INVALID_DECIMALS` | VALIDATION | currency decimals out of range | admin, storefront |  | `core/internal/currency` |
| `CURRENCY_INVALID_RATE` | VALIDATION | exchange rate must be positive | admin, storefront |  | `core/internal/currency` |
| `CURRENCY_INVALID_SYMBOL_POSITION` | VALIDATION | currency symbol position must be "prefix" or "suffix" | admin, storefront |  | `core/internal/currency` |
| `CURRENCY_IN_USE` | CONFLICT | currency has references; cannot delete | admin, storefront |  | `core/internal/currency` |
| `CURRENCY_METADATA_TOO_LARGE` | VALIDATION | currency metadata is too large | admin, storefront |  | `core/internal/currency` |
| `CURRENCY_NAME_REQUIRED` | VALIDATION | currency name is required | admin, storefront |  | `core/internal/currency` |
| `CURRENCY_NOT_FOUND` | NOT_FOUND | currency not found | admin, storefront |  | `core/internal/currency` |
| `CURRENCY_RATE_BASE_MISMATCH` | UNAVAILABLE | rate feed answered for a different base currency | admin, storefront |  | `core/internal/currency` |
| `CURRENCY_USED_BY_CHANNEL` | CONFLICT | currency is a channel's currency; cannot deactivate | admin, storefront |  | `core/internal/currency` |
| `CUSTOMER_DEFAULT_GROUP_CONFLICT` | CONFLICT | the default customer group was changed at the same time; reload and try again | admin, storefront |  | `core/internal/customer` |
| `CUSTOMER_DEFAULT_GROUP_NOT_FOUND` | NOT_FOUND | no default customer group configured | admin, storefront |  | `core/internal/customer` |
| `CUSTOMER_GROUP_DEFAULT` | CONFLICT | cannot delete the default customer group | admin, storefront |  | `core/internal/customer` |
| `CUSTOMER_GROUP_IN_USE` | CONFLICT | customer group has members; reassign them before deleting | admin, storefront |  | `core/internal/customer` |
| `CUSTOMER_GROUP_NAME_REQUIRED` | VALIDATION | customer group name is required | admin, storefront |  | `core/internal/customer` |
| `CUSTOMER_GROUP_NOT_FOUND` | NOT_FOUND | customer group not found | admin, storefront |  | `core/internal/catalog`, `core/internal/customer` |
| `CUSTOMER_GROUP_SLUG_INVALID` | VALIDATION | invalid customer group slug | admin, storefront |  | `core/internal/customer` |
| `CUSTOMER_GROUP_SLUG_TAKEN` | CONFLICT | customer group slug already exists | admin, storefront |  | `core/internal/customer` |
| `CUSTOMER_HAS_ORDERS` | CONFLICT | customer has orders; cannot delete | admin, storefront |  | `core/internal/customer` |
| `CUSTOMER_NOT_FOUND` | NOT_FOUND | customer not found | admin, storefront | yes | `core/graph/front`, `core/internal/customer` |
| `CUSTOMER_SESSION_KEY_MISSING` | INTERNAL | no customer session key is configured | admin, storefront |  | `core/lib/auth` |
| `CUSTOMER_WRONG_CHANNEL` | VALIDATION | that customer belongs to another channel | admin |  | `core/graph/admin` |
| `CYCLIC_CHILD_LINK` | VALIDATION | adding this child would create a circular parent-child chain | admin, storefront |  | `core/internal/catalog` |
| `DATABASE_UNAVAILABLE` | UNAVAILABLE | the database could not be reached | admin, storefront |  | `core/lib/apperr` |
| `DATA_INVALID_OPTION` | VALIDATION | invalid option | admin, storefront |  | `core/graph/admin`, `core/internal/dataio` |
| `DATA_JOB_ACTOR_INACTIVE` | FORBIDDEN | the account that queued this import is no longer active | admin |  | `core/internal/datajob` |
| `DATA_JOB_NOT_FOUND` | NOT_FOUND | data job not found<br>that transfer no longer exists | admin |  | `core/graph/admin`, `core/internal/datajob` |
| `DATA_JOB_NOT_PERMITTED` | FORBIDDEN | the account that queued this import may no longer run it | admin |  | `core/internal/datajob` |
| `DATA_JOB_NO_FILE` | NOT_FOUND | that file has passed its retention window<br>this job has no downloadable file | admin |  | `core/graph/admin`, `core/internal/datajob` |
| `DATA_JOB_RUNNING` | CONFLICT | only a job that has not started can be cancelled<br>this run has already started | admin |  | `core/graph/admin`, `core/internal/datajob` |
| `DATA_STORAGE_MISSING` | UNAVAILABLE | object storage is not configured, so import and export jobs cannot run | admin |  | `core/graph/admin`, `core/internal/datajob` |
| `DATA_UNKNOWN_RESOURCE` | VALIDATION | computed | admin |  | `core/graph/admin` |
| `DATA_UNSUPPORTED` | VALIDATION | one of 4 sentences, by where it is returned | admin, storefront |  | `core/graph/admin`, `core/internal/dataio` |
| `DELIVERY_BLOCK_LOCKED` | VALIDATION | a locked block can't be made optional or hidden | admin, storefront |  | `core/internal/delivery` |
| `DELIVERY_BLOCK_MODE` | VALIDATION | a block is required, optional or hidden | admin, storefront |  | `core/internal/delivery` |
| `DELIVERY_BLOCK_UNKNOWN` | VALIDATION | the ... | admin, storefront |  | `core/internal/delivery` |
| `DELIVERY_KIND_UNKNOWN` | VALIDATION | unknown delivery kind<br>unknown delivery kind ... | admin, storefront |  | `core/internal/delivery` |
| `DELIVERY_OPTION_NAME` | VALIDATION | a delivery option needs a name | admin, storefront |  | `core/internal/delivery` |
| `DELIVERY_OPTION_NOT_FOUND` | NOT_FOUND | delivery option not found | admin, storefront |  | `core/internal/delivery` |
| `DELIVERY_OPTION_NOT_READY` | VALIDATION | %q can't be enabled yet: %s<br>the delivery option isn't ready to be enabled | admin, storefront |  | `core/internal/delivery` |
| `DELIVERY_POINT_INVALID` | VALIDATION | a PO box needs a name, street, city, postcode and a two-letter country | admin, storefront |  | `core/internal/delivery` |
| `DELIVERY_POINT_KIND` | VALIDATION | only PO boxes and lockers are listed here - stores come from inventory locations | admin, storefront |  | `core/internal/delivery` |
| `DELIVERY_POINT_NOT_FOUND` | VALIDATION | that pickup point isn't available | admin, storefront | yes | `core/internal/delivery` |
| `DELIVERY_SOURCE_UNAVAILABLE` | UNAVAILABLE | the point source isn't available | admin, storefront | yes | `core/internal/delivery` |
| `DEV_ONLY` | FORBIDDEN | devAdmins is only available in development<br>devImpersonate is only available in development | admin |  | `core/graph/admin` |
| `DOCUMENT_NOT_PDF` | INTERNAL | the plugin making this %s returned something other than a PDF | admin, storefront |  | `core/internal/documents` |
| `DOWNLOAD_EXPIRED` | CONFLICT | download has expired | admin, storefront |  | `core/internal/download` |
| `DOWNLOAD_INACTIVE_CUSTOMER` | VALIDATION | that customer's account is closed, so nothing can be shared with it | admin, storefront |  | `core/internal/download` |
| `DOWNLOAD_INVALID_SHARE` | VALIDATION | a share needs a download limit above zero and an expiry in the future, or neither | admin, storefront |  | `core/internal/download` |
| `DOWNLOAD_LIMIT_REACHED` | CONFLICT | download limit reached | admin, storefront |  | `core/internal/download` |
| `DOWNLOAD_NOT_FOUND` | NOT_FOUND | download grant not found | admin, storefront |  | `core/internal/download` |
| `DRAFT_EMPTY` | VALIDATION | a draft order needs at least one line | admin, storefront |  | `core/internal/order` |
| `DRAFT_INVALID_PRICE` | VALIDATION | line price override must be zero or more, and no more than a line can cost | admin, storefront |  | `core/internal/order` |
| `DRAFT_INVALID_QTY` | VALIDATION | line quantity must be positive | admin, storefront |  | `core/internal/order` |
| `DRAFT_UNAVAILABLE` | UNAVAILABLE | draft orders are not configured (no pricer) | admin, storefront |  | `core/internal/order` |
| `DROPDOWN_REQUIRES_SINGLE_VALUE` | VALIDATION | dropdown/swatch attributes require exactly one value | admin, storefront |  | `core/internal/catalog` |
| `DUPLICATE_CONFIGURABLE_OPTION` | VALIDATION | duplicate attribute in configurable options | admin, storefront |  | `core/internal/catalog` |
| `DUPLICATE_FACET_OVERRIDE` | VALIDATION | duplicate attribute in facet overrides | admin, storefront |  | `core/internal/catalog` |
| `EMAIL_ALREADY_VERIFIED` | CONFLICT | email is already verified | admin, storefront | yes | `core/internal/customer` |
| `EMAIL_GROUP_NAME_TAKEN` | CONFLICT | another email group already uses that name | Signals |  | `signals/internal/emailtemplate` |
| `EMAIL_LINK_INVALID` | VALIDATION | invalid tracking token | an endpoint or a job |  | `core/lib/emailtrack` |
| `EMAIL_NOT_VERIFIED` | UNAUTHENTICATED | email not verified | admin, storefront | yes | `core/internal/customer` |
| `EMAIL_REQUIRED` | VALIDATION | email is required<br>email required | admin, storefront | yes | `core/internal/order`, `core/internal/signupform` |
| `EMAIL_SCRIPT_NO_CAPTURE` | VALIDATION | capture isn't available in email blocks - assign a value instead | Signals |  | `signals/internal/emailtemplate` |
| `EMAIL_SCRIPT_OUTPUT_TOO_LARGE` | VALIDATION | scripted block output is over its cap | Signals |  | `signals/internal/emailtemplate` |
| `EMAIL_SCRIPT_RENDER_FAILED` | VALIDATION | this template makes the renderer fail and cannot be used as written | Signals |  | `signals/internal/emailtemplate` |
| `EMAIL_TAKEN` | CONFLICT | email already registered | admin, storefront | yes | `core/internal/customer` |
| `EMAIL_TRANSLATION_EMPTY` | VALIDATION | a translation has content - delete it to send the email as written | Signals |  | `signals/internal/emailtemplate` |
| `EMAIL_TRANSLATION_LOCALE` | VALIDATION | a translation names the locale it is for, like de or de-at | Signals |  | `signals/internal/emailtemplate` |
| `ERASURE_IN_FLIGHT` | CONFLICT | an earlier identity erasure is still being applied | Signals |  | `signals/internal/analytics` |
| `EXPERIMENT_INVALID` | VALIDATION | invalid experiment | Signals |  | `signals/internal/experiment` |
| `EXPERIMENT_KEY_TAKEN` | CONFLICT | another experiment in this channel already uses that key | Signals |  | `signals/internal/experiment` |
| `EXPERIMENT_LOCKED` | CONFLICT | a started experiment's variations, weights, coverage, goal and targeting are fixed - stop it and start a new one | Signals |  | `signals/internal/experiment` |
| `EXPERIMENT_NOT_FOUND` | NOT_FOUND | experiment not found | Signals |  | `signals/internal/experiment` |
| `EXTENSIONS_INVALID` | VALIDATION | extensions must be an object, each plugin's part under its slug<br>the ... | admin |  | `core/graph/admin` |
| `EXTENSIONS_TOO_LARGE` | VALIDATION | extensions are %d bytes, past the %d a save carries | admin, storefront |  | `core/internal/recordsave` |
| `EXTENSION_KEY_INVALID` | VALIDATION | extension %q needs a plugin's slug as its key | admin, storefront |  | `core/internal/recordsave` |
| `EXTENSION_UNKNOWN` | VALIDATION | no plugin takes extensions.%s on a %s | admin, storefront |  | `core/internal/plugin` |
| `FIELD_TOO_LONG` | VALIDATION | value is too long | admin, storefront | yes | `core/internal/customer` |
| `FILE_TOO_LARGE` | VALIDATION | one of 6 sentences, by where it is returned | admin, storefront | yes | 4 packages |
| `FILE_TYPE_NOT_ALLOWED` | VALIDATION | a file named %q can't be uploaded as %s<br>file type %q is not allowed for this option | storefront | yes | `core/graph/front` |
| `FLOW_ALREADY_ENROLLED` | CONFLICT | flow: already in this flow | Signals |  | `signals/internal/flow` |
| `FLOW_EMAIL_NOT_FOUND` | NOT_FOUND | flow: send_email node references a missing library email | Signals |  | `signals/internal/flow` |
| `FLOW_INVALID` | VALIDATION | invalid flow | Signals |  | `signals/internal/flow` |
| `FLOW_MOMENT_TAKEN` | CONFLICT | flow: this moment already started its run | Signals |  | `signals/internal/flow` |
| `FLOW_NOT_FOUND` | NOT_FOUND | flow not found | Signals |  | `signals/internal/flow` |
| `FLOW_NO_ORDER_SNAPSHOT` | INTERNAL | flow: run carries no order snapshot to render from | Signals |  | `signals/internal/flow` |
| `FORBIDDEN` | FORBIDDEN | one of 7 sentences, by where it is returned | admin, storefront |  | 5 packages |
| `FULFILLMENT_EMPTY` | VALIDATION | a fulfillment must include at least one line | admin, storefront |  | `core/internal/order` |
| `FULFILLMENT_INVALID_QTY` | VALIDATION | fulfillment quantity must be positive | admin, storefront |  | `core/internal/order` |
| `FULFILLMENT_NOT_FOUND` | NOT_FOUND | fulfillment not found | admin, storefront |  | `core/internal/order` |
| `FULFILLMENT_ORDER_TERMINAL` | CONFLICT | cannot fulfill an order in status %q | admin, storefront |  | `core/internal/order` |
| `FULFILLMENT_OVERSHIP` | CONFLICT | fulfillment exceeds the unshipped quantity for a line | admin, storefront |  | `core/internal/order` |
| `FULFILLMENT_STATUS_INVALID` | CONFLICT | an order in status %q cannot ship - confirm and process it first | admin, storefront |  | `core/internal/order` |
| `FULFILLMENT_UNKNOWN_LINE` | VALIDATION | fulfillment line does not belong to this order | admin, storefront |  | `core/internal/order` |
| `GIFT_CARD_CODE_TAKEN` | CONFLICT | gift card code already exists | admin, storefront |  | `core/internal/giftcard` |
| `GIFT_CARD_CURRENCY_MISMATCH` | VALIDATION | %s sells in %s, so a %s card could never be spent there<br>gift card currency does not match the order | admin, storefront | yes | `core/graph/admin`, `core/internal/giftcard` |
| `GIFT_CARD_EXPIRED` | CONFLICT | gift card has expired | admin, storefront | yes | `core/internal/giftcard` |
| `GIFT_CARD_INACTIVE` | CONFLICT | gift card is not active | admin, storefront | yes | `core/internal/giftcard` |
| `GIFT_CARD_INSUFFICIENT` | CONFLICT | gift card balance is insufficient | admin, storefront |  | `core/internal/giftcard` |
| `GIFT_CARD_INVALID` | VALIDATION | that gift card can't be used | storefront | yes | `core/graph/front` |
| `GIFT_CARD_INVALID_AMOUNT` | VALIDATION | gift card amount must be positive | admin, storefront |  | `core/internal/giftcard` |
| `GIFT_CARD_NOT_FOUND` | NOT_FOUND | gift card is not valid on this store<br>gift card not found | admin, storefront | yes | `core/internal/giftcard` |
| `GRANT_SUBJECT_MISMATCH` | FORBIDDEN | grant set belongs to a different admin | admin, storefront |  | `core/lib/auth` |
| `GROUPED_MEMBER_DUPLICATE` | CONFLICT | member is already attached to this group | admin, storefront |  | `core/internal/catalog` |
| `GROUPED_MEMBER_IS_PARENT` | VALIDATION | a grouped product cannot include itself as a member | admin, storefront |  | `core/internal/catalog` |
| `GROUPED_MEMBER_NOT_FOUND` | NOT_FOUND | grouped member not found | admin, storefront |  | `core/internal/catalog` |
| `GROUPED_MEMBER_NOT_SIMPLE` | VALIDATION | grouped members must reference SIMPLE products | admin, storefront |  | `core/internal/catalog` |
| `GROUPED_PARENT_NOT_GROUPED` | VALIDATION | grouped members can only be attached to products of kind GROUPED | admin, storefront |  | `core/internal/catalog` |
| `GUEST_CHECKOUT_DISABLED` | UNAUTHENTICATED | sign in or create an account to place this order | storefront | yes | `core/graph/front` |
| `IMAGE_FETCH_FAILED` | UNAVAILABLE | fetch image: HTTP %d | admin |  | `core/graph/admin` |
| `INCORRECT_CURRENT_PASSWORD` | VALIDATION | current password is incorrect<br>incorrect current password | admin, storefront | yes | `core/internal/admin`, `core/internal/customer` |
| `INSUFFICIENT_STOCK` | CONFLICT | insufficient stock | admin, storefront | yes | `core/internal/inventory` |
| `INTEGRATION_EXPIRY_IN_PAST` | VALIDATION | expiry must be in the future | admin |  | `core/internal/integration` |
| `INTEGRATION_NAME_REQUIRED` | VALIDATION | integration name is required | admin |  | `core/internal/integration` |
| `INTEGRATION_NAME_TOO_LONG` | VALIDATION | integration name is too long | admin |  | `core/internal/integration` |
| `INTEGRATION_NOT_FOUND` | NOT_FOUND | integration not found | admin |  | `core/internal/integration` |
| `INTEGRATION_UNKNOWN_PERMISSION` | VALIDATION | unknown permission | admin |  | `core/internal/integration` |
| `INTERNAL` | INTERNAL | one of 124 sentences, by where it is returned | admin, storefront, Signals |  | 41 packages |
| `INVALID_BUNDLE_INPUT_TYPE` | VALIDATION | invalid bundle input type | admin, storefront |  | `core/internal/catalog` |
| `INVALID_BUNDLE_LIMITS` | VALIDATION | invalid bundle option selection limits | admin, storefront |  | `core/internal/catalog` |
| `INVALID_BUNDLE_PRICING` | VALIDATION | bundle pricing must be sum, fixed or sum_minus_percent, with a discount of 0-100 percent | admin, storefront |  | `core/internal/catalog` |
| `INVALID_CREDENTIALS` | UNAUTHENTICATED | invalid credentials | admin, storefront | yes | `core/internal/admin`, `core/internal/customer` |
| `INVALID_CURRENCY_CODE` | VALIDATION | currency_code must be a 3-letter ISO 4217 code | admin, storefront |  | `core/internal/catalog` |
| `INVALID_CURSOR` | VALIDATION | the cursor isn't one this list gave | admin |  | `core/graph/admin` |
| `INVALID_DEFAULT_VALUE` | VALIDATION | invalid attribute default value | admin, storefront |  | `core/internal/catalog` |
| `INVALID_DIMENSIONS` | VALIDATION | width and height must be positive | admin, storefront |  | `core/internal/catalog` |
| `INVALID_EMAIL` | VALIDATION | enter a valid email address | admin, storefront | yes | `core/internal/customer` |
| `INVALID_FORCED_LINE_QTY` | VALIDATION | forced line quantity must be a whole number between 1 and the line cap | admin, storefront |  | `core/internal/catalog` |
| `INVALID_H1_POSITION` | VALIDATION | invalid h1Position | admin, storefront |  | `core/internal/catalog` |
| `INVALID_ID` | VALIDATION | one of 8 sentences, by where it is returned | admin, storefront |  | `core/graph/admin`, `core/graph/front` |
| `INVALID_INPUT` | VALIDATION | one of 299 sentences, by where it is returned | admin, storefront, Signals |  | 50 packages |
| `INVALID_INPUT_TYPE` | VALIDATION | invalid attribute input type | admin, storefront |  | `core/internal/catalog` |
| `INVALID_LINK_KIND` | VALIDATION | invalid product link kind | admin, storefront |  | `core/internal/recommend` |
| `INVALID_MIME_TYPE` | VALIDATION | mime type not allowed | admin, storefront |  | `core/internal/catalog` |
| `INVALID_PRODUCT_KIND` | VALIDATION | invalid product kind | admin, storefront |  | `core/internal/catalog` |
| `INVALID_PRODUCT_OPTION_INPUT_TYPE` | VALIDATION | invalid product option input type | admin, storefront |  | `core/internal/catalog` |
| `INVALID_PRODUCT_OPTION_PRICE_TYPE` | VALIDATION | invalid product option price type | admin, storefront |  | `core/internal/catalog` |
| `INVALID_REFERENCE_TARGET` | VALIDATION | relationshipTarget is invalid or misused for this input type | admin, storefront |  | `core/internal/catalog` |
| `INVALID_REFRESH_TOKEN` | UNAUTHENTICATED | invalid or expired refresh token<br>invalid refresh token | admin, storefront |  | `core/lib/auth` |
| `INVALID_REGION` | VALIDATION | region/state is not valid for this country | admin, storefront | yes | `core/internal/country` |
| `INVALID_SCALAR_TYPE` | VALIDATION | scalar value does not match attribute input type | admin, storefront |  | `core/internal/catalog` |
| `INVALID_SIZE` | VALIDATION | size_bytes must be positive | admin, storefront |  | `core/internal/catalog` |
| `INVALID_SLUG` | VALIDATION | invalid slug | admin, storefront |  | `core/internal/catalog` |
| `INVALID_TIER_QUANTITY` | VALIDATION | tier min quantity must be greater than zero | admin, storefront |  | `core/internal/catalog` |
| `INVALID_TOKEN` | UNAUTHENTICATED | one of 4 sentences, by where it is returned | admin, storefront |  | `core/internal/integration`, `core/lib/auth` |
| `INVALID_VARIANT_MODE` | VALIDATION | invalid variant mode | admin, storefront |  | `core/internal/catalog` |
| `INVALID_VARIANT_SELECTION` | VALIDATION | variant option values do not match the parent's configurable options | admin, storefront |  | `core/internal/catalog` |
| `INVENTORY_FLAT_MODE_PER_LOCATION` | VALIDATION | per-location adjustments are disabled in flat inventory mode; use syncProductInventory | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_INVALID_COORDINATES` | VALIDATION | latitude must be within -90..90 and longitude within -180..180 | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_INVALID_LOCATION_TYPE` | VALIDATION | invalid inventory location type | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_INVALID_SLUG` | VALIDATION | inventory location slug must be lowercase letters, digits, hyphens or underscores | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_ITEM_EXISTS` | CONFLICT | inventory item already exists for this product | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_ITEM_NOT_FOUND` | NOT_FOUND | inventory item not found | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_LEVEL_NOT_FOUND` | NOT_FOUND | inventory level not found | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_LOCATION_INACTIVE` | VALIDATION | inventory location is inactive - stock parked there would be unsellable | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_LOCATION_IN_USE` | CONFLICT | inventory location still holds stock or open order reservations, or a stock transfer names it - deactivate it instead | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_LOCATION_NAME_REQUIRED` | VALIDATION | inventory location name is required | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_LOCATION_NOT_FOUND` | NOT_FOUND | inventory location not found | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_LOCATION_SLUG_TAKEN` | CONFLICT | inventory location slug already in use | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_NEGATIVE_QUANTITY` | VALIDATION | quantity cannot be negative | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_REASON_CODE_TAKEN` | CONFLICT | adjustment reason code already in use | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_REASON_INVALID_CODE` | VALIDATION | adjustment reason code must be lowercase letters, digits, hyphens or underscores | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_REASON_IN_USE` | CONFLICT | adjustment reason is used by stock changes - deactivate it instead | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_REASON_NAME_REQUIRED` | VALIDATION | adjustment reason name is required | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_REASON_NOT_FOUND` | NOT_FOUND | adjustment reason not found | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_REASON_UNKNOWN` | VALIDATION | unknown or inactive adjustment reason | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_RETAIL_LOCATION_REQUIRED` | VALIDATION | customer access is only available for retail stores | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_STOCK_OUT_OF_SCOPE` | FORBIDDEN | you can't change stock for a product listed on a channel you don't manage | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_TRANSFERS_IN_TRANSIT` | CONFLICT | the inventory mode can't change while stock transfers are in transit | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_TRANSFER_DUPLICATE_PRODUCT` | VALIDATION | a product can be on a transfer only once | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_TRANSFER_EMPTY` | VALIDATION | a transfer with no lines can't be shipped | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_TRANSFER_INSUFFICIENT_STOCK` | CONFLICT | the source location does not have the stock to ship | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_TRANSFER_LINE_QUANTITY` | VALIDATION | a transfer line's quantity must be greater than zero | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_TRANSFER_NOT_FOUND` | NOT_FOUND | stock transfer not found | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_TRANSFER_PRODUCT_NOT_FOUND` | NOT_FOUND | a transfer line names a product that does not exist | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_TRANSFER_RECEIVED_QUANTITY` | VALIDATION | a received quantity must be between zero and the quantity shipped | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_TRANSFER_SAME_LOCATION` | VALIDATION | a transfer's source and destination must be different locations | admin, storefront |  | `core/internal/inventory` |
| `INVENTORY_TRANSFER_WRONG_STATUS` | CONFLICT | the transfer's status does not allow this | admin, storefront |  | `core/internal/inventory` |
| `JWT_SECRET_RETIRED` | INTERNAL | JWT_SECRET is retired - remove it and set ADMIN_JWT_SECRET plus CUSTOMER_JWT_PRIVATE_KEY (core) / CUSTOMER_JWT_PUBLIC_KEY (Signals), see docs/env.md | admin, storefront |  | `core/lib/auth` |
| `KIT_COMPONENT_DUPLICATE` | CONFLICT | this product is already a component of the kit | admin, storefront |  | `core/internal/catalog` |
| `KIT_COMPONENT_IS_PARENT` | VALIDATION | a kit cannot include itself as a component | admin, storefront |  | `core/internal/catalog` |
| `KIT_COMPONENT_NOT_FOUND` | NOT_FOUND | kit component not found | admin, storefront |  | `core/internal/catalog` |
| `KIT_COMPONENT_NOT_SIMPLE` | VALIDATION | kit components must reference SIMPLE products | admin, storefront |  | `core/internal/catalog` |
| `KIT_PARENT_NOT_KIT` | VALIDATION | kit components can only be defined on products of kind KIT | admin, storefront |  | `core/internal/catalog` |
| `LABEL_EXISTS` | CONFLICT | this shipment already has a label - buying another one charges the carrier again | admin, storefront |  | `core/internal/order` |
| `LABEL_FULFILLMENT_CANCELLED` | CONFLICT | a cancelled shipment can't get a label | admin, storefront |  | `core/internal/order` |
| `LABEL_NO_CARRIER` | CONFLICT | order has no shipping carrier to generate a label from | admin, storefront |  | `core/internal/order` |
| `LABEL_UNAVAILABLE` | UNAVAILABLE | shipping is not configured | admin, storefront |  | `core/internal/order` |
| `LISTING_CURRENCY_MISMATCH` | VALIDATION | listing cannot inherit price: store currency differs from product default currency | admin, storefront |  | `core/internal/catalog` |
| `LIST_FILTER_TOO_BROAD` | VALIDATION | the %s filter matches %d records, more than the %d a list can be filtered by | admin, storefront |  | `core/internal/plugin` |
| `LIST_FILTER_UNKNOWN` | VALIDATION | the %s list has no filter %q | admin, storefront |  | `core/internal/plugin` |
| `LIST_FILTER_VALUE_UNKNOWN` | VALIDATION | the filter %q has no option %q | admin, storefront |  | `core/internal/plugin` |
| `LIST_MODE_FORBIDS_OPTIONS` | VALIDATION | list-mode configurable cannot have configurable options | admin, storefront |  | `core/internal/catalog` |
| `LOCALE_CODE_TAKEN` | CONFLICT | locale code already exists | admin, storefront |  | `core/internal/locale` |
| `LOCALE_INVALID_CODE` | VALIDATION | invalid BCP 47 locale code | admin, storefront |  | `core/internal/locale` |
| `LOCALE_INVALID_COUNTRY` | VALIDATION | default country must be empty or an ISO 3166-1 alpha-2 code | admin, storefront |  | `core/internal/locale` |
| `LOCALE_INVALID_FIRST_DAY` | VALIDATION | first day of week must be 0 (Sunday) to 6 (Saturday) | admin, storefront |  | `core/internal/locale` |
| `LOCALE_INVALID_SEPARATORS` | VALIDATION | decimal and thousands separators must differ and be at most 3 characters | admin, storefront |  | `core/internal/locale` |
| `LOCALE_IN_USE` | CONFLICT | locale has references; cannot delete | admin, storefront |  | `core/internal/locale` |
| `LOCALE_MUST_BE_DEFAULT` | VALIDATION | initial content must use the default locale | admin, storefront |  | `core/internal/catalog` |
| `LOCALE_NAME_REQUIRED` | VALIDATION | locale name is required | admin, storefront |  | `core/internal/locale` |
| `LOCALE_NOT_FOUND` | NOT_FOUND | locale not found | admin, storefront |  | `core/internal/locale` |
| `LOCALE_REQUIRED` | VALIDATION | locale is required | admin, storefront |  | `core/internal/catalog` |
| `LOYALTY_DISABLED` | VALIDATION | the loyalty program is not enabled | admin, storefront | yes | `core/internal/loyalty` |
| `LOYALTY_INSUFFICIENT` | VALIDATION | not enough loyalty points | admin, storefront | yes | `core/internal/loyalty` |
| `LOYALTY_INVALID_POINTS` | VALIDATION | points must be a positive amount | admin, storefront | yes | `core/internal/loyalty` |
| `MAIL_REJECTED` | VALIDATION | the mail server refused this address | admin, storefront |  | `core/lib/email` |
| `MAIL_UNAVAILABLE` | UNAVAILABLE | the mail server could not be reached | admin, storefront |  | `core/lib/apperr` |
| `MANUAL_PATH_WHILE_AUTO` | VALIDATION | urlPath cannot be set manually while urlPathAuto is true | admin, storefront |  | `core/internal/catalog` |
| `MEDIA_ASSET_NOT_FOUND` | NOT_FOUND | media asset not found | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_ASSET_NOT_PENDING` | CONFLICT | media asset is not pending | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_BUSY` | UNAVAILABLE | media: image render capacity saturated | admin, storefront |  | `core/internal/media` |
| `MEDIA_DIRECTORY_NOT_EMPTY` | CONFLICT | directory is not empty | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_FILE_TOO_LARGE` | VALIDATION | file exceeds max upload size<br>that SVG is over the 2 MB limit | admin, storefront | yes | `core/internal/medialibrary`, `core/internal/wiring` |
| `MEDIA_INVALID_DIMENSIONS` | VALIDATION | width and height are required for images | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_INVALID_FILENAME` | VALIDATION | invalid filename | admin, storefront | yes | `core/internal/medialibrary` |
| `MEDIA_INVALID_FOCAL_POINT` | VALIDATION | a focal point needs both x and y within 0..1, or neither to clear it | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_INVALID_MIME_TYPE` | VALIDATION | mime type not allowed | admin, storefront | yes | `core/internal/medialibrary`, `core/internal/wiring` |
| `MEDIA_INVALID_PATH` | VALIDATION | invalid media path | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_INVALID_SIZE` | VALIDATION | file size must be positive | admin, storefront | yes | `core/internal/medialibrary` |
| `MEDIA_KEY_TEMPLATE_INVALID` | VALIDATION | invalid file path template | admin, storefront |  | `core/internal/media` |
| `MEDIA_NOT_EDITABLE` | VALIDATION | only a finished JPEG, PNG or WebP upload can be edited | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_NOT_FOUND` | NOT_FOUND | media not found | admin, storefront |  | `core/internal/catalog` |
| `MEDIA_NOT_PENDING` | CONFLICT | media is not pending | admin, storefront |  | `core/internal/catalog` |
| `MEDIA_NOT_RESIZABLE` | VALIDATION | that file has no smaller copy | an endpoint or a job |  | `core/internal/wiring` |
| `MEDIA_NOT_SVG` | VALIDATION | media: not an SVG document | admin, storefront |  | `core/internal/media`, `core/internal/wiring` |
| `MEDIA_NO_PRIVATE_STORE` | VALIDATION | this install has no private store, so the library has no private half | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_PATH_TAKEN` | CONFLICT | a media asset already exists at this path | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_PRIVATE` | VALIDATION | a private file can't be used here - it has no address, and it isn't sent anywhere outside the shop | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_RESERVED_PATH` | VALIDATION | this path belongs to the platform, not the media library | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_ROOT_DELETE_NOT_ALLOWED` | VALIDATION | the library root cannot be deleted | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_ROOT_RENAME_NOT_ALLOWED` | VALIDATION | root directory cannot be renamed | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_SHARE_PUBLIC` | VALIDATION | only a private file is shared - a public one already has an address anyone can open | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_SOURCE_TOO_LARGE` | VALIDATION | media: source image exceeds the size cap | admin, storefront |  | `core/internal/media` |
| `MEDIA_SOURCE_UNSUPPORTED` | VALIDATION | media: source image format can't be rendered | admin, storefront |  | `core/internal/media` |
| `MEDIA_STILL_PUBLIC` | UNAVAILABLE | the file couldn't be made private: its public copy couldn't be removed, so it can still be opened at its address - try again | admin, storefront |  | `core/internal/medialibrary` |
| `MEDIA_STORAGE_UNAVAILABLE` | UNAVAILABLE | media storage not configured | admin, storefront |  | `core/internal/catalog` |
| `MEDIA_SVG_UNSAFE` | VALIDATION | media: SVG could not be made safe | admin, storefront |  | `core/internal/media`, `core/internal/wiring` |
| `MEDIA_TYPE_MISMATCH` | VALIDATION | the file is not the type it was uploaded as - a picture saved under another format's extension is the usual cause | admin, storefront | yes | `core/internal/catalog`, `core/internal/media`, `core/internal/medialibrary` |
| `MEDIA_UPLOAD_INVALID` | VALIDATION | review: that file belongs to another review<br>that file was not uploaded for this | admin, storefront | yes | `core/internal/medialibrary`, `core/internal/review` |
| `MEDIA_UPLOAD_NOT_RECEIVED` | CONFLICT | upload not received at storage | admin, storefront | yes | `core/internal/medialibrary` |
| `MEDIA_WRONG_PRODUCT` | VALIDATION | media does not belong to this product | admin, storefront |  | `core/internal/catalog` |
| `MENU_DEPTH_EXCEEDED` | VALIDATION | menu nesting exceeds the configured maximum depth | admin, storefront |  | `core/internal/menu` |
| `MENU_INVALID_SLUG` | VALIDATION | menu slug must be lowercase letters, digits, hyphens or underscores | admin, storefront |  | `core/internal/menu` |
| `MENU_INVALID_TARGET_TYPE` | VALIDATION | invalid menu item target type | admin, storefront |  | `core/internal/menu` |
| `MENU_INVALID_URL` | VALIDATION | menu link must be a relative path or an http(s), mailto or tel URL | admin, storefront |  | `core/internal/menu` |
| `MENU_ITEM_LABEL_REQUIRED` | VALIDATION | menu item label is required | admin, storefront |  | `core/internal/menu` |
| `MENU_ITEM_NOT_FOUND` | NOT_FOUND | menu item not found | admin, storefront |  | `core/internal/menu` |
| `MENU_NAME_REQUIRED` | VALIDATION | menu name is required | admin, storefront |  | `core/internal/menu` |
| `MENU_NOT_FOUND` | NOT_FOUND | menu not found | admin, storefront |  | `core/internal/menu` |
| `MENU_PARENT_CYCLE` | VALIDATION | menu item parent would create a cycle | admin, storefront |  | `core/internal/menu` |
| `MENU_PARENT_OTHER_MENU` | VALIDATION | menu item parent belongs to a different menu | admin, storefront |  | `core/internal/menu` |
| `MENU_SLUG_TAKEN` | CONFLICT | menu slug already in use | admin, storefront |  | `core/internal/menu` |
| `MENU_TARGET_XOR_URL` | VALIDATION | menu item must specify either a target entity or a URL, not both | admin, storefront |  | `core/internal/menu` |
| `MENU_TRANSLATION_LOCALE_REQUIRED` | VALIDATION | translation locale is required | admin, storefront |  | `core/internal/menu` |
| `METHOD_NOT_ALLOWED` | VALIDATION | method not allowed | admin, storefront |  | `core/lib/httpx` |
| `NAME_REQUIRED` | VALIDATION | name is required | admin, storefront |  | `core/internal/catalog` |
| `NEGATIVE_PRICE` | VALIDATION | prices must be non-negative | admin, storefront |  | `core/internal/catalog` |
| `NOT_CONFIGURED` | UNAVAILABLE | one of 33 sentences, by where it is returned | admin, storefront, Signals |  | 24 packages |
| `NOT_FOUND` | NOT_FOUND | one of 23 sentences, by where it is returned | admin, storefront, Signals |  | 13 packages |
| `NO_LOCATIONS_FOR_CHANNEL` | CONFLICT | channel has no inventory locations assigned | admin, storefront |  | `core/internal/inventory` |
| `NO_VARIANTS` | VALIDATION | at least one variant is required | admin, storefront |  | `core/internal/catalog` |
| `OBJECT_KEY_INVALID` | VALIDATION | objstore: invalid key | admin, storefront |  | `core/lib/objstore` |
| `OBJECT_MISSING` | INTERNAL | objstore: object not found | admin, storefront |  | `core/lib/objstore` |
| `OPTION_NOT_FILE` | VALIDATION | option %q does not take a file | storefront |  | `core/graph/front` |
| `OPTION_NOT_ON_PRODUCT` | VALIDATION | option does not belong to this product | storefront |  | `core/graph/front` |
| `OPTION_TEMPLATE_INVALID` | VALIDATION | invalid configurator template | admin, storefront |  | `core/internal/catalog` |
| `OPTION_TEMPLATE_IN_USE` | CONFLICT | configurator template is in use | admin, storefront |  | `core/internal/catalog` |
| `OPTION_TEMPLATE_NAME_TAKEN` | CONFLICT | a configurator template with that name already exists | admin, storefront |  | `core/internal/catalog` |
| `OPTION_TEMPLATE_NOT_FOUND` | NOT_FOUND | configurator template not found | admin, storefront |  | `core/internal/catalog` |
| `OPTION_VALUE_LINE_NEEDS_PRODUCT` | VALIDATION | only a choice backed by a product can be sold as its own line | admin, storefront |  | `core/internal/catalog` |
| `ORDER_CHANGED` | CONFLICT | the order changed while this edit was being prepared - reload it and try again | admin, storefront |  | `core/internal/order` |
| `ORDER_EDIT_BUNDLE_QTY` | CONFLICT | bundle line quantities can't be edited; remove and re-add instead | admin, storefront |  | `core/internal/order` |
| `ORDER_EDIT_CONFLICT` | VALIDATION | a line cannot be both updated and removed | admin, storefront |  | `core/internal/order` |
| `ORDER_EDIT_EMPTY` | VALIDATION | an edit must change at least one line<br>provide a shipping and/or billing address | admin, storefront |  | `core/internal/order` |
| `ORDER_EDIT_EMPTY_RESULT` | VALIDATION | an edit can't remove every line; cancel the order instead | admin, storefront |  | `core/internal/order` |
| `ORDER_EDIT_FOLLOWS_PARENT` | VALIDATION | an add-on's quantity follows the item it was bought with - edit that line, or remove the add-on | admin, storefront |  | `core/internal/order` |
| `ORDER_EDIT_INVALID_ADDRESS` | VALIDATION | address needs first/last name, street, city, postal code and a 2-letter country | admin, storefront |  | `core/internal/order` |
| `ORDER_EDIT_INVALID_QTY` | VALIDATION | added quantity must be positive<br>edited quantity must be positive (remove the line to delete it) | admin, storefront |  | `core/internal/order` |
| `ORDER_EDIT_UNAVAILABLE` | UNAVAILABLE | adding lines is not configured<br>order editing is not configured | admin, storefront |  | `core/internal/order` |
| `ORDER_EDIT_UNKNOWN_LINE` | VALIDATION | edited line does not belong to this order<br>removed line does not belong to this order | admin, storefront |  | `core/internal/order` |
| `ORDER_EMAIL_FULFILLMENT_NOT_ON_ORDER` | NOT_FOUND | that shipment is not on this order | admin, storefront |  | `core/internal/ordermail` |
| `ORDER_EMAIL_NOT_RESENDABLE` | VALIDATION | not a resendable order email | admin, storefront |  | `core/internal/ordermail` |
| `ORDER_EMAIL_NO_SHIPMENT` | CONFLICT | this order has no shipment to notify about | admin, storefront |  | `core/internal/ordermail` |
| `ORDER_FEES_UNREADABLE` | CONFLICT | this order's fees can't be read, so it can't be edited without losing them - the stored fees need fixing first | admin, storefront |  | `core/internal/order` |
| `ORDER_INVALID_TRANSITION` | CONFLICT | an order in status %q cannot be %s<br>draft cannot be placed | admin, storefront |  | `core/internal/order` |
| `ORDER_LINE_OPTIONS_REQUIRED` | VALIDATION | %s requires product options - build this order from a configured cart instead | admin, storefront |  | `core/internal/order` |
| `ORDER_MINIMUM_NOT_MET` | VALIDATION | order minimum not met: subtotal must be at least %d cents | storefront | yes | `core/graph/front` |
| `ORDER_MOVE_NESTED` | CONFLICT | an order can't be moved while a move of it is still being decided | admin, storefront |  | `core/internal/order` |
| `ORDER_NOT_DRAFT` | CONFLICT | only draft orders can be placed | admin, storefront |  | `core/internal/order` |
| `ORDER_NOT_EDITABLE` | CONFLICT | an order in status %q cannot be edited | admin, storefront |  | `core/internal/order` |
| `ORDER_NOT_FOUND` | NOT_FOUND | order not found | admin, storefront | yes | `core/graph/front`, `core/internal/order` |
| `ORDER_NUMBER_TAKEN` | CONFLICT | order number already taken | admin, storefront |  | `core/internal/order` |
| `ORDER_STAGE_NOT_HERE` | CONFLICT | %s isn't a stage of a %s order | admin, storefront |  | `core/internal/order` |
| `ORDER_STAGE_NOT_YOURS` | FORBIDDEN | a plugin moves orders into and out of its own stages only | admin, storefront |  | `core/internal/order` |
| `ORDER_STAGE_RACED` | CONFLICT | the order moved while its stage was being set - reload and try again<br>the order's stage changed while this was being decided - try again | admin, storefront |  | `core/internal/order` |
| `ORDER_STAGE_UNKNOWN` | VALIDATION | no stage %q on this order's channel | admin, storefront |  | `core/internal/order` |
| `ORDER_STATUS_RACED` | CONFLICT | the order left %q before it could move to %q - reload it and try again | admin, storefront |  | `core/internal/order` |
| `OUTBOX_EVENT_NOT_DEAD` | CONFLICT | this event is not dead: it is still being delivered, or it already was | admin |  | `core/internal/outbox` |
| `OUTBOX_EVENT_NOT_FOUND` | NOT_FOUND | no such outbox event | admin |  | `core/internal/outbox` |
| `PARENT_NOT_CONFIGURABLE` | VALIDATION | parent product must be of kind 'configurable' to accept children | admin, storefront |  | `core/internal/catalog` |
| `PASSWORD_TOO_LONG` | VALIDATION | password must be at most %d bytes | admin, storefront | yes | `core/lib/auth` |
| `PAYMENT_ACTION_REQUIRED` | CONFLICT | gateway requires customer action (3DS) - cannot complete off-session | admin, storefront |  | `core/internal/payment` |
| `PAYMENT_ALREADY_CAPTURED` | CONFLICT | this payment is already captured - refund it instead of voiding | admin |  | `core/graph/admin` |
| `PAYMENT_ALREADY_SETTLED` | CONFLICT | this payment transaction is already %s | admin, storefront |  | `core/internal/order` |
| `PAYMENT_INVALID_AMOUNT` | VALIDATION | one of 5 sentences, by where it is returned | admin, storefront |  | `core/internal/order` |
| `PAYMENT_METHOD_LABEL_REQUIRED` | VALIDATION | A checkout label is required | admin, storefront |  | `core/internal/payment` |
| `PAYMENT_METHOD_LIMIT` | CONFLICT | remove a saved payment method before adding another | storefront | yes | `core/internal/paymentvault` |
| `PAYMENT_METHOD_MISMATCH` | VALIDATION | saved method belongs to a different payment provider | storefront |  | `core/graph/front` |
| `PAYMENT_METHOD_NOT_FOUND` | NOT_FOUND | saved payment method not found | storefront | yes | `core/internal/paymentvault` |
| `PAYMENT_METHOD_OFFLINE` | CONFLICT | one of 6 sentences, by where it is returned | admin, storefront |  | `core/internal/payment` |
| `PAYMENT_METHOD_SAVE_THROTTLED` | TOO_MANY_REQUESTS | too many attempts to save a payment method - try again later | storefront | yes | `core/internal/paymentvault` |
| `PAYMENT_METHOD_UNAVAILABLE` | VALIDATION | that payment method isn't available for this address<br>that payment method isn't enabled on the channel | admin, storefront | yes | `core/graph/admin`, `core/graph/front` |
| `PAYMENT_NOTHING_OWED` | CONFLICT | this order has nothing left to collect | admin, storefront |  | `core/internal/order` |
| `PAYMENT_NOT_COLLECTABLE` | CONFLICT | a %s order cannot take a payment<br>an order that is %s cannot take another payment | admin, storefront |  | `core/internal/order` |
| `PAYMENT_OVER_CAPTURE` | CONFLICT | capture exceeds the authorized remaining | admin, storefront |  | `core/internal/order` |
| `PAYMENT_OVER_COLLECT` | CONFLICT | payment exceeds the %d cents still owed | admin, storefront |  | `core/internal/order` |
| `PAYMENT_OVER_REFUND` | CONFLICT | refund exceeds the captured remaining | admin, storefront |  | `core/internal/order` |
| `PAYMENT_PROVIDER_DISABLED` | VALIDATION | The provider plugin is disabled. Enable it in Payment providers before offering this method.<br>payment: provider not enabled on this channel | admin, storefront | yes | `core/graph/admin`, `core/internal/payment` |
| `PAYMENT_PROVIDER_NOT_FOUND` | NOT_FOUND | payment: provider not found | admin, storefront |  | `core/internal/payment` |
| `PAYMENT_PROVIDER_NOT_INSTALLED` | VALIDATION | payment: provider not installed on this channel | admin, storefront |  | `core/internal/payment` |
| `PAYMENT_PROVIDER_NOT_IN_COUNTRY` | VALIDATION | payment: provider not available for this country | admin, storefront | yes | `core/internal/payment` |
| `PAYMENT_REQUIRED` | VALIDATION | a payment method is required: the order has an unpaid balance | admin, storefront | yes | `core/internal/order` |
| `PAYMENT_STATUS_RACED` | CONFLICT | the order's payment status kept changing - try again | admin, storefront |  | `core/internal/order` |
| `PAYMENT_SYNC_UNSUPPORTED` | VALIDATION | payment: provider cannot report payment state | admin, storefront |  | `core/internal/payment` |
| `PAYMENT_VAULT_UNSUPPORTED` | VALIDATION | payment: provider does not support saved payment methods | admin, storefront | yes | `core/internal/payment` |
| `PAYMENT_WEBHOOK_DEFERRED` | UNAVAILABLE | temporarily unavailable | an endpoint or a job |  | `core/internal/wiring` |
| `PAYMENT_WEBHOOK_REJECTED` | VALIDATION | webhook rejected | an endpoint or a job |  | `core/internal/wiring` |
| `PHONE_COUNTRY_NOT_ALLOWED` | VALIDATION | phone number must be from one of the store's countries | admin, storefront | yes | `core/lib/phone` |
| `PHONE_INVALID` | VALIDATION | phone number is not valid | admin, storefront | yes | `core/lib/phone` |
| `PLUGIN_CONFIG_UNAVAILABLE` | INTERNAL | plugin: config service not yet wired (plugin.SetConfigService not called) | admin, storefront |  | `core/internal/plugin` |
| `PLUGIN_DISABLED` | UNAVAILABLE | plugin: disabled | admin, storefront |  | `core/internal/plugin` |
| `PLUGIN_NO_CUSTOMER_DATA` | INTERNAL | plugin: no such customer data set compiled in | admin, storefront |  | `core/internal/plugin` |
| `PLUGIN_NO_RESOLVER` | INTERNAL | plugin: no graph resolver registered | admin, storefront |  | `core/internal/plugin` |
| `PLUGIN_PANICKED` | INTERNAL | plugin: panicked | admin, storefront |  | `core/internal/plugin` |
| `PLUGIN_RATE_LIMITED` | UNAVAILABLE | plugin: rate limited | admin, storefront |  | `core/internal/plugin` |
| `PLUGIN_TIMEOUT` | UNAVAILABLE | plugin: hook timed out | admin, storefront |  | `core/internal/plugin` |
| `PREVIEW_NOT_FOUND` | NOT_FOUND | preview: invalid or expired token | admin, storefront |  | `core/internal/blog/preview` |
| `PREVIEW_UNAVAILABLE` | UNAVAILABLE | preview: unavailable (requires VALKEY_URL) | admin, storefront |  | `core/internal/blog/preview` |
| `PRODUCT_ATTRIBUTE_SLUG_NOT_FOUND` | NOT_FOUND | product attribute slug not found | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_CHILD_ALREADY_HAS_PARENT` | CONFLICT | this child is already a variant of another configurable; a variant may belong to only one configurable | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_CHILD_ALREADY_LINKED` | CONFLICT | this child is already linked to this parent | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_CHILD_DUPLICATE_COMBINATION` | CONFLICT | a child with the same super attribute combination already exists | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_CHILD_NOT_FOUND` | NOT_FOUND | product child not found under this parent | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_CONTENT_NOT_FOUND` | NOT_FOUND | product content not found for this locale | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_DOWNLOAD_INVALID` | VALIDATION | product download requires a title and url | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_DOWNLOAD_NOT_FOUND` | NOT_FOUND | product download not found | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_IN_USE` | CONFLICT | product is still referenced by other records; remove those references first | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_IS_CHILD` | CONFLICT | product is still a child of a configurable parent; remove it from all parents first | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_LISTING_NOT_FOUND` | NOT_FOUND | product store listing not found | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_NOT_BUNDLE` | VALIDATION | AddBundleToCart requires a product of kind 'bundle' | admin, storefront |  | `core/internal/cart` |
| `PRODUCT_NOT_FOUND` | NOT_FOUND | product not found | admin, storefront | yes | `core/graph/front`, `core/internal/catalog` |
| `PRODUCT_NOT_PUBLISHED` | VALIDATION | product is not published on this store | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_NOT_PURCHASABLE` | VALIDATION | this product kind cannot be added to a cart directly | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_OPTIONS_REQUIRED` | VALIDATION | this product requires options - configure it on the product page | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_OPTIONS_UNSUPPORTED_KIND` | VALIDATION | product kind does not support custom options | admin, storefront |  | `core/internal/cart` |
| `PRODUCT_OPTION_CARDINALITY` | VALIDATION | product option does not allow this many values | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_OPTION_CHANNEL_NOT_LISTED` | VALIDATION | the product is not listed on this channel | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_CHANNEL_PRICE_NOT_FIXED` | VALIDATION | only a FIXED surcharge takes a per-channel amount - a PERCENT one already follows the channel price | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_CHANNEL_PRICE_RANGE` | VALIDATION | per-channel surcharge is out of range | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_FILE_CONSTRAINTS_ON_NON_FILE` | VALIDATION | max_file_bytes / file_extensions are only valid for file options | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_HAS_NO_CONTENT` | CONFLICT | product option has no content rows | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_HIDDEN` | VALIDATION | product option is not available with the current selections | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_OPTION_IMAGE_INVALID` | VALIDATION | an option picture must be an uploaded media-library image | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_INVALID` | VALIDATION | invalid product option selection | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_OPTION_IN_USE` | CONFLICT | an option rule or condition still uses this | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_KIND_NOT_PURCHASABLE` | VALIDATION | product options can only be attached to simple and configurable products - other kinds never resolve them at add-to-cart | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_MISSING` | VALIDATION | a required product option was not provided | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_OPTION_MULTI_DEFAULT_ON_SINGLE` | VALIDATION | single-select option (dropdown/radio) accepts at most one default value | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_NOT_FOUND` | NOT_FOUND | product option not found | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_PRICE_INCOMPLETE` | VALIDATION | price_value and price_type must be set together | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_PRICE_ON_SELECT` | VALIDATION | select-family options carry price on their values, not on the option itself | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_PRICE_UNAVAILABLE` | VALIDATION | this option choice has no surcharge set in this channel's currency | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_OPTION_QTY_CONFLICT` | VALIDATION | selected options force conflicting quantities | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_OPTION_QTY_FORCED` | VALIDATION | quantity is set by the selected product options | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_OPTION_REQUIRED_NEEDS_VALUES` | VALIDATION | a required choice option needs at least one value or the product can never be purchased | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_RULE_INVALID` | VALIDATION | invalid option rule | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_TEXT_CONSTRAINTS_ON_NON_TEXT` | VALIDATION | max_chars is only valid for text options (field, area) | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_UNKNOWN` | VALIDATION | product option does not belong to this product | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_OPTION_VALUE_NOT_FOUND` | NOT_FOUND | product option value not found | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_VALUE_ON_NON_SELECT` | VALIDATION | only select-family options accept values (dropdown, radio, checkbox, multiselect) | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_VALUE_PERCENT_ON_LINKED` | VALIDATION | PERCENT price type is not allowed on values linked to a source product | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_VALUE_SOURCE_NOT_SIMPLE` | VALIDATION | option value source product must be of kind 'simple' | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_OPTION_VALUE_UNAVAILABLE` | VALIDATION | this option choice is not sold on this channel | admin, storefront | yes | `core/internal/cart` |
| `PRODUCT_OPTION_VISIBILITY_INVALID` | VALIDATION | invalid option visibility condition | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_TYPE_IN_USE` | CONFLICT | product type still has products; move or delete them first | admin, storefront |  | `core/internal/catalog` |
| `PRODUCT_TYPE_NOT_FOUND` | NOT_FOUND | product type not found | admin, storefront |  | `core/internal/catalog` |
| `PROMOTION_AMOUNT_NEEDS_CHANNEL` | VALIDATION | promotion: a rule with a money amount must belong to a channel | admin, storefront |  | `core/internal/promotion` |
| `PROMOTION_CODE_EMAIL_RESTRICTED` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_CODE_EXPIRED` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_CODE_INACTIVE` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_CODE_MAX_USES` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_CODE_NOT_FOUND` | VALIDATION | promotion: code not found | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_CODE_NOT_YET_VALID` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_CODE_ON_AUTO_APPLY_RULE` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_CODE_TAKEN` | CONFLICT | promotion: code already exists | admin, storefront |  | `core/internal/promotion` |
| `PROMOTION_PER_CUSTOMER_LIMIT_CODE` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_PER_CUSTOMER_LIMIT_RULE` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_RULE_EXPIRED` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_RULE_INACTIVE` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_RULE_MAX_USES` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_RULE_NOT_FOUND` | NOT_FOUND | promotion: rule not found | admin, storefront |  | `core/internal/promotion` |
| `PROMOTION_RULE_NOT_YET_VALID` | VALIDATION | computed | admin, storefront | yes | `core/internal/promotion` |
| `PROMOTION_SLUG_TAKEN` | CONFLICT | promotion: rule slug already exists | admin, storefront |  | `core/internal/promotion` |
| `PROVIDER_BAD_RESPONSE` | UNAVAILABLE | one of 28 sentences, by where it is returned | admin, storefront, Signals |  | 16 packages |
| `QNA_INVALID_ANSWER` | VALIDATION | answer must be between 1 and 5000 characters | admin, storefront |  | `core/internal/qna` |
| `QNA_INVALID_QUESTION` | VALIDATION | question must be between 10 and 1000 characters | admin, storefront | yes | `core/internal/qna` |
| `QNA_NAME_REQUIRED` | VALIDATION | a display name is required | storefront | yes | `core/graph/front` |
| `QNA_NOT_FOUND` | NOT_FOUND | question not found | admin, storefront |  | `core/internal/qna` |
| `QNA_PRODUCT_NOT_FOUND` | NOT_FOUND | product not found | storefront | yes | `core/graph/front` |
| `QUANTITY_INVALID` | VALIDATION | quantity must be a positive number | admin, storefront | yes | `core/internal/cart` |
| `QUANTITY_OUT_OF_BOUNDS` | VALIDATION | quantity outside the allowed range for this product | admin, storefront | yes | `core/internal/cart` |
| `QUANTITY_OUT_OF_RANGE` | VALIDATION | quantity is out of range | admin, storefront |  | `core/internal/catalog` |
| `RATE_LIMITED` | TOO_MANY_REQUESTS | rate limited<br>too many requests<br>too many requests; please try again later | admin, storefront | yes | 4 packages |
| `REFERENCE_TARGET_MISMATCH` | VALIDATION | reference target type does not match the attribute's relationshipTarget | admin, storefront |  | `core/internal/catalog` |
| `REFERENCE_TARGET_NOT_FOUND` | CONFLICT | reference target entity does not exist | admin, storefront |  | `core/internal/catalog` |
| `REFERRAL_SELF` | VALIDATION | a referral code can't refer its own owner | storefront | yes | `core/internal/referral` |
| `REFERRAL_UNKNOWN_CODE` | VALIDATION | unknown referral code | storefront | yes | `core/internal/referral` |
| `REGION_REQUIRED` | VALIDATION | region/state is required for this country | admin, storefront | yes | `core/internal/country` |
| `REMOTE_PROVIDER_CIRCUIT_OPEN` | UNAVAILABLE | remote provider circuit open | admin, storefront |  | `core/internal/remoteprovider` |
| `REMOTE_PROVIDER_INVALID_CACHE_TTL` | VALIDATION | invalid cache ttl | admin, storefront |  | `core/internal/remoteprovider` |
| `REMOTE_PROVIDER_INVALID_KIND` | VALIDATION | invalid remote provider kind | admin, storefront |  | `core/internal/remoteprovider` |
| `REMOTE_PROVIDER_INVALID_POLICY` | VALIDATION | invalid failure policy | admin, storefront |  | `core/internal/remoteprovider` |
| `REMOTE_PROVIDER_INVALID_SLUG` | VALIDATION | invalid remote provider slug | admin, storefront |  | `core/internal/remoteprovider` |
| `REMOTE_PROVIDER_INVALID_TIMEOUT` | VALIDATION | invalid timeout | admin, storefront |  | `core/internal/remoteprovider` |
| `REMOTE_PROVIDER_NOT_FOUND` | NOT_FOUND | remote provider not found | admin, storefront |  | `core/internal/remoteprovider` |
| `REMOTE_PROVIDER_SEALED_WITHOUT_KEY` | UNAVAILABLE | remote provider: value is encrypted but no encryption key is configured | admin, storefront |  | `core/internal/remoteprovider` |
| `REMOTE_PROVIDER_SLUG_TAKEN` | CONFLICT | remote provider slug already exists | admin, storefront |  | `core/internal/remoteprovider` |
| `REMOTE_PROVIDER_UNAVAILABLE` | UNAVAILABLE | the provider could not be reached | admin, storefront |  | `core/lib/apperr` |
| `REQUEST_CANCELLED` | UNAVAILABLE | the request was cancelled | admin, storefront |  | `core/lib/apperr` |
| `REQUIRED_ATTRIBUTE_MISSING` | VALIDATION | required attribute missing | admin, storefront |  | `core/internal/catalog` |
| `REQUIRED_ATTRIBUTE_NEEDS_DEFAULT` | VALIDATION | required attributes must have a default value | admin, storefront |  | `core/internal/catalog` |
| `RESET_LINK_INVALID` | VALIDATION | invalid or expired reset link | admin, storefront | yes | `core/internal/customer`, `core/lib/auth` |
| `RETURN_BUNDLE_MIXED` | VALIDATION | return a bundle line whole or by its components, not both at once | admin, storefront | yes | `core/internal/order` |
| `RETURN_EMPTY` | VALIDATION | a return must include at least one line | admin, storefront | yes | `core/internal/order` |
| `RETURN_EXCEEDS_SHIPPED` | CONFLICT | return exceeds the returnable (shipped − already returned) quantity for a line | admin, storefront | yes | `core/internal/order` |
| `RETURN_INVALID_QTY` | VALIDATION | return quantity must be positive | admin, storefront | yes | `core/internal/order` |
| `RETURN_INVALID_REFUND_TARGET` | VALIDATION | refund target must be 'original' or 'gift_card' | admin, storefront |  | `core/internal/order` |
| `RETURN_INVALID_RESOLUTION` | VALIDATION | resolution must be 'refund' or 'exchange' | admin, storefront |  | `core/internal/order` |
| `RETURN_INVALID_TRANSITION` | CONFLICT | cannot move return from %q to %q | admin, storefront |  | `core/internal/order` |
| `RETURN_IS_EXCHANGE` | CONFLICT | an exchange return is resolved by its replacement order, not a refund | admin, storefront |  | `core/internal/order` |
| `RETURN_KIT_WHOLE_ONLY` | VALIDATION | this kit was sold to be returned whole, not by its items | admin, storefront | yes | `core/internal/order` |
| `RETURN_NOTHING_TO_REFUND` | CONFLICT | computed | admin, storefront |  | `core/internal/order` |
| `RETURN_NOT_FOUND` | NOT_FOUND | return not found | admin, storefront |  | `core/internal/order` |
| `RETURN_NOT_RECEIVED` | CONFLICT | a return must be received before it can be refunded | admin, storefront |  | `core/internal/order` |
| `RETURN_ORDER_NOT_SHIPPED` | CONFLICT | only orders with shipped items can be returned | admin, storefront | yes | `core/internal/order` |
| `RETURN_POLICY_DENIED` | CONFLICT | computed | admin, storefront | yes | `core/internal/order` |
| `RETURN_STATUS_RACED` | CONFLICT | the return left %q before it could move to %q - reload it and try again | admin, storefront |  | `core/internal/order` |
| `RETURN_UNKNOWN_LINE` | VALIDATION | return component does not belong to that line<br>return line does not belong to this order | admin, storefront |  | `core/internal/order` |
| `REVIEW_ANSWER_MISSING` | VALIDATION | review: an answer carries no value for its question | admin, storefront | yes | `core/internal/review` |
| `REVIEW_ANSWER_OUT_OF_RANGE` | VALIDATION | review: rating must be between 1 and 5 | admin, storefront | yes | `core/internal/review` |
| `REVIEW_CATEGORY_NOT_FOUND` | NOT_FOUND | review: category not found | admin, storefront |  | `core/internal/review` |
| `REVIEW_FIELD_TOO_LONG` | VALIDATION | review: a text field exceeds its maximum length | admin, storefront | yes | `core/internal/review` |
| `REVIEW_GUEST_NAME_REQUIRED` | VALIDATION | review: guest reviewers must supply a name | admin, storefront | yes | `core/internal/review` |
| `REVIEW_GUEST_NOT_ALLOWED` | FORBIDDEN | review: guest submissions are disabled | admin, storefront | yes | `core/internal/review` |
| `REVIEW_INVALID_INPUT_TYPE` | VALIDATION | review: invalid input type | admin, storefront |  | `core/internal/review` |
| `REVIEW_INVALID_STATUS` | VALIDATION | review: invalid status | admin, storefront |  | `core/internal/review` |
| `REVIEW_INVALID_VOTE` | VALIDATION | review: vote value must be -1, 0, or 1 | admin, storefront |  | `core/internal/review` |
| `REVIEW_INVALID_VOTER` | VALIDATION | review: vote requires exactly one of customer or anon token | admin, storefront |  | `core/internal/review` |
| `REVIEW_INVALID_VOTER_TOKEN` | VALIDATION | review: voter token signature mismatch or malformed | admin, storefront |  | `core/internal/review` |
| `REVIEW_LOCALE_REQUIRED` | VALIDATION | review: a translation needs a locale | admin, storefront |  | `core/internal/review` |
| `REVIEW_NOT_FOUND` | NOT_FOUND | review: not found | admin, storefront | yes | `core/internal/review` |
| `REVIEW_NOT_PURCHASED` | FORBIDDEN | review: customer has not purchased this product | admin, storefront | yes | `core/internal/review` |
| `REVIEW_QUESTION_LAST_TRANSLATION` | VALIDATION | review: a question keeps at least one translation | admin, storefront |  | `core/internal/review` |
| `REVIEW_QUESTION_NOT_FOUND` | NOT_FOUND | review: question not found | admin, storefront |  | `core/internal/review` |
| `REVIEW_REQUIRED_ANSWER_MISSING` | VALIDATION | review: a required question is missing an answer | admin, storefront | yes | `core/internal/review` |
| `REVIEW_SLUG_TAKEN` | CONFLICT | review: slug already exists | admin, storefront |  | `core/internal/review` |
| `REVIEW_TAG_NOT_FOUND` | NOT_FOUND | review: moderation tag not found | admin, storefront |  | `core/internal/review` |
| `REVIEW_TOO_MANY_FILES` | VALIDATION | review: a review carries at most ten files | admin, storefront | yes | `core/internal/review` |
| `REVIEW_UNKNOWN_QUESTION` | VALIDATION | review: answer references a question not assigned to this product type | admin, storefront | yes | `core/internal/review` |
| `REVIEW_VOTE_AUTH_REQUIRED` | UNAUTHENTICATED | review: voting is restricted to signed-in customers | admin, storefront | yes | `core/internal/review` |
| `ROLE_IN_USE` | CONFLICT | role has members; reassign them before deleting | admin, storefront |  | `core/internal/admin` |
| `ROLE_NOT_FOUND` | NOT_FOUND | role not found | admin, storefront |  | `core/internal/admin` |
| `ROLE_SLUG_TAKEN` | CONFLICT | role slug already exists | admin, storefront |  | `core/internal/admin` |
| `SAVED_ITEM_NOT_FOUND` | NOT_FOUND | saved item not found | admin, storefront | yes | `core/internal/cart` |
| `SCALAR_VALUE_ON_SELECTABLE_ATTRIBUTE` | VALIDATION | selectable attribute requires valueIds, not scalarValue | admin, storefront |  | `core/internal/catalog` |
| `SCHEDULED_JOB_DISABLED` | VALIDATION | this job is disabled - enable it to run it | admin |  | `core/internal/scheduler` |
| `SCHEDULED_JOB_METHOD_INVALID` | VALIDATION | webhook method must be GET, POST, PUT, PATCH or DELETE | admin |  | `core/internal/scheduler` |
| `SCHEDULED_JOB_NAME_REQUIRED` | VALIDATION | name is required | admin |  | `core/internal/scheduler` |
| `SCHEDULED_JOB_NAME_RESERVED` | VALIDATION | that name belongs to a built-in job - pick another | admin |  | `core/internal/scheduler` |
| `SEARCH_MERCH_PRODUCT_NOT_LISTED` | VALIDATION | that product isn't listed on this channel | admin, storefront |  | `core/internal/searchmerch` |
| `SEARCH_OVERVIEW_FAILED` | UNAVAILABLE | computed | admin |  | `core/graph/admin` |
| `SEARCH_PREVIEW_QUERY` | VALIDATION | ask with a question of up to 500 characters<br>search with up to 200 characters<br>search with up to 500 characters | admin |  | `core/graph/admin` |
| `SEARCH_PREVIEW_UNAVAILABLE` | UNAVAILABLE | the assistant's tools aren't running on this server<br>the store's search isn't running on this server | admin |  | `core/graph/admin` |
| `SEARCH_REDIRECT_TARGET_INVALID` | VALIDATION | target must be a site path like /pages/faq or an http(s) URL | admin, storefront |  | `core/internal/searchmerch` |
| `SEARCH_UNAVAILABLE` | UNAVAILABLE | opensearch unhealthy: status=%s<br>search: fallback tier at capacity<br>the search cluster could not be reached | admin, storefront |  | `core/internal/search`, `core/lib/apperr` |
| `SEGMENT_CHANNEL_INVALID` | VALIDATION | behavioralsegment: definition has no valid channel | Signals |  | `signals/internal/behavioralsegment` |
| `SEGMENT_CONDITION_INVALID` | VALIDATION | behavioralsegment: invalid condition | Signals |  | `signals/internal/behavioralsegment` |
| `SEGMENT_DEFINITION_EMPTY` | VALIDATION | behavioralsegment: a segment needs at least one condition, trait, or affinity rule | Signals |  | `signals/internal/behavioralsegment` |
| `SEGMENT_DEFINITION_TOO_LARGE` | VALIDATION | behavioralsegment: definition is too large | Signals |  | `signals/internal/behavioralsegment` |
| `SEGMENT_GROUP_EMPTY` | VALIDATION | behavioralsegment: a group needs at least one condition | Signals |  | `signals/internal/behavioralsegment` |
| `SEGMENT_INVALID` | VALIDATION | invalid segment | Signals |  | `signals/internal/segment` |
| `SEGMENT_LIFECYCLE_WINDOWS` | VALIDATION | behavioralsegment: lifecycle windows must be positive and ascending (new &lt;= active &lt;= at-risk) | Signals |  | `signals/internal/behavioralsegment` |
| `SEGMENT_NAME_REQUIRED` | VALIDATION | behavioralsegment: a segment needs a name | Signals |  | `signals/internal/behavioralsegment` |
| `SEGMENT_NODE_KIND_UNKNOWN` | VALIDATION | behavioralsegment: unknown node kind | Signals |  | `signals/internal/behavioralsegment` |
| `SEGMENT_NOT_BEHAVIORAL` | VALIDATION | behavioralsegment: not a behavioral segment | Signals |  | `signals/internal/behavioralsegment` |
| `SEGMENT_NOT_FOUND` | NOT_FOUND | segment not found | Signals |  | `signals/internal/segment` |
| `SEGMENT_OTHER_CHANNEL` | VALIDATION | behavioralsegment: segment belongs to another channel | Signals |  | `signals/internal/behavioralsegment` |
| `SEGMENT_SLUG_IMMUTABLE` | VALIDATION | a segment's slug can't change once it exists - create a new segment instead | Signals |  | `signals/internal/segment` |
| `SEGMENT_SLUG_TAKEN` | CONFLICT | another segment already uses that slug | Signals |  | `signals/internal/segment` |
| `SELECTABLE_SLUG_OVERRIDE` | VALIDATION | selectable attributes manage slugs through AttributeValue, not per-product overrides | admin, storefront |  | `core/internal/catalog` |
| `SELECTABLE_VALUE_ON_SCALAR_ATTRIBUTE` | VALIDATION | scalar attribute requires scalarValue, not valueIds | admin, storefront |  | `core/internal/catalog` |
| `SELECTOR_REQUIRED` | VALIDATION | computed | storefront |  | `core/graph/front` |
| `SEO_CRAWL_ALREADY_RUNNING` | CONFLICT | a crawl is already running for this channel | admin |  | `core/internal/sitecrawl` |
| `SEO_CRAWL_NOT_FOUND` | NOT_FOUND | no completed crawl for this channel yet | admin |  | `core/internal/linkgraph` |
| `SEO_CRAWL_NO_BASELINE` | NOT_FOUND | no earlier completed crawl to compare against | admin |  | `core/internal/linkgraph` |
| `SERVICE_KEY_MISSING` | INTERNAL | SIGNALS_SERVICE_SECRET is not set | admin, storefront |  | `core/lib/auth` |
| `SHIPPING_BOX_CODE_REQUIRED` | VALIDATION | a box needs a code | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_BOX_DIMENSIONS_INVALID` | VALIDATION | a box's inner dimensions must be positive | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_BOX_NOT_FOUND` | NOT_FOUND | shipping: box not found | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_BOX_WEIGHT_INVALID` | VALIDATION | a box's weights can't be negative | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_CARRIER_NOT_FOUND` | NOT_FOUND | shipping: carrier not found | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_CARRIER_WEEKENDS_PER_METHOD` | VALIDATION | the built-in carrier's methods each set their own weekend delivery | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_CODE_TAKEN` | CONFLICT | shipping: code already exists in this channel | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_COUNTRY_INVALID` | VALIDATION | countries are two-letter ISO codes | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_LABELS_UNSUPPORTED` | VALIDATION | shipping: carrier does not support labels | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_METHOD_DAYS_INVALID` | VALIDATION | delivery days can't be negative | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_METHOD_KIND_INVALID` | VALIDATION | a shipping method prices door delivery, a pickup point, or delivery to the nearest pickup point | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_METHOD_NOT_FOUND` | NOT_FOUND | shipping: method not found | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_METHOD_PRICE_INVALID` | VALIDATION | a method's price and free-shipping threshold can't be negative | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_METHOD_UNAVAILABLE` | VALIDATION | shipping: that delivery isn't available for this cart<br>that delivery isn't available for these items here<br>that shipping method isn't available for this address | admin, storefront | yes | `core/graph/front`, `core/internal/shipping` |
| `SHIPPING_METHOD_UNITS_INVALID` | VALIDATION | units per charge can't be negative | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_QUOTE_FAILED` | UNAVAILABLE | delivery can't be priced right now - try again in a moment | storefront | yes | `core/graph/front` |
| `SHIPPING_RATE_TABLE_INVALID` | VALIDATION | a table rate measures weight, subtotal or quantity, and needs 1 to 100 tiers - each starting at a different value, none below zero, at least one offered | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_TRACKING_UNSUPPORTED` | VALIDATION | shipping: carrier does not support tracking | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_TYPE_RATE_INVALID` | VALIDATION | each product type is priced once, at zero or more | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_TYPE_RATE_UNKNOWN_TYPE` | VALIDATION | a type rate names a product type that doesn't exist | admin, storefront |  | `core/internal/shipping` |
| `SHIPPING_ZONE_NOT_FOUND` | NOT_FOUND | shipping: zone not found | admin, storefront |  | `core/internal/shipping` |
| `SIGNALS_ADMIN_INACTIVE` | FORBIDDEN | the admin this work acts for is no longer active | admin |  | `core/internal/signalsclient` |
| `SIGNALS_DISABLED` | VALIDATION | Signals features are disabled on this server | admin |  | `core/graph/admin` |
| `SIGNALS_UNAVAILABLE` | UNAVAILABLE | one of 4 sentences, by where it is returned | admin, storefront |  | 4 packages |
| `SIGNUP_CONFIRMATION_INVALID` | NOT_FOUND | this confirmation link is invalid or has expired | admin |  | `core/internal/signupform` |
| `SIGNUP_EMAIL_INVALID` | VALIDATION | enter a valid email address | admin |  | `core/internal/signupform` |
| `SIGNUP_FORM_CONSENT_KIND_INVALID` | VALIDATION | a signup form asks for a marketing consent | admin |  | `core/internal/signupform` |
| `SIGNUP_FORM_NAME_SLUG_REQUIRED` | VALIDATION | name and slug are required | admin |  | `core/internal/signupform` |
| `SIGNUP_FORM_NOT_FOUND` | NOT_FOUND | form not found | admin |  | `core/internal/signupform` |
| `SIGNUP_FORM_SLUG_TAKEN` | CONFLICT | a form with this slug already exists on this store | admin |  | `core/internal/signupform` |
| `SIGNUP_NAME_TOO_LONG` | VALIDATION | name is too long | admin |  | `core/internal/signupform` |
| `SITE_CRAWL_BASE_URL_INVALID` | VALIDATION | the base url must be an absolute http or https url | admin |  | `core/internal/sitecrawl` |
| `SITE_CRAWL_BASE_URL_REFUSED` | VALIDATION | the crawl can only start at the channel's public url, STOREFRONT_URL or an origin in SEO_CRAWL_ALLOWED_ORIGINS | admin |  | `core/internal/sitecrawl` |
| `SITE_CRAWL_NO_PUBLIC_URL` | VALIDATION | this channel has no public url - set one or pass a base url | admin |  | `core/internal/sitecrawl` |
| `SKU_IN_ACTIVE_CARTS` | CONFLICT | sku is in active carts; it cannot be renamed until they check out or expire | admin, storefront |  | `core/internal/catalog` |
| `SKU_REQUIRED` | VALIDATION | sku is required and cannot be cleared | admin, storefront |  | `core/internal/catalog` |
| `SKU_TAKEN` | CONFLICT | sku already in use | admin, storefront |  | `core/internal/catalog` |
| `SLUG_TAKEN` | CONFLICT | slug already in use | admin, storefront |  | `core/internal/catalog` |
| `SPINE_BUFFER_FULL` | TOO_MANY_REQUESTS | spinech: ingest buffer full, event dropped | Signals |  | `signals/internal/analytics/spinech` |
| `SSO_EMAIL_UNVERIFIED` | UNAUTHENTICATED | the provider hasn't confirmed this email address, so it can't sign you in here | admin, storefront | yes | `core/internal/sso` |
| `SSO_EXPIRED` | UNAUTHENTICATED | that sign-in took too long or was already used - start again | admin, storefront | yes | `core/internal/sso` |
| `SSO_LINK_NOT_FOUND` | NOT_FOUND | no such connected account | admin, storefront |  | `core/internal/sso` |
| `SSO_LINK_TAKEN` | CONFLICT | that provider account is already connected to another admin | admin, storefront |  | `core/internal/sso` |
| `SSO_NOT_LINKED` | UNAUTHENTICATED | this provider account isn't connected to an admin here - sign in with your password and connect it under Preferences | admin, storefront |  | `core/internal/sso` |
| `SSO_NO_ADMIN` | UNAUTHENTICATED | this provider account can't sign in to an admin here - its address isn't at one of the allowed domains | admin, storefront |  | `core/internal/sso` |
| `SSO_OFF` | VALIDATION | signing in through a provider isn't set up here | admin, storefront | yes | `core/internal/sso` |
| `SSO_REDIRECT` | VALIDATION | that return address isn't one this store signs in to | admin, storefront |  | `core/internal/sso` |
| `SSO_REFUSED` | UNAUTHENTICATED | nonce mismatch<br>the provider's sign-in couldn't be confirmed - start again | admin, storefront | yes | `core/internal/sso` |
| `SSO_UNAVAILABLE` | UNAVAILABLE | signing in through the provider isn't working right now - try again, or use your password | admin, storefront |  | `core/internal/sso` |
| `STORAGE_UNAVAILABLE` | UNAVAILABLE | object storage could not be reached | admin, storefront |  | `core/lib/apperr` |
| `STORE_CREDIT_INSUFFICIENT` | VALIDATION | adjustment would make the store credit balance negative | admin, storefront |  | `core/internal/storecredit` |
| `STORE_CREDIT_INVALID_AMOUNT` | VALIDATION | adjustment amount must be non-zero | admin, storefront |  | `core/internal/storecredit` |
| `STORE_CURRENCY_CHANGE_BLOCKED` | CONFLICT | cannot change store currency while listings inherit price; set explicit prices first | admin, storefront |  | `core/internal/channel` |
| `STORE_REQUIRED` | VALIDATION | store required | admin, storefront |  | `core/graph/front`, `core/internal/companyreview`, `core/internal/order` |
| `SUBSCRIPTION_NOT_ACTIVE` | CONFLICT | subscription is not active | admin, storefront |  | `core/internal/subscription` |
| `SUBSCRIPTION_NOT_FOUND` | NOT_FOUND | subscription not found | admin, storefront | yes | `core/internal/subscription` |
| `SUBSCRIPTION_NOT_OWNED` | FORBIDDEN | subscription does not belong to this customer | admin, storefront | yes | `core/internal/subscription` |
| `SUBSCRIPTION_TERMS_INVALID` | VALIDATION | subscription terms require a valid interval unit and a positive interval count | admin, storefront |  | `core/internal/catalog` |
| `SUBSCRIPTION_TERMS_NOT_FOUND` | NOT_FOUND | subscription terms not found | admin, storefront |  | `core/internal/catalog` |
| `TAX_RULE_INVALID` | VALIDATION | computed | admin, storefront |  | `core/internal/tax` |
| `TAX_RULE_NOT_FOUND` | NOT_FOUND | tax: rule not found | admin, storefront |  | `core/internal/tax` |
| `TERMS_NOT_ACCEPTED` | VALIDATION | accept the terms and conditions to place the order | storefront | yes | `core/graph/front` |
| `TIMEOUT` | UNAVAILABLE | the request took too long | admin, storefront |  | `core/lib/apperr` |
| `TITLE_REQUIRED` | VALIDATION | title is required | admin, storefront |  | `core/internal/catalog` |
| `TOKEN_NOT_FOUND` | NOT_FOUND | auth: token not found or expired | admin, storefront |  | `core/lib/auth` |
| `TOO_MANY_ADDRESSES` | VALIDATION | an account can hold at most %d addresses | admin, storefront | yes | `core/internal/customer` |
| `TOO_MANY_ITEMS` | VALIDATION | too many items in one request | admin, storefront |  | `core/internal/catalog` |
| `TOTP_ALREADY_ENABLED` | CONFLICT | two-factor authentication is already on - turn it off first | admin, storefront |  | `core/internal/admin` |
| `TOTP_CODE_INVALID` | VALIDATION | invalid authentication code | admin, storefront |  | `core/internal/admin` |
| `TOTP_LOCKED` | UNAUTHENTICATED | too many two-factor attempts - try again later | admin, storefront |  | `core/internal/admin` |
| `TOTP_NOT_PENDING` | CONFLICT | no pending two-factor setup - run setup first | admin, storefront |  | `core/internal/admin` |
| `TOTP_REQUIRED` | UNAUTHENTICATED | two-factor authentication code required | admin, storefront |  | `core/internal/admin` |
| `TRACKING_DELIVERY_NOT_DEAD` | VALIDATION | only a delivery that gave up can be retried | admin |  | `core/internal/tracking` |
| `TRACKING_FIELD_MISSING` | VALIDATION | a required setting is missing | admin |  | `core/internal/tracking` |
| `TRACKING_FIELD_UNKNOWN` | VALIDATION | not a setting of this destination - a secret goes in the secret, never the settings | admin |  | `core/internal/tracking` |
| `TRACKING_NAME_MISSING` | VALIDATION | a tracking destination needs a name | admin |  | `core/internal/tracking` |
| `TRACKING_NEEDS_SECRET` | VALIDATION | enter the destination's secret before turning it on | admin |  | `core/internal/tracking` |
| `TRACKING_PLUGIN_OFF` | VALIDATION | the ... | admin |  | `core/graph/admin` |
| `TRACKING_UNKNOWN_KIND` | VALIDATION | unknown tracking destination kind | admin |  | `core/internal/tracking` |
| `UNAUTHENTICATED` | UNAUTHENTICATED | one of 11 sentences, by where it is returned | admin, storefront | yes | `core/graph/front`, `core/internal/wiring`, `core/lib/auth` |
| `UNKNOWN_COUNTRY` | VALIDATION | unknown country code | admin, storefront |  | `core/internal/customer` |
| `UNSUPPORTED_MEDIA_TYPE` | VALIDATION | send the body as application/json | storefront |  | `core/graph/front` |
| `UPLOAD_NOT_RECEIVED` | UNAVAILABLE | upload not received at s3 | admin, storefront |  | `core/internal/catalog` |
| `URL_CANONICAL_CHANGE` | VALIDATION | a canonical row can't become a redirect, or a redirect a canonical - canonicals follow the entity | admin, storefront |  | `core/internal/urlrewrite` |
| `URL_INVALID_PATH` | VALIDATION | a request path is a site path without a query, fragment or spaces | admin, storefront |  | `core/internal/urlrewrite` |
| `URL_INVALID_REDIRECT_TYPE` | VALIDATION | redirect type must be 0, 301, or 302<br>redirectType must be 301 or 302 | admin, storefront |  | `core/graph/admin`, `core/internal/urlrewrite` |
| `URL_INVALID_TARGET` | VALIDATION | a redirect target must be a path on this site, starting with a single / | admin, storefront |  | `core/internal/urlrewrite` |
| `URL_PATH_TAKEN` | CONFLICT | fromPath is already in use<br>request path already in use<br>request path is already in use | admin, storefront |  | `core/graph/admin`, `core/internal/urlrewrite` |
| `URL_REWRITE_AUTOGENERATED` | CONFLICT | cannot delete autogenerated canonical url rewrite<br>cannot delete autogenerated url rewrite<br>cannot modify autogenerated canonical url rewrite | admin, storefront |  | `core/graph/admin`, `core/internal/urlrewrite` |
| `URL_REWRITE_NOT_FOUND` | NOT_FOUND | url rewrite not found | admin, storefront |  | `core/internal/urlrewrite` |
| `URL_TEMPLATE_ATTRIBUTE_MULTISELECT` | VALIDATION | url path template cannot reference a multiselect attribute | admin, storefront |  | `core/internal/catalog` |
| `URL_TEMPLATE_ATTRIBUTE_NOT_ASSIGNED` | VALIDATION | url path template references an attribute that is not assigned to the product type | admin, storefront |  | `core/internal/catalog` |
| `URL_TEMPLATE_EMPTY` | VALIDATION | url path template is empty | admin, storefront |  | `core/internal/catalog` |
| `URL_TEMPLATE_MISSING_ATTRIBUTE` | VALIDATION | url path template requires an attribute value that is not set on the product | admin, storefront |  | `core/internal/catalog` |
| `URL_TEMPLATE_MISSING_CATEGORY` | VALIDATION | url path template requires a primary category | admin, storefront |  | `core/internal/catalog` |
| `URL_TEMPLATE_MISSING_SLUG_TOKEN` | VALIDATION | url path template must include {slug} | admin, storefront |  | `core/internal/catalog` |
| `URL_TEMPLATE_UNBALANCED_BRACES` | VALIDATION | url path template has unbalanced braces | admin, storefront |  | `core/internal/catalog` |
| `URL_TEMPLATE_UNKNOWN_TOKEN` | VALIDATION | unknown url path template token | admin, storefront |  | `core/internal/catalog` |
| `VALIDATION` | VALIDATION | one of 4 sentences, by where it is returned | admin, storefront |  | `core/internal/webform` |
| `VALUES_NOT_APPLICABLE` | VALIDATION | input type does not accept values | admin, storefront |  | `core/internal/catalog` |
| `VAT_ID_INVALID_FORMAT` | VALIDATION | computed | admin |  | `core/graph/admin` |
| `VERIFICATION_EMAIL_MISMATCH` | VALIDATION | this verification link was sent to a different email address | admin, storefront | yes | `core/internal/customer` |
| `VERIFICATION_LINK_INVALID` | VALIDATION | invalid or expired verification link | admin, storefront | yes | `core/internal/customer`, `core/lib/auth` |
| `WEAK_PASSWORD` | VALIDATION | password must be at least 8 characters | admin, storefront | yes | `core/lib/auth` |
| `WEBHOOK_HEADERS_NEED_REENTRY` | VALIDATION | custom headers must be entered again for a new address | admin, storefront |  | `core/internal/webhook` |
| `WEBHOOK_INVALID_EVENT_TYPES` | VALIDATION | invalid event types | admin, storefront |  | `core/internal/webhook` |
| `WEBHOOK_INVALID_FAILURE_POLICY` | VALIDATION | invalid failure policy | admin, storefront |  | `core/internal/webhook` |
| `WEBHOOK_INVALID_KIND` | VALIDATION | invalid webhook kind | admin, storefront |  | `core/internal/webhook` |
| `WEBHOOK_INVALID_PAYLOAD_VERSION` | VALIDATION | invalid payload version | admin, storefront |  | `core/internal/webhook` |
| `WEBHOOK_INVALID_TIMEOUT` | VALIDATION | invalid timeout | admin, storefront |  | `core/internal/webhook` |
| `WEBHOOK_KIND_EVENT_MISMATCH` | VALIDATION | event types do not match webhook kind | admin, storefront |  | `core/internal/webhook` |
| `WEBHOOK_NOT_FOUND` | NOT_FOUND | webhook not found | admin, storefront |  | `core/internal/webhook` |
| `WEBHOOK_RESERVED_HEADER` | VALIDATION | reserved header name | admin, storefront |  | `core/internal/webhook` |
| `WEBHOOK_SEALED_WITHOUT_KEY` | INTERNAL | webhook: value is encrypted but no encryption key is configured | admin, storefront |  | `core/internal/webhook` |
| `WEBHOOK_UNAVAILABLE` | UNAVAILABLE | webhook %q rejected: %s<br>webhook %q rejected: endpoint circuit is open after repeated failures - fix the endpoint or switch the webhook to fail_open | admin, storefront |  | `core/internal/webhook` |
| `WISHLIST_FULL` | VALIDATION | a wishlist holds at most %d products - remove some to save more | admin, storefront | yes | `core/internal/wishlist` |
| `WISHLIST_PRODUCT_NOT_FOUND` | NOT_FOUND | that product doesn't exist | admin, storefront | yes | `core/internal/wishlist` |
<!-- END GENERATED ERROR CODES -->
