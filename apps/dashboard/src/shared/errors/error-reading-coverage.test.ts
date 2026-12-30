import { describe, expect, it } from 'vitest'

// A failure is read in one place. readError turns whatever was thrown into a code, a class, a field, a count, a
// request id and a sentence fit to show; errorText and ErrorNotice show it. A screen that prints `err.message` itself
// shows an admin "pq: connection refused" with nothing to quote, and one that looks for a word in the sentence stops
// working the day the backend rewords it - both happened here before this test.
//
// This is the backstop, like unsaved-work-coverage.test.ts: it reads every source file as text and fails on
//   1. a `.message` read off a caught error - `e`, `err`, `error`, anything named `…Error`, a query's `.error`
//   2. a match on an error's text - `.includes(`, `.match(`, a regex `.test(message)`
//   3. a rejection swallowed with no reason on the line - `.catch(() => {})`
// Plugins are globbed with everything else: a plugin's screens show failures to the same admins

const sources = import.meta.glob('/src/**/*.{ts,tsx}', { query: '?raw', import: 'default', eager: true }) as Record<string, string>

// The reader itself - the only files that touch a raw error
const READER = new Set([
  '/src/shared/errors/readError.ts',
  '/src/shared/errors/httpError.ts',
  '/src/shared/errors/errorText.ts',
  '/src/shared/errors/ErrorNotice.tsx',
])

const scanned = (path: string) =>
  !READER.has(path) && !/\.test\.tsx?$/.test(path) && !path.endsWith('.gql.ts') && !path.endsWith('/schema.types.ts') && !path.startsWith('/src/test')

type Rule = { name: string; find: RegExp; instead: string }

