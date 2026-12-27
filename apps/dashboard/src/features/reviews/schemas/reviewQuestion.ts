import { z } from 'zod'
import { wholeNumber } from '@/shared/schemas/fields'
import type { ReviewQuestionInputType } from '@/graphql/schema.types'
import type { ReviewQuestionFieldsFragment } from '../Reviews.gql'
import type { SectionDiffEntry } from '@/shared/saving/saveRegistry'
import { changed, removed } from '@/shared/saving/diff'

// Review question dialog. Slug and input type are fixed after create - changing them would orphan
// existing answer rows - so an edit only touches the runtime knobs, and the label is seeded once
// for the default locale (translations live on the question's detail page)

export const INPUT_TYPES = ['RATING_1_5', 'YES_NO', 'FREE_TEXT'] as const satisfies readonly ReviewQuestionInputType[]

const shape = {
  slug: z.string().describe('Stable identifier of the question - set on create, never changed'),
  label: z.string().describe('Question text in the default locale - set on create'),
  helpText: z.string().describe('Hint shown under the question in the default locale - empty string for none'),
  inputType: z
    .enum(INPUT_TYPES)
    .describe('How shoppers answer: RATING_1_5 stars, YES_NO, or FREE_TEXT - set on create, never changed'),
  isRequired: z.boolean().describe('Shoppers must answer the question'),
  allowComment: z.boolean().describe('Shoppers can add a comment to their answer'),
  sortOrder: wholeNumber().describe('Order on the review form - lower first'),
}

// Create seeds the label and slug; edit never shows them, so it mustn't block on them
export const createReviewQuestionSchema = z
  .object({
    ...shape,
    slug: z.string().trim().min(1, 'Slug is required').describe('Stable identifier of the question - never changed'),
    label: z.string().trim().min(1, 'Label is required').describe('Question text in the default locale'),
  })
  .describe('A new question on the product review form')
export const editReviewQuestionSchema = z.object(shape).describe('Changes to a review question')

export type ReviewQuestionValues = z.infer<typeof editReviewQuestionSchema>

export function toReviewQuestionValues(q?: ReviewQuestionFieldsFragment | null): ReviewQuestionValues {
  return {
    slug: q?.slug ?? '',
    label: q?.content?.label ?? '',
    helpText: q?.content?.helpText ?? '',
    inputType: q?.inputType ?? 'RATING_1_5',
    isRequired: q?.isRequired ?? false,
    allowComment: q?.allowComment ?? true,
    sortOrder: q?.sortOrder ?? 0,
  }
}

export function toReviewQuestionCreateInput(v: ReviewQuestionValues, locale: string) {
  return {
    slug: v.slug.trim(),
    inputType: v.inputType,
    isRequired: v.isRequired,
    allowComment: v.allowComment,
    sortOrder: v.sortOrder,
    locale,
    label: v.label.trim(),
    helpText: v.helpText.trim() || null,
  }
}

export function toReviewQuestionUpdateInput(v: ReviewQuestionValues, id: string) {
  return {
    id,
    isRequired: v.isRequired,
    allowComment: v.allowComment,
    sortOrder: v.sortOrder,
  }
}

// The question's detail page - one row per locale: every stored translation, then a few missing
// locales to fill in. A stored row keeps its label, or is marked to be taken back; a new row stays
// empty until given one
const translationRow = z
  .object({
    locale: z.string().describe('Locale code of the translation, such as en-US'),
    label: z.string().describe('Question text in this locale - required once the row is stored or has help text'),
    helpText: z.string().describe('Hint shown under the question in this locale - empty string for none'),
    // A new row is only written once it has a label
    exists: z.boolean().describe('The translation is already stored'),
    remove: z.boolean().describe('Take the stored translation back on save - the question then reads in another locale there'),
  })
  .describe("One locale's translation of a review question")
  .superRefine((row, ctx) => {
    if (row.remove) return
    if (row.label.trim() === '' && (row.exists || row.helpText.trim() !== '')) {
      ctx.addIssue({ code: 'custom', path: ['label'], message: 'Label is required' })
    }
  })

// A question that had wording keeps some - with none, shoppers are shown its slug
export const questionTranslationsSchema = z
  .object({ rows: z.array(translationRow).describe('One row per locale') })
  .describe("A review question's translations")
  .superRefine((v, ctx) => {
    const stored = v.rows.filter((r) => r.exists)
    if (stored.length === 0 || stored.some((r) => !r.remove)) return
    if (v.rows.some((r) => !r.exists && r.label.trim() !== '')) return
    const last = v.rows.findIndex((r) => r.exists && r.remove)
    ctx.addIssue({ code: 'custom', path: ['rows', last, 'label'], message: 'Keep at least one translation' })
  })

export type QuestionTranslationsValues = z.infer<typeof questionTranslationsSchema>
type TranslationRow = QuestionTranslationsValues['rows'][number]

export const QUESTION_TRANSLATIONS_LABELS = { rows: 'Translations' }

export function toQuestionTranslationsValues(
  question: Pick<ReviewQuestionFieldsFragment, 'allContent'>,
  newLocales: string[],
): QuestionTranslationsValues {
  return {
    rows: [
      ...question.allContent.map((c) => ({ locale: c.locale, label: c.label, helpText: c.helpText, exists: true, remove: false })),
      ...newLocales.map((locale) => ({ locale, label: '', helpText: '', exists: false, remove: false })),
    ],
  }
}

// The rows worth writing - rows are matched by locale, so a reordered baseline can't misfire.
// A row marked for removal is not one of them: removedTranslations has it
export function changedTranslations(before: QuestionTranslationsValues, after: QuestionTranslationsValues): TranslationRow[] {
  return after.rows.filter((row) => {
    if (row.remove) return false
    const was = before.rows.find((r) => r.locale === row.locale)
    return !was || was.label !== row.label || was.helpText !== row.helpText
  })
}

// The stored rows to take back
export function removedTranslations(after: QuestionTranslationsValues): TranslationRow[] {
  return after.rows.filter((row) => row.exists && row.remove)
}

export function toTranslationInput(questionId: string, row: TranslationRow) {
  return { questionId, locale: row.locale, label: row.label.trim(), helpText: row.helpText.trim() || null }
}

export function questionTranslationsDiff(before: QuestionTranslationsValues, after: QuestionTranslationsValues): SectionDiffEntry[] {
  const edits = changedTranslations(before, after).flatMap((row) => {
    const was = before.rows.find((r) => r.locale === row.locale)
    return [
      changed(`Label (${row.locale})`, was?.label, row.label),
      changed(`Help text (${row.locale})`, was?.helpText, row.helpText),
    ].filter((e) => e !== null)
  })
  const removals = removedTranslations(after).map((row) =>
    removed(`Translation (${row.locale})`, before.rows.find((r) => r.locale === row.locale)?.label ?? row.label),
  )
  return [...edits, ...removals]
}
