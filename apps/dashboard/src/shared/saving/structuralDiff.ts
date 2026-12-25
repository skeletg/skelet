import { added, changed, display, removed, sameJson } from './diff'
import type { SectionDiffEntry } from './saveRegistry'

// Before → after rows for a draft that is a document rather than a form: a flow's steps, an email's blocks, a form's
// fields. It walks the two versions and reports each leaf that differs under a label built from where it sits
// ("Steps · Send email · Subject"), an item added or taken out, and a list put in another order - the same rows a
// hand-written section diff gives, for editors whose shape is too deep to list field by field

export type StructuralOptions = {
  /** Display names by key, at any depth - anything else is the key in plain words (`buttonLabel` → "Button label") */
  labels?: Record<string, string>
  /** Keys left out at any depth: what a save doesn't send, or what is reported some other way */
  skip?: string[]
  /** An item's name in its list - defaults to its name, label, title or type */
  nameOf?: (item: Record<string, unknown>) => string | undefined
  /** At most this many rows, then one saying how many more - a review nobody can read reviews nothing */
  max?: number
}

type Obj = Record<string, unknown>
const isObj = (v: unknown): v is Obj => v !== null && typeof v === 'object' && !Array.isArray(v)
const empty = (v: unknown) => v === null || v === undefined || v === ''

export function humanize(key: string): string {
  const words = key.replace(/([a-z0-9])([A-Z])/g, '$1 $2').replace(/[_-]+/g, ' ').trim().toLowerCase()
  return words.charAt(0).toUpperCase() + words.slice(1)
}

const join = (...parts: string[]) => parts.filter(Boolean).join(' · ')

function defaultName(item: Obj): string | undefined {
  for (const k of ['name', 'label', 'title', 'type', 'kind']) {
    const v = item[k]
    if (typeof v === 'string' && v.trim()) return v.trim()
  }
  return undefined
}

// What stands for a whole value in an "added" or "removed" row - never its JSON
function summary(v: unknown, name: (item: Obj) => string | undefined): string {
  if (isObj(v)) return name(v) ?? ''
  if (Array.isArray(v)) return v.some((x) => typeof x === 'object' && x !== null) ? `${v.length} ${v.length === 1 ? 'item' : 'items'}` : display(v)
  return display(v)
}

function identity(item: unknown, index: number): string {
  if (isObj(item)) {
    for (const k of ['id', '__uid', 'key', 'slug']) {
      const v = item[k]
      if (typeof v === 'string' || typeof v === 'number') return `${k}:${v}`
    }
  }
  return `#${index}`
}

export function structuralDiff(label: string, before: unknown, after: unknown, options: StructuralOptions = {}): SectionDiffEntry[] {
  const skip = new Set(options.skip ?? [])
  const name = (item: Obj) => options.nameOf?.(item) ?? defaultName(item)
  const labelOf = (key: string) => options.labels?.[key] ?? humanize(key)
  const out: SectionDiffEntry[] = []
  const push = (e: SectionDiffEntry | null) => {
    if (e) out.push(e)
  }

  const walk = (at: string, b: unknown, a: unknown) => {
    if (sameJson(b, a)) return
    if (Array.isArray(b) && Array.isArray(a)) return list(at, b, a)
    if (isObj(b) && isObj(a)) {
      for (const key of new Set([...Object.keys(b), ...Object.keys(a)])) {
        if (!skip.has(key)) walk(join(at, labelOf(key)), b[key], a[key])
      }
      return
    }
    // One side missing and the other a structure: an addition or a removal, described by what it is
    if (empty(b) && (isObj(a) || Array.isArray(a))) return push(added(at, summary(a, name)))
    if (empty(a) && (isObj(b) || Array.isArray(b))) return push(removed(at, summary(b, name)))
    if (isObj(b) || isObj(a) || Array.isArray(b) || Array.isArray(a)) return push(changed(at, summary(b, name), summary(a, name)))
    push(changed(at, b, a))
  }

  const list = (at: string, b: unknown[], a: unknown[]) => {
    if (![...b, ...a].some((x) => typeof x === 'object' && x !== null)) return push(changed(at, b, a))
    const itemLabel = (item: unknown, i: number) => join(at, (isObj(item) && name(item)) || `#${i + 1}`)
    const was = new Map(b.map((item, i) => [identity(item, i), { item, i }]))
    const now = new Set(a.map(identity))
    const start = out.length
    a.forEach((item, i) => {
      const prev = was.get(identity(item, i))
      if (prev) walk(itemLabel(item, i), prev.item, item)
      else push(added(itemLabel(item, i), summary(item, name)))
    })
    b.forEach((item, i) => {
      if (!now.has(identity(item, i))) push(removed(itemLabel(item, i), summary(item, name)))
    })
    // The same items, each unchanged, in another order
    if (out.length === start) {
      const names = (xs: unknown[]) => xs.map((x, i) => (isObj(x) && name(x)) || `#${i + 1}`)
      push(changed(join(at, 'order'), names(b), names(a)) ?? { kind: 'change', label: join(at, 'order'), before: 'as saved', after: 'rearranged' })
    }
  }

  walk(label, before, after)
  const max = options.max ?? 40
  if (out.length <= max) return out
  const rest = out.length - max
  return [...out.slice(0, max), { kind: 'change', label: 'More', before: '', after: `${rest} more ${rest === 1 ? 'change' : 'changes'}` }]
}