const RULES: Rule[] = [
  {
    name: "reads a caught error's message",
    find: /\b(?:e|err|error|\w+Error|\w+\.error)\??\.message\b/,
    instead: 'show it with errorText(err, fallback) or <ErrorNotice error={err} />; decide on it with readError(err)',
  },
  {
    name: "matches on an error's text",
    // A bare `message` is what a helper handed an error's text gets called; `row.message` is some record's own field,
    // and `err.message.includes(` is already the first rule's
    find: /(?<![.\w])(?:message|msg|errorMessage)\??\.(?:includes|match|matchAll|startsWith|endsWith|search|indexOf|toLowerCase|toUpperCase)\(|\.test\(\s*(?:message|msg|errorMessage)\s*\)/,
    instead: 'read readError(err).code, .class, .field or .references',
  },
  {
    name: 'swallows a rejection without saying why',
    find: /\.catch\(\s*\(\s*\)\s*=>\s*(?:\{\s*\}|undefined|null|void 0)\s*\)(?!.*(?:\/\/|\/\*))/,
    instead: 'show the failure, or keep the swallow with a comment on the same line saying why nobody needs to hear of it',
  },
]

// File -> the lines let through, each by a piece of its text and why. Every entry is asserted to still be there, so
// one that outlives its line fails here instead of quietly excusing the next line that happens to match
const ALLOWED: Record<string, { line: string; why: string }[]> = {
  '/src/features/locales/schemas/locale.ts': [
    { line: 'REFUSALS[error.code]) || error.message', why: 'an AppError readError already made - its message is the sentence fit to show' },
  ],
  '/src/features/lens/LensErrors.tsx': [{ line: 'getRowId={(e) => e.message}', why: 'a row of the storefront error log, which is data - not a failure of this page' }],
  '/src/features/lens/LensSession.tsx': [
    { line: 'return { offset: off, message: e.message }', why: 'a JavaScript error recorded in a shopper session, which is data - not a failure of this page' },
  ],
  '/src/features/data/JobErrorsSheet.tsx': [
    { line: 'rows.map((e) => [String(e.line), e.ref, e.message])', why: "a row of an import job's error list, which is data - not a failure of this page" },
    { line: '<td className="px-3 py-2">{e.message}</td>', why: "the same row, in the sheet's table" },
  ],
  '/src/features/orders/OrderTimeline.tsx': [
    { line: '<div className="font-medium">{e.message}</div>', why: "an event on the order's timeline, whose message is what happened - not a failure" },
  ],
}

type Finding = { path: string; line: number; text: string; rule: Rule }

export function findings(files: Record<string, string>, allowed: typeof ALLOWED = ALLOWED): Finding[] {
  const out: Finding[] = []
  for (const [path, source] of Object.entries(files)) {
    if (!scanned(path)) continue
    source.split('\n').forEach((text, i) => {
      if ((allowed[path] ?? []).some((a) => text.includes(a.line))) return
      const rule = RULES.find((r) => r.find.test(text))
      if (rule) out.push({ path, line: i + 1, text: text.trim(), rule })
    })
  }
  return out
}

describe('error reading coverage', () => {
  it('scans the dashboard, and not a handful of files', () => {
    const paths = Object.keys(sources).filter(scanned)
    expect(paths.length).toBeGreaterThan(500)
    expect(paths.some((p) => p.startsWith('/src/features/'))).toBe(true)
    expect(paths.some((p) => p.startsWith('/src/components/'))).toBe(true)
    expect(paths.some((p) => p.startsWith('/src/lib/'))).toBe(true)
  })

  it('finds no screen that reads, matches or swallows an error itself', () => {
    const found = findings(sources).map((f) => `${f.path.slice(1)}:${f.line} ${f.rule.name} - ${f.rule.instead}\n    ${f.text.slice(0, 160)}`)
    expect(found, `\n${found.join('\n')}\n`).toEqual([])
  })

  it('has no exception that outlived its line', () => {
    const stale: string[] = []
    for (const [path, entries] of Object.entries(ALLOWED)) {
      const source = sources[path]
      for (const entry of entries) {
        if (source === undefined) stale.push(`${path}: the file is gone`)
        else if (!source.includes(entry.line)) stale.push(`${path}: no line holds "${entry.line}" any more`)
        else if (!RULES.some((r) => source.split('\n').some((l) => l.includes(entry.line) && r.find.test(l)))) stale.push(`${path}: "${entry.line}" no longer needs excusing`)
        expect(entry.why.length).toBeGreaterThan(15)
      }
    }
    expect(stale).toEqual([])
  })

  // The scan is text, so it is shown lines it must catch and lines it must leave alone
  it('catches each kind of line, and only those', () => {
    const fixture = {
      '/src/features/x/Bad.tsx': [
        "setError(err instanceof Error ? err.message : 'Save failed.')", // 1
        '<AlertDescription>{error.message}</AlertDescription>', // 2
        'meta={productQuery.error?.message}', // 3
        'toast.error(saveError.message)', // 4
        "if (message.includes('CURRENCY_IN_USE')) return 'blocked'", // 5
        'if (/money amount/i.test(message)) return {}', // 6
        'void save().catch(() => {})', // 7
        'const res = await create().catch(() => null)', // 8
      ].join('\n'),
      '/src/features/x/Good.tsx': [
        "setError(errorText(err, 'Save failed.'))",
        '<ErrorNotice error={error} />',
        "if (readError(err).code === 'CURRENCY_IN_USE') return 'blocked'",
        'void save().catch(() => {}) // save has already put the reason in the section',
        'onClick={() => void ask().catch(() => {}) /* shown under the buttons */}',
        "void save().catch((e: unknown) => toast.error(errorText(e, 'Save failed.')))",
        'const label = notification.message',
        'const text = row.message.toLowerCase()',
        '<p>{props.message}</p>',
      ].join('\n'),
      '/src/features/x/Bad.test.tsx': 'expect(err.message).toBe("x")',
      '/src/shared/errors/readError.ts': 'return make("client", err.message)',
    }
    const found = findings(fixture, {})
    expect(found.map((f) => `${f.path}:${f.line}`)).toEqual([1, 2, 3, 4, 5, 6, 7, 8].map((n) => `/src/features/x/Bad.tsx:${n}`))
    expect(found.map((f) => f.rule.name)).toEqual([
      "reads a caught error's message",
      "reads a caught error's message",
      "reads a caught error's message",
      "reads a caught error's message",
      "matches on an error's text",
      "matches on an error's text",
      'swallows a rejection without saying why',
      'swallows a rejection without saying why',
    ])
  })
})
