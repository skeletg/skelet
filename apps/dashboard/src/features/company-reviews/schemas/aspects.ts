import { z } from 'zod'
import type { CompanyReviewAspectInput } from '@/graphql/schema.types'
import { added, changed, removed } from '@/shared/saving/diff'
import type { SectionDiffEntry } from '@/shared/saving/saveRegistry'

// A channel's aspects - what its buyers rate beside the overall score. The page stages the whole list and saves it in
// one call, so this file holds the list's rules, its diff for the confirm dialog and the input it is sent as.
// The limits are the backend's (internal/companyreview): it refuses the same things, this only says so sooner

export const MAX_ACTIVE_ASPECTS = 10
export const MAX_ASPECT_LABEL = 80

const aspectSchema = z
  .object({
    key: z.string().describe('Row key: the aspect id, or a local one for an aspect not saved yet'),
    id: z.string().nullable().describe('ID of the stored aspect, null for one not saved yet'),
    labels: z
      .record(z.string(), z.string())
      .describe(`What the aspect is called, by lowercase locale code - up to ${MAX_ASPECT_LABEL} characters each, blank for none`),
    isRequired: z.boolean().describe('Whether a buyer has to rate it'),
    retired: z.boolean().describe('Retired: no longer asked, its ratings kept and left out of the averages'),
    ratingCount: z.number().describe('How many reviews have rated it - one that has been rated can be retired but not removed'),
  })
  .describe('One thing buyers rate beside the overall score')

export const aspectsSchema = z
  .object({
    defaultLocale: z.string().describe("The channel's default locale, lowercase - every aspect needs a label in it"),
    aspects: z.array(aspectSchema).describe("The channel's aspects, in the order the form asks them"),
  })
  .superRefine((v, ctx) => {
    v.aspects.forEach((a, i) => {
      if (!(a.labels[v.defaultLocale] ?? '').trim()) {
        ctx.addIssue({ code: 'custom', path: ['aspects', i, 'labels', v.defaultLocale], message: `Needs a label in ${v.defaultLocale}, the channel's default language` })
      }
      for (const [locale, label] of Object.entries(a.labels)) {
        // Counted as the backend counts: characters, not UTF-16 units
        if ([...label.trim()].length > MAX_ASPECT_LABEL) {
          ctx.addIssue({ code: 'custom', path: ['aspects', i, 'labels', locale], message: `Keep it to ${MAX_ASPECT_LABEL} characters` })
        }
      }
    })
    if (v.aspects.filter((a) => !a.retired).length > MAX_ACTIVE_ASPECTS) {
      ctx.addIssue({ code: 'custom', path: ['aspects'], message: `A channel asks about at most ${MAX_ACTIVE_ASPECTS} aspects at once - retire or remove one` })
    }
  })
  .describe("What a channel's buyers rate beside the overall score")

export type AspectsValues = z.infer<typeof aspectsSchema>
export type AspectDraft = AspectsValues['aspects'][number]

type StoredAspect = {
  id: string
  labels: { locale: string; label: string }[]
  isRequired: boolean
  retiredAt?: string | null
  ratingCount: number
}

export function toAspectDrafts(stored: StoredAspect[]): AspectDraft[] {
  return stored.map((a) => ({
    key: a.id,
    id: a.id,
    labels: Object.fromEntries(a.labels.map((l) => [l.locale.toLowerCase(), l.label])),
    isRequired: a.isRequired,
    retired: !!a.retiredAt,
    ratingCount: a.ratingCount,
  }))
}

// What is wrong with the list as it stands: per row and locale, and for the list as a whole
export type AspectIssues = { labels: Record<string, Record<string, string>>; list: string | null }

export function aspectIssues(values: AspectsValues): AspectIssues {
  const out: AspectIssues = { labels: {}, list: null }
  const res = aspectsSchema.safeParse(values)
  if (res.success) return out
  for (const issue of res.error.issues) {
    const [, index, , locale] = issue.path
    if (typeof index === 'number' && typeof locale === 'string') {
      const key = values.aspects[index].key
      out.labels[key] = { ...out.labels[key], [locale]: issue.message }
    } else {
      out.list = issue.message
    }
  }
  return out
}

export function hasAspectIssues(issues: AspectIssues): boolean {
  return issues.list !== null || Object.keys(issues.labels).length > 0
}

// The name a row goes by in the dialog: its label in the default language, else whichever it has
export function aspectName(a: AspectDraft, defaultLocale: string): string {
  return (a.labels[defaultLocale] ?? '').trim() || Object.values(a.labels).find((l) => l.trim())?.trim() || 'Unnamed aspect'
}

// One entry per change a person would name: an aspect added or removed, a label in one language, required, retired,
// and a move among the aspects that were already there. Stored rows go by their stored name, so the label of the
// entry doesn't shift while its own text is being typed
export function aspectsDiff(stored: AspectDraft[], draft: AspectDraft[], defaultLocale: string): SectionDiffEntry[] {
  const out: SectionDiffEntry[] = []
  const before = new Map(stored.map((a) => [a.key, a]))
  const kept = new Set(draft.filter((a) => before.has(a.key)).map((a) => a.key))

  for (const a of stored) {
    if (!kept.has(a.key)) out.push(removed(`Aspect · ${aspectName(a, defaultLocale)}`, aspectName(a, defaultLocale)))
  }
  const storedOrder = stored.filter((a) => kept.has(a.key)).map((a) => a.key)
  const draftOrder = draft.filter((a) => kept.has(a.key)).map((a) => a.key)

  draft.forEach((a, i) => {
    const was = before.get(a.key)
    if (!was) {
      const others = Object.entries(a.labels)
        .filter(([locale, label]) => locale !== defaultLocale && label.trim())
        .map(([locale, label]) => `${locale}: ${label.trim()}`)
      const summary = [...others, a.isRequired ? 'required' : 'optional', ...(a.retired ? ['retired'] : []), `position ${i + 1}`]
      out.push(added(`Aspect · ${aspectName(a, defaultLocale)}`, summary.join(' · ')))
      return
    }
    const name = aspectName(was, defaultLocale)
    for (const locale of new Set([...Object.keys(was.labels), ...Object.keys(a.labels)])) {
      const entry = changed(`${name} · label (${locale})`, was.labels[locale], a.labels[locale])
      if (entry) out.push(entry)
    }
    const required = changed(`${name} · required`, was.isRequired, a.isRequired)
    if (required) out.push(required)
    const retired = changed(`${name} · retired`, was.retired, a.retired)
    if (retired) out.push(retired)
    const moved = changed(`${name} · position`, storedOrder.indexOf(a.key) + 1, draftOrder.indexOf(a.key) + 1)
    if (moved) out.push(moved)
  })
  return out
}

// The list as the API takes it: in order, every label trimmed. A blank label is sent, because blank is how a
// language's label is taken away
export function toAspectInputs(draft: AspectDraft[]): CompanyReviewAspectInput[] {
  return draft.map((a) => ({
    ...(a.id ? { id: a.id } : {}),
    labels: Object.entries(a.labels).map(([locale, label]) => ({ locale, label: label.trim() })),
    isRequired: a.isRequired,
    retired: a.retired,
  }))
}
